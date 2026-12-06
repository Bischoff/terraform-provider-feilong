/**
  Copyright Contributors to the Feilong Project.

  SPDX-License-Identifier: Apache-2.0
**/

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Bischoff/feilong-client-go"
)

// Ensure FeilongProvider satisfies various provider interfaces.
var _ provider.Provider = &FeilongProvider{}

// FeilongProvider defines the provider implementation.
type FeilongProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

type apiClient struct {
        Client          feilong.Client
        LocalUser       string
}

// FeilongProviderModel describes the provider data model.
type FeilongProviderModel struct {
	Connector	types.String	`tfsdk:"connector"`
	AdminToken	types.String	`tfsdk:"admin_token"`
	LocalUser	types.String	`tfsdk:"local_user"`
}

func (p *FeilongProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "feilong"
	resp.Version = p.version
}

func (p *FeilongProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute {
			"connector": schema.StringAttribute {
				MarkdownDescription:	"URL of the z/VM connector",
				Required:		true,
			},
			"admin_token": schema.StringAttribute {
				MarkdownDescription:	"Shared secret to authenticate the client",
				Optional:		true,
			},
			"local_user": schema.StringAttribute {
				MarkdownDescription:	"Where parameter files are uploaded from",
				Optional:		true,
			},
		},
	}
}

func (p *FeilongProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config FeilongProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Create a new Feilong client using the configuration values
	connector := config.Connector.ValueString()
	client := feilong.NewClient(&connector, nil)

	// If needed, create an authentication token
	adminToken := config.AdminToken.ValueString()
	if adminToken != "" {
		err := client.CreateToken(adminToken)
		if err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create authentication token, got error: %s", err))
			return
		}
	}

	// Check that the API is of expected version
	result, err := client.GetFeilongVersion()
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to contact z/VM connector, got error: %s", err))
		return
	}
	if result.Output.APIVersion != "1.0" {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Expected Feilong API version 1.0, got: %s", result.Output.APIVersion))
		return
	}

	// Make the Feilong client available during DataSource and Resource type Configure methods.
	localUser := config.LocalUser.ValueString()
	c := apiClient {
		Client: *client,
		LocalUser: localUser,
	}
	resp.DataSourceData = &c
	resp.ResourceData = &c
}

func (p *FeilongProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	// return []func() datasource.DataSource{
	// 		NewFeilongDataSource,
	// }
	return nil
}

func (p *FeilongProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewFeilongCloudinitParams,
		NewFeilongGuest,
		NewFeilongVSwitch,
	}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &FeilongProvider{
			version: version,
		}
	}
}


// For internal use

// Plan modifier for optional and computed attributes: when the attribute is not declared,
// keep the value from the state, even if null, instead of "known after apply"
// (UseStateForUnknown() does nothing when the value in the state is null)
type keepUndeclaredModifier struct{}

func keepUndeclared() keepUndeclaredModifier {
	return keepUndeclaredModifier{}
}

func (m keepUndeclaredModifier) Description(ctx context.Context) string {
	return "keep the value from the state when the attribute is not declared"
}

func (m keepUndeclaredModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepUndeclaredModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// at creation, let Create() compute the value
	if req.State.Raw.IsNull() {
		return
	}
	if req.ConfigValue.IsNull() && req.PlanValue.IsUnknown() {
		resp.PlanValue = req.StateValue
	}
}

func (m keepUndeclaredModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	// at creation, let Create() compute the value
	if req.State.Raw.IsNull() {
		return
	}
	if req.ConfigValue.IsNull() && req.PlanValue.IsUnknown() {
		resp.PlanValue = req.StateValue
	}
}

// Plan modifier for sizes with units: when the size is equal but with a different unit,
// for example "10G" and "10240M", keep the value from the state, so that nothing changes
type keepEqualSizeModifier struct{}

func keepEqualSize() keepEqualSizeModifier {
	return keepEqualSizeModifier{}
}

func (m keepEqualSizeModifier) Description(ctx context.Context) string {
	return "keep the value from the state when the size is equal but with a different unit"
}

func (m keepEqualSizeModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepEqualSizeModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// at creation, let Create() use the declared value
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if sameSize(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

// An attribute that cannot be changed after creation, with its description for the error messages
type immutableAttribute struct {
	key		string
	description	string
}

// Refuse a change to any of these attributes. To be called before anything is changed:
// the previous state is then kept.
func refuseChanges(ctx context.Context, plan tfsdk.Plan, state tfsdk.State, attributes []immutableAttribute) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, attribute := range attributes {
		var oldValue, newValue attr.Value
		diags.Append(state.GetAttribute(ctx, path.Root(attribute.key), &oldValue)...)
		diags.Append(plan.GetAttribute(ctx, path.Root(attribute.key), &newValue)...)
		if diags.HasError() {
			return diags
		}
		if !newValue.Equal(oldValue) {
			diags.AddError("Immutable Value", fmt.Sprintf("Cannot change %s from %s to %s", attribute.description, oldValue, newValue))
			return diags
		}
	}
	return diags
}
