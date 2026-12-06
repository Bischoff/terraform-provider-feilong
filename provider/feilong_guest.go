/**
  Copyright Contributors to the Feilong Project.

  SPDX-License-Identifier: Apache-2.0
**/

package provider

import (
	"context"
	"regexp"
	"strings"
	"strconv"
	"errors"
	"fmt"
	"time"

	// There is no replacement for the old resource.StateChangeConf
	// (see https://discuss.hashicorp.com/t/terraform-plugin-framework-what-is-the-replacement-for-waitforstate-or-retrycontext/45538)
	oldresource "github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/Bischoff/feilong-client-go"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &FeilongGuest{}
var _ resource.ResourceWithModifyPlan = &FeilongGuest{}

func NewFeilongGuest() resource.Resource {
	return &FeilongGuest{}
}

// FeilongGuest defines the resource implementation.
type FeilongGuest struct {
	Client *feilong.Client
	LocalUser string
}

// FeilongGuestModel describes the resource data model.
type FeilongGuestModel struct {
	Name		types.String	`tfsdk:"name"`
	UserId		types.String	`tfsdk:"userid"`
	VCPUs		types.Int64	`tfsdk:"vcpus"`
	Memory		types.String	`tfsdk:"memory"`
	Disk		types.String	`tfsdk:"disk"`
	Image		types.String	`tfsdk:"image"`
	OSVersion	types.String	`tfsdk:"os_version"`
	Method		types.String	`tfsdk:"method"`
	IP		types.String	`tfsdk:"ip"`
	DNSServers	types.List	`tfsdk:"dns_servers"`
	Gateway		types.String	`tfsdk:"gateway"`
	Network		types.String	`tfsdk:"network"`
	MAC		types.String	`tfsdk:"mac"`
	AdapterAddress	types.String	`tfsdk:"adapter_address"`
	VSwitch		types.String	`tfsdk:"vswitch"`
	CloudinitParams	types.String	`tfsdk:"cloudinit_params"`
	AllowStoppingForUpdate	types.Bool	`tfsdk:"allow_stopping_for_update"`
	Timeouts	timeouts.Value	`tfsdk:"timeouts"`
	MACAddress	types.String	`tfsdk:"mac_address"`
	IPAddress	types.String	`tfsdk:"ip_address"`
}

func (guest *FeilongGuest) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guest"
}

func (guest *FeilongGuest) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema {
		MarkdownDescription: "Feilong guest VM resource",

		Attributes: map[string]schema.Attribute {
			"name": schema.StringAttribute {
				MarkdownDescription:	"Arbitrary name for the resource",
				Required:		true,
			},
			"userid": schema.StringAttribute {
				MarkdownDescription:	"System name for z/VM",
				Optional:		true,
				Computed:		true,
				PlanModifiers:		[]planmodifier.String {
					// keep the userid computed at creation, instead of "known after apply"
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"vcpus": schema.Int64Attribute {
				MarkdownDescription:	"Virtual CPUs count",
				Optional:		true,
				Computed:		true,
				Default:		int64default.StaticInt64(1),
			},
			"memory": schema.StringAttribute {
				MarkdownDescription:	"Memory size with unit (G, M, K, B)",
				Optional:		true,
				Computed:		true,
				// with the default maximum memory of Feilong (64G), Linux needs about 1G at boot
				Default:		stringdefault.StaticString("2G"),
				PlanModifiers:		[]planmodifier.String {
					// do not change anything if value equal but a different unit
					keepEqualSize(),
				},
			},
			"disk": schema.StringAttribute {
				MarkdownDescription:	"Disk size of first disk with unit (T, G, M, K, B)",
				Optional:		true,
				Computed:		true,
				Default:		stringdefault.StaticString("10G"),
				// we could use the size of the image file instead
				PlanModifiers:		[]planmodifier.String {
					// do not change anything if value equal but a different unit
					keepEqualSize(),
					// z/VM cannot grow the minidisk of a Linux guest while keeping its contents
					stringplanmodifier.RequiresReplaceIf(
						func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
							// do not recreate the guest if value equal but a different unit
							resp.RequiresReplace = req.PlanValue.IsUnknown() ||
								!sameSize(req.StateValue.ValueString(), req.PlanValue.ValueString())
						},
						"Changing the disk size destroys the guest and creates it again",
						"Changing the disk size destroys the guest and creates it again",
					),
				},
			},
			"image": schema.StringAttribute {
				MarkdownDescription:	"Image name",
				Required:		true,
			},
			"os_version": schema.StringAttribute {
				MarkdownDescription:	"Operating system version, e.g. sles15.7",
				Required:		true,
			},
			"adapter_address": schema.StringAttribute {
				MarkdownDescription:	"Desired virtual device of first interface",
				Optional:		true,
				Computed:		true,
				Default:		stringdefault.StaticString("1000"),
			},
			"method": schema.StringAttribute {
				MarkdownDescription:	"Network method used to configure first interface",
				Optional:		true,
				Computed:		true,
				Default:		stringdefault.StaticString("dhcp"),
			},
			"ip": schema.StringAttribute {
				MarkdownDescription:	"Desired IPv4 address of first interface",
				Optional:		true,
			},
			"dns_servers": schema.ListAttribute {
				MarkdownDescription:	"List of DNS servers associated to first interface",
				ElementType:		types.StringType,
				Optional:		true,
			},
			"gateway": schema.StringAttribute {
				MarkdownDescription:	"IPv4 address of gateway for first interface",
				Optional:		true,
			},
			"network": schema.StringAttribute {
				MarkdownDescription:	"Network of first interface in CIDR notation",
				Optional:		true,
			},
			"mac": schema.StringAttribute {
				MarkdownDescription:	"Desired MAC address of first interface",
				Optional:		true,
			},
			"vswitch": schema.StringAttribute {
				MarkdownDescription:	"Name of virtual switch to connect to",
				Optional:		true,
				Computed:		true,
				Default:		stringdefault.StaticString("DEVNET"),
			},
			"cloudinit_params": schema.StringAttribute {
				MarkdownDescription:	"Path to cloud-init parameters file",
				Optional:		true,
			},
			"allow_stopping_for_update": schema.BoolAttribute {
				MarkdownDescription:	"Allow to stop and restart the guest when a change requires it (default: false)",
				Optional:		true,
				// no Default: existing guests would show a difference after an upgrade of the provider
			},
			"mac_address": schema.StringAttribute {
				MarkdownDescription:	"MAC address of first interface after deployment",
				Computed:		true,
				PlanModifiers:		[]planmodifier.String {
					// ModifyPlan() makes it unknown when it may change
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"ip_address": schema.StringAttribute {
				MarkdownDescription:	"IP address of first interface after deployment",
				Computed:		true,
				PlanModifiers:		[]planmodifier.String {
					// ModifyPlan() makes it unknown when it may change
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},

		Blocks: map[string]schema.Block {
			"timeouts": timeouts.Block(ctx, timeouts.Opts {
				Update:	true,
			}),
		},
	}
}

func (guest *FeilongGuest) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}

	guest.Client = &req.ProviderData.(*apiClient).Client
	guest.LocalUser = req.ProviderData.(*apiClient).LocalUser
}

func (guest *FeilongGuest) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data FeilongGuestModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Compute computed fields
	resourceName := data.Name.ValueString()
	userid := data.UserId.ValueString()
	if userid == "" {
		userid = strings.ToUpper(resourceName)
		if (len(userid) > 8) {
			userid = userid[:8]
		}
		data.UserId = types.StringValue(userid)
	}

	// Compute values passed to Feilong API but not part of the data model
	size := data.Disk.ValueString()
	vcpus := int(data.VCPUs.ValueInt64())
	memory, err := convertToMegabytes(data.Memory.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Conversion Error", fmt.Sprintf("Got error: %s", err))
		return
	}
	image := data.Image.ValueString()
	osVersion := data.OSVersion.ValueString()
	adapterAddress := data.AdapterAddress.ValueString()
	method := data.Method.ValueString()
	ip := data.IP.ValueString()
	dnsServers := []string{}
	for _, server := range data.DNSServers.Elements() {
		s, _ := strconv.Unquote(server.String())
		dnsServers = append(dnsServers, s)
	}
	gateway := data.Gateway.ValueString()
	network := data.Network.ValueString()
	mac := data.MAC.ValueString()
	vswitch := data.VSwitch.ValueString()
	cloudinitParams := data.CloudinitParams.ValueString()
	localUser := guest.LocalUser

	// Create the guest
	client := guest.Client
	isBootDisk := true; couple := true
	diskList := []feilong.GuestDisk {
		{
			Size:		size,
			IsBootDisk:	&isBootDisk,
		},
	}
	createParams := feilong.CreateGuestParams {
		UserId:		userid,
		VCPUs:		vcpus,
		Memory:		memory,
		DiskList:	diskList,
	}
	_, err = client.CreateGuest(&createParams)
	if err != nil {
		resp.Diagnostics.AddError("Creation Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Create the first network interface
	guestNetwork := feilong.GuestNetwork {
		Method:		method,
		IPAddress:	ip,
		DNSAddresses:	dnsServers,
		GatewayAddress:	gateway,
		CIDR:		network,
		NICVDev:	adapterAddress,
		MACAddress:	mac,
		// NICId, OSADevice, and Hostname unconfigured
	}
	createGuestNetworkInterfaceParams := feilong.CreateGuestNetworkInterfaceParams {
		OSVersion:	osVersion,
		GuestNetworks:	[]feilong.GuestNetwork { guestNetwork },
	}
	err = client.CreateGuestNetworkInterface(userid, &createGuestNetworkInterfaceParams)
	if err != nil {
		resp.Diagnostics.AddError("Network Interface Configuration Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Couple the first network interface with the virtual switch
	updateNICParams := feilong.UpdateGuestNICParams {
		Couple:		&couple,
		VSwitch:	vswitch,
	}
	err = client.UpdateGuestNIC(userid, adapterAddress, &updateNICParams)
	if err != nil {
		resp.Diagnostics.AddError("NIC Coupling Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Deploy the guest
	deployParams := feilong.DeployGuestParams {
		Image:		image,
		TransportFiles:	cloudinitParams,
		RemoteHost:	localUser,
	}
	err = client.DeployGuest(userid, &deployParams)
	if err != nil {
		resp.Diagnostics.AddError("Deployment Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Start the guest
	err = client.StartGuest(userid, nil)
	if err != nil {
		resp.Diagnostics.AddError("Startup Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Wait until the guest gets an IP address
	var macAddress string
	var ipAddress string
	err = waitForLease(ctx, client, userid, &macAddress, &ipAddress)
	if err != nil {
		resp.Diagnostics.AddError("Error Waiting for an IP Address", fmt.Sprintf("Got error: %s", err))
		return
	}
	data.MACAddress = types.StringValue(macAddress)
	data.IPAddress = types.StringValue(ipAddress)

	// Write logs using the tflog package
	tflog.Trace(ctx, "Created a Feilong guest resource")

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (guest *FeilongGuest) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data FeilongGuestModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	client := guest.Client
	userid := data.UserId.ValueString()

	// Obtain info about this guest
	guestInfo, err := client.GetGuestInfo(userid)
	if feilong.IsNotFound(err) {
		// the guest was deleted outside of Terraform: remove it from the state
		tflog.Warn(ctx, "Guest " + userid + " not found, removing it from the state")
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Guest Querying Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Read number of vCPUs
	data.VCPUs = types.Int64Value(int64(guestInfo.Output.NumCPUs))

	// Obtain memory, first minidisk and first network adapter info: from the running guest,
	// or from the user directory when the guest is stopped (the queries of the running guest fail then)
	var observed *observedGuest
	if guestInfo.Output.PowerState == "off" {
		observed, err = observeStoppedGuest(client, userid)
	} else {
		observed, err = observeRunningGuest(client, userid, guestInfo)
	}
	if err != nil {
		resp.Diagnostics.AddError("Guest Querying Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Read memory
	declaredMemory, err := convertToMegabytes(data.Memory.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Conversion Error", fmt.Sprintf("Got error: %s", err))
		return
	}
	obtainedMemory := observed.memoryMB
	if declaredMemory == obtainedMemory {
		// do not overwrite memory if value equal but a different unit
		tflog.Info(ctx, "Not replacing memory size " + data.Memory.ValueString() + " with equal value " + strconv.Itoa(obtainedMemory) + "M")
	} else {
		data.Memory = types.StringValue(strconv.Itoa(obtainedMemory) + "M")
	}

	// Read disk size
	declaredDiskSize, err := convertToMegabytes(data.Disk.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Conversion Error", fmt.Sprintf("Got error: %s", err))
		return
	}
	// tracks/cylinder=15  blocks/track=12  kilobytes/block=4  15*12*4=720
	obtainedDiskSize := (observed.diskCylinders * 720) / 1_024
	if declaredDiskSize == obtainedDiskSize {
		// do not overwrite disk size if value equal but a different unit
		tflog.Info(ctx, "Not replacing disk size " + data.Disk.ValueString() + " with equal value " + strconv.Itoa(obtainedDiskSize) + "M")
	} else {
		data.Disk = types.StringValue(strconv.Itoa(obtainedDiskSize) + "M")
	}

	// Read virtual switch name
	data.VSwitch = types.StringValue(observed.vswitch)

	// TODO: read adapter virtual device address

	// Read MAC address
	declaredMAC := data.MAC.ValueString()
	obtainedMAC := observed.mac
	if declaredMAC == "" {
		// do not manage the MAC address if none was declared
		tflog.Info(ctx, "Not reading MAC address " + obtainedMAC + " as none was declared")
	} else if obtainedMAC == "" {
		// do not overwrite a MAC address with an empty one, for example right after a start or when the guest is stopped
		tflog.Info(ctx, "Not replacing MAC address " + declaredMAC + " with an empty MAC address")
	} else if sameMACSuffix(declaredMAC, obtainedMAC) {
		// do not overwrite a MAC address if last 3 hex bytes are the same
		tflog.Info(ctx, "Not replacing MAC address " + declaredMAC + " with other MAC address with same last 3 hex bytes " + obtainedMAC)
	} else {
		data.MAC = types.StringValue(obtainedMAC)
	}

	// Read IP address
	declaredIPAddress := data.IPAddress.ValueString()
	obtainedIPAddress := observed.ipAddress
	if !observed.running {
		// keep the last known IP address while the guest is stopped
		tflog.Info(ctx, "Not replacing IP address " + declaredIPAddress + " as the guest is stopped")
	} else if observed.ipVersion == "6" && strings.HasPrefix(obtainedIPAddress, "fe80:") {
		// do not overwrite an IPv4 address with a link-local IPv6 address
		tflog.Info(ctx, "Not replacing IP address " + declaredIPAddress + " with an IPv6 link-local address " + obtainedIPAddress)
	} else {
		data.IPAddress = types.StringValue(obtainedIPAddress)
	}

	// CAVEATS:
	//  - the image used during the deployment cannot be determined after the deployment
	//  - the cloud init image used during the deployment cannot be determined after the deployment
	//  - the network method, IP address, DNS servers, gateway and network used during the deployment cannot be determined after the deployment

	// Write logs using the tflog package
	tflog.Trace(ctx, "Read characteristics of Feilong guest resource")

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (guest *FeilongGuest) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data FeilongGuestModel
	var state FeilongGuestModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Also read current state, for comparaison
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	client := guest.Client
	userid := data.UserId.ValueString()

	// Refuse changes that cannot be applied, before changing anything
	resp.Diagnostics.Append(refuseChanges(ctx, req.Plan, req.State, []immutableAttribute {
		{ "name", "name of the resource" },
		// we could reapply a different image, but then all the user data would be lost
		{ "image", "image used to install the system" },
		{ "os_version", "operating system version used to configure the network" },
		// TODO: address changes to first network interface
		{ "adapter_address", "virtual device address of main interface" },
		{ "method", "network method of main interface" },
		{ "ip", "IP address of main interface" },
		{ "dns_servers", "DNS servers of main interface" },
		{ "gateway", "gateway of main interface" },
		{ "network", "network of main interface" },
		// we could redeploy, but then all the user data would be lost
		{ "cloudinit_params", "cloud-init parameters used to install the system" },
	})...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Address changes that require stopping the guest, all together;
	// on a stopped guest, address all the vCPUs and memory changes that way: live resizing requires a running guest
	offline := len(stopReasons(&state, &data)) > 0
	if !offline && (!data.VCPUs.Equal(state.VCPUs) || !data.Memory.Equal(state.Memory)) {
		powerState, err := client.GetGuestPowerState(state.UserId.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Power State Querying Error", fmt.Sprintf("Got error: %s", err))
			return
		}
		offline = powerState.Output == "off"
	}
	if offline {
		updateTimeout, diags := data.Timeouts.Update(ctx, defaultUpdateTimeout)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		stopCtx, cancel := context.WithTimeout(ctx, updateTimeout)
		defer cancel()
		resp.Diagnostics.Append(updateStoppedGuest(stopCtx, client, &state, &data, updateTimeout, &resp.State)...)
		if resp.Diagnostics.HasError() {
			return
		}
	} else {
		// Address vCPUs increases
		oldVCPUs := int(state.VCPUs.ValueInt64())
		newVCPUs := int(data.VCPUs.ValueInt64())
		if newVCPUs > oldVCPUs {
			liveResizeCPUsParams := feilong.LiveResizeGuestCPUsParams {
				CPUCount: newVCPUs,
			}
			err := client.LiveResizeGuestCPUs(userid, &liveResizeCPUsParams)
			if err != nil {
				resp.Diagnostics.AddError("CPUs Resizing Error", fmt.Sprintf("Got error: %s", err))
				return
			}
			tflog.Info(ctx, "Increased number of vCPUs from " + strconv.Itoa(oldVCPUs) + " to " + strconv.Itoa(newVCPUs))
		}

		// Address memory increases
		oldMemory := state.Memory.ValueString()
		newMemory := data.Memory.ValueString()
		if newMemory != oldMemory {
			oldMemoryMB, err := convertToMegabytes(oldMemory)
			if err != nil {
				resp.Diagnostics.AddError("Conversion Error", fmt.Sprintf("Got error: %s", err))
				return
			}
			newMemoryMB, err := convertToMegabytes(newMemory)
			if err != nil {
				resp.Diagnostics.AddError("Conversion Error", fmt.Sprintf("Got error: %s", err))
				return
			}
			if newMemoryMB > oldMemoryMB {
				liveResizeMemoryParams := feilong.LiveResizeGuestMemoryParams {
					Size: newMemory,
				}
				err = client.LiveResizeGuestMemory(userid, &liveResizeMemoryParams)
				if err != nil {
					resp.Diagnostics.AddError("Memory Resizing Error", fmt.Sprintf("Got error: %s", err))
					return
				}
				tflog.Info(ctx, "Increased memory size from " + oldMemory + " to " + newMemory)
			} else {
				// do not change memory size if value equal but a different unit
				tflog.Info(ctx, "Not replacing memory size " + oldMemory + " with equal value " + newMemory)
			}
		}
	}

	// Address desired MAC changes
	oldMac := state.MAC.ValueString()
	newMac := data.MAC.ValueString()
	if newMac != oldMac {
		if newMac == "" {
			// the MAC address is not declared anymore: keep the current one
			tflog.Info(ctx, "Not removing MAC address " + oldMac)
		} else if !sameMACSuffix(newMac, oldMac) {
			// we could delete the network interface and create a new one, but then it would not be same interface anymore
			resp.Diagnostics.AddError("Immutable Value", fmt.Sprintf("Cannot change MAC address of main interface from \"%s\" to \"%s\"", oldMac, newMac))
			return
		} else {
			tflog.Info(ctx, "Not replacing MAC address " + oldMac + " with other MAC address with same last 3 hex bytes " + newMac)
		}
	}

	// Address desired vswitch changes
	oldVSwitch := state.VSwitch.ValueString()
	newVSwitch := data.VSwitch.ValueString()
	if newVSwitch != oldVSwitch {
		err := changeVSwitch(ctx, client, userid, data.AdapterAddress.ValueString(), oldVSwitch, newVSwitch)
		if err != nil {
			resp.Diagnostics.AddError("VSwitch Changing Error", fmt.Sprintf("Got error: %s", err))
			return
		}
	}

	// Get computed values when they are unknown in the plan; while the guest is stopped, keep the last known ones
	powerState, err := client.GetGuestPowerState(userid)
	if err != nil {
		resp.Diagnostics.AddError("Power State Querying Error", fmt.Sprintf("Got error: %s", err))
		return
	}
	if !data.MACAddress.IsUnknown() && !data.IPAddress.IsUnknown() {
		// the plan kept the values from the state: the changes cannot affect them
	} else if powerState.Output == "off" {
		data.MACAddress = state.MACAddress
		data.IPAddress = state.IPAddress
	} else {
		var macAddress string
		var ipAddress string
		err = getAddresses(client, userid, &macAddress, &ipAddress)
		if err != nil {
			resp.Diagnostics.AddError("Error Reading the IP Address", fmt.Sprintf("Got error: %s", err))
			return
		}
		if macAddress == "" || isMulticastMAC(macAddress) {
			// z/VM may report a multicast address, for example on a network without IPv4 address
			data.MACAddress = state.MACAddress
		} else {
			data.MACAddress = types.StringValue(macAddress)
		}
		data.IPAddress = types.StringValue(ipAddress)
	}

	// Write logs using the tflog package
	tflog.Trace(ctx, "Updated Feilong guest resource")

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Refuse at plan time the changes that require stopping the guest, unless explicitly allowed
func (guest *FeilongGuest) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// nothing to check at creation or at deletion
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	var plan FeilongGuestModel
	var state FeilongGuestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// the guest is recreated when the disk size changes: nothing needs stopping it
	if plan.Disk.IsUnknown() || !sameSize(state.Disk.ValueString(), plan.Disk.ValueString()) {
		return
	}

	// The addresses keep their values from the state, unless the changes may affect them
	if addressesMayChange(&state, &plan) {
		plan.MACAddress = types.StringUnknown()
		plan.IPAddress = types.StringUnknown()
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	// Refuse update timeouts too short to stop and restart the guest
	// (an unknown value gives the default, and is checked again at apply time, once known)
	updateTimeout, diags := plan.Timeouts.Update(ctx, defaultUpdateTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if updateTimeout < minUpdateTimeout {
		resp.Diagnostics.AddAttributeError(path.Root("timeouts").AtName("update"), "Update Timeout Too Short",
			fmt.Sprintf("The update timeout (%s) must be at least %s", updateTimeout, minUpdateTimeout))
		return
	}

	// an unknown value is checked again at apply time, once known
	if plan.AllowStoppingForUpdate.IsUnknown() || plan.AllowStoppingForUpdate.ValueBool() {
		return
	}
	reasons := stopReasons(&state, &plan)
	if len(reasons) > 0 {
		resp.Diagnostics.AddAttributeError(path.Root("allow_stopping_for_update"), "Stopping the Guest Not Allowed",
			fmt.Sprintf("%s requires stopping and restarting the guest: set allow_stopping_for_update = true to allow it",
				strings.Join(reasons, " and ")))
	}
}

func (guest *FeilongGuest) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data FeilongGuestModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	client := guest.Client
	userid := data.UserId.ValueString()

	// Delete the guest
	err := client.DeleteGuest(userid)
	if feilong.IsNotFound(err) {
		// the guest is not managed by Feilong anymore: nothing to delete
		tflog.Warn(ctx, "Guest " + userid + " not found, considering it deleted")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Deletion Error", fmt.Sprintf("Got error: %s", err))
		return
	}

	// Write logs using the tflog package
	tflog.Trace(ctx, "Deleted the Feilong guest resource")
}

// For internal use

// Compare the last 3 bytes of two MAC addresses "xx:xx:xx:xx:xx:xx",
// Feilong ignores the first 3 bytes
func sameMACSuffix(mac1 string, mac2 string) bool {
	if len(mac1) < 9 || len(mac2) < 9 {
		return false
	}
	return strings.ToLower(mac1[8:]) == strings.ToLower(mac2[8:])
}

// Tell whether a MAC address "xx:xx:xx:xx:xx:xx" is a multicast address (lowest bit of the first byte set)
func isMulticastMAC(mac string) bool {
	if len(mac) < 2 {
		return false
	}
	firstByte, err := strconv.ParseUint(mac[:2], 16, 8)
	return err == nil && firstByte & 1 == 1
}

// Tell whether two sizes with units are equal, for example "10G" and "10240M"
func sameSize(size1 string, size2 string) bool {
	megabytes1, err1 := convertToMegabytes(size1)
	megabytes2, err2 := convertToMegabytes(size2)
	return err1 == nil && err2 == nil && megabytes1 == megabytes2
}

func convertToMegabytes(sizeWithUnit string) (int, error) {
	if sizeWithUnit == "" {
		return 0, errors.New("Size must be an integer number followed by a unit")
	}
	lastButOne := len(sizeWithUnit) - 1

	size, err := strconv.Atoi(sizeWithUnit[:lastButOne])
	if (err != nil) {
		return 0, err
	}

	unit := sizeWithUnit[lastButOne:]

	switch unit {
		case "B":
			size = size / 1_048_576
		case "K":
			size = size / 1_024
		case "M":
			// (nothing to do)
		case "G":
			size = size * 1_024
		case "T":
			size = size * 1_048_576
		default:
			return 0, errors.New("Unit must be one of B K M G T")
	}
	return size, nil
}

// same rule as Feilong
var validUserid = regexp.MustCompile(`^[a-zA-Z0-9]{1,8}$`)

// Changes that require stopping the guest

// Explain why the planned changes require stopping the guest, if they do.
// Unknown values are ignored: the plan is checked again at apply time, once they are known
func stopReasons(state *FeilongGuestModel, plan *FeilongGuestModel) []string {
	var reasons []string

	if !plan.UserId.IsUnknown() {
		oldUserid := state.UserId.ValueString()
		if oldUserid != "" && !strings.EqualFold(oldUserid, plan.UserId.ValueString()) {
			reasons = append(reasons, "renaming the guest")
		}
	}
	if !plan.VCPUs.IsUnknown() && plan.VCPUs.ValueInt64() < state.VCPUs.ValueInt64() {
		reasons = append(reasons, "decreasing the number of vCPUs")
	}
	if !plan.Memory.IsUnknown() && plan.Memory.ValueString() != state.Memory.ValueString() {
		oldMemoryMB, err1 := convertToMegabytes(state.Memory.ValueString())
		newMemoryMB, err2 := convertToMegabytes(plan.Memory.ValueString())
		// conversion errors are reported later
		if err1 == nil && err2 == nil && newMemoryMB < oldMemoryMB {
			reasons = append(reasons, "decreasing the memory size")
		}
	}
	return reasons
}

// Tell whether the planned changes may change the MAC or IP address of the guest:
// changes to the network, or changes that stop and restart the guest.
// Unknown values may hide such changes
func addressesMayChange(state *FeilongGuestModel, plan *FeilongGuestModel) bool {
	if plan.UserId.IsUnknown() || plan.VCPUs.IsUnknown() || plan.Memory.IsUnknown() ||
	   plan.VSwitch.IsUnknown() || plan.MAC.IsUnknown() {
		return true
	}
	if !plan.VSwitch.Equal(state.VSwitch) || !plan.MAC.Equal(state.MAC) {
		return true
	}
	return len(stopReasons(state, plan)) > 0
}

// Stop the guest if needed, apply the changes that require it, and start the guest again.
// After an error, the guest is started again if possible, and the state keeps the values in effect
func updateStoppedGuest(ctx context.Context, client *feilong.Client, state *FeilongGuestModel, plan *FeilongGuestModel,
			timeout time.Duration, newState *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	oldUserid := state.UserId.ValueString()
	newUserid := plan.UserId.ValueString()
	oldVCPUs := int(state.VCPUs.ValueInt64())
	newVCPUs := int(plan.VCPUs.ValueInt64())
	oldMemory := state.Memory.ValueString()
	newMemory := plan.Memory.ValueString()

	// check the new values before stopping the guest
	rename := !strings.EqualFold(oldUserid, newUserid)
	if rename && !validUserid.MatchString(newUserid) {
		diags.AddError("Invalid Value", fmt.Sprintf("Cannot change userid \"%s\" to \"%s\": 1 to 8 letters or digits expected", oldUserid, newUserid))
		return diags
	}
	var newMemorySize string
	resizeMemory := false
	if newMemory != oldMemory {
		oldMemoryMB, err := convertToMegabytes(oldMemory)
		newMemoryMB, err2 := convertToMegabytes(newMemory)
		if err == nil {
			err = err2
		}
		if err == nil {
			// do not resize if value equal but a different unit
			resizeMemory = newMemoryMB != oldMemoryMB
			newMemorySize, err = resizeMemorySize(newMemoryMB)
		}
		if err != nil {
			diags.AddError("Memory Size Error", fmt.Sprintf("Got error: %s", err))
			return diags
		}
	}

	// stop the guest
	powerState, err := client.GetGuestPowerState(oldUserid)
	if err != nil {
		diags.AddError("Power State Querying Error", fmt.Sprintf("Got error: %s", err))
		return diags
	}
	wasOn := powerState.Output == "on"
	if wasOn {
		err = stopGuest(ctx, client, oldUserid, timeout)
		if err != nil {
			diags.Append(stopFailure(client, oldUserid, err)...)
			return diags
		}
	}

	// apply the changes; the state follows each change that succeeded, even if a later step fails
	userid := oldUserid
	if rename {
		renameParams := feilong.RenameGuestParams {
			NewUserId:	newUserid,
		}
		result, err := client.RenameGuest(userid, &renameParams)
		if err != nil {
			diags.AddError("Renaming Error", fmt.Sprintf("Got error: %s", err))
		} else {
			tflog.Info(ctx, "Renamed userid " + result.Output.OldUserId + " to " + result.Output.NewUserId)
			userid = newUserid
			diags.Append(newState.SetAttribute(ctx, path.Root("userid"), newUserid)...)
		}
	}
	if !diags.HasError() && newVCPUs != oldVCPUs {
		resizeCPUsParams := feilong.ResizeGuestCPUsParams {
			CPUCount:	newVCPUs,
		}
		err = client.ResizeGuestCPUs(userid, &resizeCPUsParams)
		if err != nil {
			diags.AddError("CPUs Resizing Error", fmt.Sprintf("Got error: %s", err))
		} else {
			tflog.Info(ctx, "Changed number of vCPUs from " + strconv.Itoa(oldVCPUs) + " to " + strconv.Itoa(newVCPUs))
			diags.Append(newState.SetAttribute(ctx, path.Root("vcpus"), int64(newVCPUs))...)
		}
	}
	if !diags.HasError() && resizeMemory {
		resizeMemoryParams := feilong.ResizeGuestMemoryParams {
			Size:	newMemorySize,
		}
		err = client.ResizeGuestMemory(userid, &resizeMemoryParams)
		if err != nil {
			diags.AddError("Memory Resizing Error", fmt.Sprintf("Got error: %s", err))
		} else {
			tflog.Info(ctx, "Changed memory size from " + oldMemory + " to " + newMemory)
			diags.Append(newState.SetAttribute(ctx, path.Root("memory"), newMemory)...)
		}
	}

	// start the guest again, even after a failure
	if wasOn {
		err = client.StartGuest(userid, nil)
		if err != nil {
			diags.AddError("Startup Error", fmt.Sprintf("Got error: %s", err))
			return diags
		}

		// wait until the guest is up again
		var macAddress string
		var ipAddress string
		err = waitForLease(ctx, client, userid, &macAddress, &ipAddress)
		if err != nil {
			diags.AddError("Error Waiting for an IP Address", fmt.Sprintf("Got error: %s", err))
			return diags
		}
		diags.Append(newState.SetAttribute(ctx, path.Root("mac_address"), macAddress)...)
		diags.Append(newState.SetAttribute(ctx, path.Root("ip_address"), ipAddress)...)
	}

	return diags
}

// Move the first network interface to another vswitch, on the running guest too
func changeVSwitch(ctx context.Context, client *feilong.Client, userid string, vdev string,
		   oldVSwitch string, newVSwitch string) error {
	powerState, err := client.GetGuestPowerState(userid)
	if err != nil {
		return fmt.Errorf("power state querying error: %s", err)
	}
	running := powerState.Output == "on"

	// check that the new vswitch exists, before changing anything
	vswitches, err := client.ListVSwitches()
	if err != nil {
		return fmt.Errorf("vswitches listing error: %s", err)
	}
	found := false
	for _, name := range vswitches.Output {
		if strings.EqualFold(name, newVSwitch) {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("vswitch %s does not exist", newVSwitch)
	}

	err = coupleInterface(client, userid, vdev, newVSwitch, running)
	if err != nil && oldVSwitch == "" {
		// the interface was not coupled before
		return fmt.Errorf("cannot couple interface %s to vswitch %s: %s", vdev, newVSwitch, err)
	}
	if err != nil {
		// a failed coupling may leave the interface of the running guest uncoupled: couple it again to the previous vswitch
		rollbackErr := coupleInterface(client, userid, vdev, oldVSwitch, running)
		if rollbackErr != nil {
			return fmt.Errorf("cannot couple interface %s to vswitch %s: %s; then cannot couple it again to vswitch %s: %s",
				vdev, newVSwitch, err, oldVSwitch, rollbackErr)
		}
		return fmt.Errorf("cannot couple interface %s to vswitch %s: %s", vdev, newVSwitch, err)
	}
	tflog.Info(ctx, "Moved interface " + vdev + " of " + userid + " from vswitch " + oldVSwitch + " to vswitch " + newVSwitch)
	return nil
}

// Couple a network interface to a vswitch, on the running guest too if active is true.
// Feilong cannot couple an interface that is already coupled in the user directory, so it is uncoupled there first;
// uncoupling it on the running guest is not needed (the coupling moves it), and fails with Feilong using vmcp
func coupleInterface(client *feilong.Client, userid string, vdev string, vswitch string, active bool) error {
	couple, uncouple, inactive := true, false, false
	uncoupleParams := feilong.UpdateGuestNICParams {
		Couple:		&uncouple,
		Active:		&inactive,
	}
	err := client.UpdateGuestNIC(userid, vdev, &uncoupleParams)
	if err != nil {
		return fmt.Errorf("cannot uncouple interface %s in the user directory: %s", vdev, err)
	}
	coupleParams := feilong.UpdateGuestNICParams {
		Couple:		&couple,
		Active:		&active,
		VSwitch:	vswitch,
	}
	return client.UpdateGuestNIC(userid, vdev, &coupleParams)
}

// Enough for the operating system to shut down, for the guest to start again, and for the IP address to be obtained
const defaultUpdateTimeout = 15 * time.Minute

// Below this update timeout, the guest could not even be stopped and started again
const minUpdateTimeout = time.Minute

// Ask the operating system to shut down, then wait until the guest is logged off.
// Feilong may stop waiting before the guest is logged off, or log it off too early
// (see https://github.com/openmainframeproject/feilong/issues/1013)
func stopGuest(ctx context.Context, client *feilong.Client, userid string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)

	// stay below the usual HTTP timeouts of the web server and of the client (300 seconds),
	// and within the update timeout: the request cannot be interrupted
	softStopTimeout := 240
	if seconds := int(timeout.Seconds()); seconds < softStopTimeout {
		softStopTimeout = seconds
	}
	softStopParams := feilong.SoftStopGuestParams {
		Timeout:	softStopTimeout,
	}
	softStopErr := client.SoftStopGuest(userid, &softStopParams)
	if softStopErr != nil {
		// Feilong gave up waiting, but the shutdown may go on
		tflog.Info(ctx, "Soft stop of " + userid + " reported an error, still waiting for the guest to log off: " + softStopErr.Error())
	}

	waitFunction := func() (interface{}, string, error) {
		powerState, err := client.GetGuestPowerState(userid)
		if err != nil {
			return nil, "", err
		}
		return powerState.Output, powerState.Output, nil
	}
	stateConf := &oldresource.StateChangeConf {
		Pending:	[]string { "on" },
		Target:		[]string { "off" },
		Refresh:	waitFunction,
		Timeout:	time.Until(deadline),
		MinTimeout:	5 * time.Second,
	}
	_, err := stateConf.WaitForStateContext(ctx)
	if err != nil && softStopErr != nil {
		return fmt.Errorf("the guest was not stopped within the update timeout (%s): %s (after soft stop error: %s)", timeout, err, softStopErr)
	}
	if err != nil {
		return fmt.Errorf("the guest was not stopped within the update timeout (%s): %s", timeout, err)
	}
	return nil
}

// After the guest was not stopped in time: start it again if it is stopped by now, or tell what to expect
func stopFailure(client *feilong.Client, userid string, stopErr error) diag.Diagnostics {
	var diags diag.Diagnostics
	powerState, err := client.GetGuestPowerState(userid)
	if err != nil {
		diags.AddError("Shutdown Error", fmt.Sprintf("Got error: %s; power state unknown: %s", stopErr, err))
		return diags
	}
	if powerState.Output == "off" {
		err = client.StartGuest(userid, nil)
		if err != nil {
			diags.AddError("Shutdown Error", fmt.Sprintf("Got error: %s; the guest was stopped too late and could not be started again: %s", stopErr, err))
			return diags
		}
		diags.AddError("Shutdown Error", fmt.Sprintf("Got error: %s; the guest was stopped too late, and was started again without the changes", stopErr))
		return diags
	}
	// a new stop request during the shutdown would log the guest off at once (seen with Feilong using SMAPI)
	diags.AddError("Shutdown Error", fmt.Sprintf("Got error: %s; the operating system may still be shutting down: the guest will then stay stopped, without the changes. " +
		"Wait until it is stopped before applying again: a new stop request would log it off at once", stopErr))
	return diags
}

// Memory size in the format expected by the resize functions of Feilong: 1 to 4 digits, then M or G
func resizeMemorySize(megabytes int) (string, error) {
	if megabytes <= 9999 {
		return strconv.Itoa(megabytes) + "M", nil
	}
	if megabytes % 1024 == 0 && megabytes / 1024 <= 9999 {
		return strconv.Itoa(megabytes / 1024) + "G", nil
	}
	return "", fmt.Errorf("cannot express %d megabytes with at most 4 digits in M or G", megabytes)
}

// What Read() observes of a guest, running or stopped
type observedGuest struct {
	running		bool
	memoryMB	int
	diskCylinders	int	// size of the first minidisk
	vswitch		string	// virtual switch of the first network adapter
	mac		string	// MAC address of the first network adapter, empty if unknown
	ipAddress	string	// IP address of the first network adapter, unknown when the guest is stopped
	ipVersion	string
}

// Observe a running guest
func observeRunningGuest(client *feilong.Client, userid string, guestInfo *feilong.GetGuestInfoResult) (*observedGuest, error) {
	observed := observedGuest {
		running:	true,
		memoryMB:	guestInfo.Output.MaxMemKB / 1_024,
	}

	minidisksInfo, err := client.GetGuestMinidisksInfo(userid)
	if err != nil {
		return nil, fmt.Errorf("Minidisks Querying Error: %s", err)
	}
	if len(minidisksInfo.Output.Minidisks) < 1 {
		return nil, fmt.Errorf("Minidisk Not Found Error")
	}
	firstMinidisk := minidisksInfo.Output.Minidisks[0]
	if firstMinidisk.DeviceUnits != "Cylinders" {
		return nil, fmt.Errorf("Unknown Minidisk Unit Error: %s", firstMinidisk.DeviceUnits)
	}
	observed.diskCylinders = firstMinidisk.DeviceSize

	adaptersInfo, err := client.GetGuestAdaptersInfo(userid)
	if err != nil {
		return nil, fmt.Errorf("Network Adapter Info Querying Error: %s", err)
	}
	if len(adaptersInfo.Output.Adapters) < 1 {
		return nil, fmt.Errorf("Network Adapter Not Found Error")
	}
	firstAdapter := adaptersInfo.Output.Adapters[0]
	observed.vswitch = firstAdapter.LANName
	if !isMulticastMAC(firstAdapter.MACAddress) {
		// z/VM may report a multicast address, for example on a network without IPv4 address
		observed.mac = firstAdapter.MACAddress
	}
	observed.ipAddress = firstAdapter.IPAddress
	observed.ipVersion = firstAdapter.IPVersion

	return &observed, nil
}

// Observe a stopped guest, from its user directory entry, for example:
//   USER TEST LBYONLY 2G 64G G
//   NICDEF 1000 TYPE QDIO DEVICES 3 MACID 020504 LAN SYSTEM VSUMA
//   MDISK 0100 3390 23401 14564 VMPL01 MR
// (when the guest is stopped, Feilong reports the maximum memory instead of the initial one,
// and cannot query the minidisks and the network adapters)
func observeStoppedGuest(client *feilong.Client, userid string) (*observedGuest, error) {
	definition, err := client.ShowGuestDefinition(userid)
	if err != nil {
		return nil, fmt.Errorf("Guest Definition Querying Error: %s", err)
	}

	observed := observedGuest {
		running:	false,
		memoryMB:	-1,
		diskCylinders:	-1,
	}
	foundNIC := false
	for _, line := range definition.Output.UserDirect {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch {
		case fields[0] == "USER" && len(fields) >= 4 && observed.memoryMB < 0:
			observed.memoryMB, err = convertToMegabytes(fields[3])
			if err != nil {
				return nil, fmt.Errorf("Memory Size Error: %s in \"%s\"", err, line)
			}
		case fields[0] == "MDISK" && len(fields) >= 5 && observed.diskCylinders < 0:
			if fields[2] != "3390" {
				return nil, fmt.Errorf("Unknown Minidisk Unit Error: device type %s", fields[2])
			}
			observed.diskCylinders, err = strconv.Atoi(fields[4])
			if err != nil {
				return nil, fmt.Errorf("Minidisk Size Error: %s in \"%s\"", err, line)
			}
		case fields[0] == "NICDEF" && !foundNIC:
			foundNIC = true
			for i := 0; i + 2 < len(fields); i++ {
				if fields[i] == "LAN" && fields[i + 1] == "SYSTEM" {
					observed.vswitch = fields[i + 2]
				}
			}
		}
	}
	if observed.memoryMB < 0 {
		return nil, fmt.Errorf("Memory Size Not Found Error")
	}
	if observed.diskCylinders < 0 {
		return nil, fmt.Errorf("Minidisk Not Found Error")
	}
	if !foundNIC {
		return nil, fmt.Errorf("Network Adapter Not Found Error")
	}

	return &observed, nil
}

const waitingMsg string = "Still waiting for IP address"
const obtainedMsg string = "IP address obtained"

func waitForLease(ctx context.Context, client *feilong.Client, userid string, macAddress *string, ipAddress *string) error {
	waitFunction := func() (interface{}, string, error) {
		err := getAddresses(client, userid, macAddress, ipAddress)
		if err != nil {
			return false, "", err
		}
		if *ipAddress == "" {
			return false, waitingMsg, nil
		}
		return true, obtainedMsg, nil
	}

	stateConf := &oldresource.StateChangeConf {
		Pending:	[]string { waitingMsg },
		Target:		[]string { obtainedMsg },
		Refresh:	waitFunction,
		Timeout:	90 * time.Second,
		MinTimeout:	3 * time.Second,
		Delay:		5 * time.Second,
	}
	_, err := stateConf.WaitForStateContext(ctx)
	return err
}

func getAddresses(client *feilong.Client, userid string, macAddress *string, ipAddress *string) error {
	result, err := client.GetGuestAdaptersInfo(userid)
	if err != nil {
		return err
	}

	if len(result.Output.Adapters) == 0 {
		return errors.New("Adapters Query Error")
	}
	*macAddress = result.Output.Adapters[0].MACAddress
	*ipAddress = result.Output.Adapters[0].IPAddress
	return nil
}
