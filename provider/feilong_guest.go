/**
  Copyright Contributors to the Feilong Project.

  SPDX-License-Identifier: Apache-2.0
**/

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"strconv"
	"errors"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/Bischoff/feilong-client-go"
)

func feilongGuest() *schema.Resource {
	return &schema.Resource{
		Description:	"Feilong guest VM resource",

		CreateContext:	feilongGuestCreate,
		ReadContext:	feilongGuestRead,
		UpdateContext:	feilongGuestUpdate,
		DeleteContext:	feilongGuestDelete,
		CustomizeDiff:	feilongGuestCustomizeDiff,

		Timeouts:	&schema.ResourceTimeout {
			// enough for the operating system to shut down, for the guest to start again,
			// and for the IP address to be obtained
			Update:	schema.DefaultTimeout(15 * time.Minute),
		},

		Schema: map[string]*schema.Schema{
			"name": {
				Description:	"Arbitrary name for the resource",
				Type:		schema.TypeString,
				Required:	true,
			},
			"userid": {
				Description:	"System name for z/VM",
				Type:		schema.TypeString,
				Optional:	true,
				Computed:	true,
			},
			"vcpus": {
				Description:	"Virtual CPUs count",
				Type:		schema.TypeInt,
				Optional:	true,
				Default:	1,
			},
			"memory": {
				Description:	"Memory size with unit (G, M, K, B)",
				Type:		schema.TypeString,
				Optional:	true,
				// with the default maximum memory of Feilong (64G), Linux needs about 1G at boot
				Default:	"2G",
				DiffSuppressFunc: func(k, oldValue, newValue string, d *schema.ResourceData) bool {
					// do not change anything if value equal but a different unit
					return sameSize(oldValue, newValue)
				},
			},
			"disk": {
				Description:	"Disk size of first disk with unit (T, G, M, K, B)",
				Type:		schema.TypeString,
				Optional:	true,
				Default:	"10G",
				// we could use the size of the image file instead
				// z/VM cannot grow the minidisk of a Linux guest while keeping its contents
				ForceNew:	true,
				DiffSuppressFunc: func(k, oldValue, newValue string, d *schema.ResourceData) bool {
					// do not recreate the guest if value equal but a different unit
					return sameSize(oldValue, newValue)
				},
			},
			"image": {
				Description:	"Image name",
				Type:		schema.TypeString,
				Required:	true,
			},
			"os_version": {
				Description:	"Operating system version, e.g. sles15.7",
				Type:		schema.TypeString,
				Required:	true,
			},
			"adapter_address": {
				Description:	"Desired virtual device of first interface",
				Type:		schema.TypeString,
				Optional:	true,
				Default:	"1000",
			},
			"method": {
				Description:	"Network method used to configure first interface",
				Type:		schema.TypeString,
				Optional:	true,
				Default:	"dhcp",
			},
			"ip": {
				Description:	"Desired IPv4 address of first interface",
				Type:		schema.TypeString,
				Optional:	true,
			},
			"dns_servers": {
				Description:	"List of DNS servers associated to first interface",
				Type:		schema.TypeList,
				Elem:		&schema.Schema { Type: schema.TypeString, },
				Optional:	true,
			},
			"gateway": {
				Description:	"IPv4 address of gateway for first interface",
				Type:		schema.TypeString,
				Optional:	true,
			},
			"network": {
				Description:	"Network of first interface in CIDR notation",
				Type:		schema.TypeString,
				Optional:	true,
			},
			"mac": {
				Description:	"Desired MAC address of first interface",
				Type:		schema.TypeString,
				Optional:	true,
			},
			"vswitch": {
				Description:	"Name of virtual switch to connect to",
				Type:		schema.TypeString,
				Optional:	true,
				Default:	"DEVNET",
			},
			"cloudinit_params": {
				Description:	"Path to cloud-init parameters file",
				Type:		schema.TypeString,
				Optional:	true,
			},
			"allow_stopping_for_update": {
				Description:	"Allow to stop and restart the guest when a change requires it (default: false)",
				Type:		schema.TypeBool,
				Optional:	true,
				// no Default: existing guests would show a difference after an upgrade of the provider
			},
			"mac_address": {
				Description:	"MAC address of first interface after deployment",
				Type:		schema.TypeString,
				Computed:	true,
			},
			"ip_address": {
				Description:	"IP address of first interface after deployment",
				Type:		schema.TypeString,
				Computed:	true,
			},
		},
	}
}

func feilongGuestCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	// Compute computed fields
	resourceName := d.Get("name").(string)
	userid := d.Get("userid").(string)
	if userid == "" {
		userid = strings.ToUpper(resourceName)
		if (len(userid) > 8) {
			userid = userid[:8]
		}
		d.Set("userid", userid)
	}

	// Compute values passed to Feilong API but not part of the data model
	size := d.Get("disk").(string)
	vcpus := d.Get("vcpus").(int)
	memory, err := convertToMegabytes(d.Get("memory").(string))
	if err != nil {
		return diag.Errorf("Conversion Error: %s", err)
	}
	image := d.Get("image").(string)
	osVersion := d.Get("os_version").(string)
	adapterAddress := d.Get("adapter_address").(string)
	method := d.Get("method").(string)
	ip := d.Get("ip").(string)
	dnsServers := []string{}
	for _, server := range d.Get("dns_servers").([]interface{}) {
		dnsServers = append(dnsServers, server.(string))
	}
	gateway := d.Get("gateway").(string)
	network := d.Get("network").(string)
	mac := d.Get("mac").(string)
	vswitch := d.Get("vswitch").(string)
	cloudinitParams := d.Get("cloudinit_params").(string)
	localUser := meta.(*apiClient).LocalUser

	// Create the guest
	client := meta.(*apiClient).Client
	isBootDisk := true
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
		return diag.Errorf("Creation Error: %s", err)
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
		return diag.Errorf("Network Interface Configuration Error: %s", err)
	}

	// Couple the first network interface with the virtual switch
	couple := true
	updateNICParams := feilong.UpdateGuestNICParams {
		Couple:		&couple,
		VSwitch:	vswitch,
	}
	err = client.UpdateGuestNIC(userid, adapterAddress, &updateNICParams)
	if err != nil {
		return diag.Errorf("NIC Coupling Error: %s", err)
	}

	// Deploy the guest
	deployParams := feilong.DeployGuestParams {
		Image:		image,
		TransportFiles:	cloudinitParams,
		RemoteHost:	localUser,
	}
	err = client.DeployGuest(userid, &deployParams)
	if err != nil {
		return diag.Errorf("Deployment Error: %s", err)
	}

	// Start the guest
	err = client.StartGuest(userid, nil)
	if err != nil {
		return diag.Errorf("Startup Error: %s", err)
	}

	// Wait until the guest gets an IP address
	var macAddress string
	var ipAddress string
	err = waitForLease(ctx, client, userid, &macAddress, &ipAddress)
	if err != nil {
		return diag.Errorf("Error Waiting for an IP Address: %s", err)
	}
	err = d.Set("mac_address", macAddress)
	if err != nil {
		return diag.Errorf("MAC Address Registration Error: %s", err)
	}
	err = d.Set("ip_address", ipAddress)
	if err != nil {
		return diag.Errorf("IP Address Registration Error: %s", err)
	}

	// Write logs using the tflog package
	tflog.Trace(ctx, "created a Feilong guest resource")

	// Set resource identifier
	d.SetId(resourceName)

	return nil
}

func feilongGuestRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*apiClient).Client
	userid := d.Get("userid").(string)

	// Obtain info about this guest
	guestInfo, err := client.GetGuestInfo(userid)
	if feilong.IsNotFound(err) {
		// the guest was deleted outside of Terraform: remove it from the state
		tflog.Warn(ctx, "Guest " + userid + " not found, removing it from the state")
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.Errorf("Guest Querying Error: %s", err)
	}

	// Read number of vCPUs
	err = d.Set("vcpus", guestInfo.Output.NumCPUs)
	if err != nil {
		return diag.Errorf("Virtual CPUs Setting Error: %s", err)
	}

	// Obtain memory, first minidisk and first network adapter info: from the running guest,
	// or from the user directory when the guest is stopped (the queries of the running guest fail then)
	var observed *observedGuest
	if guestInfo.Output.PowerState == "off" {
		observed, err = observeStoppedGuest(client, userid)
	} else {
		observed, err = observeRunningGuest(client, userid, guestInfo)
	}
	if err != nil {
		return diag.Errorf("%s", err)
	}

	// Read memory
	declaredMemory, err := convertToMegabytes(d.Get("memory").(string))
	if err != nil {
		return diag.Errorf("Conversion Error: %s", err)
	}
	obtainedMemory := observed.memoryMB
	if declaredMemory == obtainedMemory {
		// do not overwrite memory if value equal but a different unit
		tflog.Info(ctx, "Not replacing memory size " + d.Get("memory").(string) + " with equal value " + strconv.Itoa(obtainedMemory) + "M")
	} else {
		err = d.Set("memory", strconv.Itoa(obtainedMemory) + "M")
		if err != nil {
			return diag.Errorf("Memory Setting Error: %s", err)
		}
	}

	// Read disk size
	declaredDiskSize, err := convertToMegabytes(d.Get("disk").(string))
	if err != nil {
		return diag.Errorf("Conversion Error: %s", err)
	}
	// tracks/cylinder=15  blocks/track=12  kilobytes/block=4  15*12*4=720
	obtainedDiskSize := (observed.diskCylinders * 720) / 1_024
	if declaredDiskSize == obtainedDiskSize {
		// do not overwrite disk size if value equal but a different unit
		tflog.Info(ctx, "Not replacing disk size " + d.Get("disk").(string) + " with equal value " + strconv.Itoa(obtainedDiskSize) + "M")
	} else {
		err = d.Set("disk", strconv.Itoa(obtainedDiskSize) + "M")
		if err != nil {
			return diag.Errorf("Disk Setting Error: %s", err)
		}
	}

	// Read virtual switch name
	err = d.Set("vswitch", observed.vswitch)
	if err != nil {
		return diag.Errorf("VSwitch Setting Error: %s", err)
	}

	// TODO: read adapter virtual device address

	// Read MAC address
	declaredMAC := d.Get("mac").(string)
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
		err = d.Set("mac", obtainedMAC)
		if err != nil {
			return diag.Errorf("MAC Address Setting Error: %s", err)
		}
	}

	// Read IP address
	declaredIPAddress := d.Get("ip_address").(string)
	obtainedIPAddress := observed.ipAddress
	if !observed.running {
		// keep the last known IP address while the guest is stopped
		tflog.Info(ctx, "Not replacing IP address " + declaredIPAddress + " as the guest is stopped")
	} else if observed.ipVersion == "6" && strings.HasPrefix(obtainedIPAddress, "fe80:") {
		// do not overwrite an IPv4 address with a link-local IPv6 address
		tflog.Info(ctx, "Not replacing IP address " + declaredIPAddress + " with an IPv6 link-local address " + obtainedIPAddress)
	} else {
		err = d.Set("ip_address", obtainedIPAddress)
		if err != nil {
			return diag.Errorf("IP Address Setting Error: %s", err)
		}
	}

	// CAVEATS:
	//  - the image used during the deployment cannot be determined after the deployment
	//  - the cloud init image used during the deployment cannot be determined after the deployment
	//  - the network method, IP address, DNS servers, gateway and network used during the deployment cannot be determined after the deployment

	return nil
}

func feilongGuestUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*apiClient).Client
	userid := d.Get("userid").(string)

	// Refuse changes that cannot be applied, before changing anything
	diags := refuseChanges(d, []immutableAttribute {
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
	})
	if diags != nil {
		return diags
	}

	// Refuse update timeouts too short to stop and restart the guest, before changing anything
	if d.Timeout(schema.TimeoutUpdate) < minUpdateTimeout {
		d.Partial(true)
		return diag.Errorf("The update timeout (%s) must be at least %s", d.Timeout(schema.TimeoutUpdate), minUpdateTimeout)
	}

	// Address changes that require stopping the guest, all together;
	// on a stopped guest, address all the vCPUs and memory changes that way: live resizing requires a running guest
	offline := len(stopReasons(d, allKnown)) > 0
	if !offline && d.HasChanges("vcpus", "memory") {
		oldUserid, _ := d.GetChange("userid")
		powerState, err := client.GetGuestPowerState(oldUserid.(string))
		if err != nil {
			d.Partial(true)
			return diag.Errorf("Power State Querying Error: %s", err)
		}
		offline = powerState.Output == "off"
	}
	if offline {
		diags := updateStoppedGuest(ctx, d, client)
		if diags.HasError() {
			return diags
		}
		userid = d.Get("userid").(string)
	} else {
		// Address vCPUs increases
		if d.HasChange("vcpus") {
			oldValue, newValue := d.GetChange("vcpus")
			oldvCPUs := oldValue.(int)
			newvCPUs := newValue.(int)
			liveResizeCPUsParams := feilong.LiveResizeGuestCPUsParams {
				CPUCount: newvCPUs,
			}
			err := client.LiveResizeGuestCPUs(userid, &liveResizeCPUsParams)
			if err != nil {
				d.Set("vcpus", oldvCPUs)
				return diag.Errorf("CPUs resizing error: %s", err)
			}
			tflog.Info(ctx, "Increased number of vCPUs from " + strconv.Itoa(oldvCPUs) + " to " + strconv.Itoa(newvCPUs))
		}

		// Address memory increases
		if d.HasChanges("memory") {
			oldValue, newValue := d.GetChange("memory")
			oldMemoryMB, err := convertToMegabytes(oldValue.(string))
			if err != nil {
				d.Set("memory", oldValue.(string))
				return diag.Errorf("Conversion Error: %s", err)
			}
			newMemoryMB, err := convertToMegabytes(newValue.(string))
			if err != nil {
				d.Set("memory", oldValue.(string))
				return diag.Errorf("Conversion Error: %s", err)
			}
			if newMemoryMB > oldMemoryMB {
				liveResizeMemoryParams := feilong.LiveResizeGuestMemoryParams {
					Size: newValue.(string),
				}
				err = client.LiveResizeGuestMemory(userid, &liveResizeMemoryParams)
				if err != nil {
					d.Set("memory", oldValue.(string))
					return diag.Errorf("Memory resizing error: %s", err)
				}
				tflog.Info(ctx, "Increased memory size from " + oldValue.(string) + " to " + newValue.(string))
			} else {
				tflog.Info(ctx, "Not replacing memory size " + oldValue.(string) + " with equal value " + newValue.(string))
			}
		}
	}

	// Address desired MAC changes
	if d.HasChange("mac") {
		oldValue, newValue := d.GetChange("mac")
		oldMAC := oldValue.(string)
		newMAC := newValue.(string)
		if newMAC == "" {
			// the MAC address is not declared anymore: keep the current one
			tflog.Info(ctx, "Not removing MAC address " + oldMAC)
		} else if !sameMACSuffix(newMAC, oldMAC) {
			// we could delete the network interface and create a new one, but then it would not be same interface anymore
			d.Set("mac", oldMAC)
			return diag.Errorf("Cannot change MAC address of main interface from \"%s\" to \"%s\"", oldMAC, newMAC)
		} else {
			tflog.Info(ctx, "Not replacing MAC address " + oldMAC + " with other MAC address with same last 3 hex bytes " + newMAC)
		}
	}

	// Address desired vswitch changes
	if d.HasChange("vswitch") {
		oldValue, newValue := d.GetChange("vswitch")
		oldVSwitch := oldValue.(string)
		newVSwitch := newValue.(string)
		ipAddress, err := changeVSwitch(ctx, client, userid, d.Get("adapter_address").(string), oldVSwitch, newVSwitch)
		if err != nil {
			oldIPAddress, _ := d.GetChange("ip_address")
			d.Set("vswitch", oldVSwitch)
			d.Set("ip_address", oldIPAddress)
			return diag.Errorf("VSwitch Changing Error: %s", err)
		}
		if ipAddress != nil {
			d.Set("ip_address", *ipAddress)
		} else {
			// the IP address is unknown in the plan: keep the last known one
			oldIPAddress, _ := d.GetChange("ip_address")
			d.Set("ip_address", oldIPAddress)
		}
	}

	return nil
}

func feilongGuestDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*apiClient).Client
	userid := d.Get("userid").(string)

	// Delete the guest
	err := client.DeleteGuest(userid)
	if feilong.IsNotFound(err) {
		// the guest is not managed by Feilong anymore: nothing to delete
		tflog.Warn(ctx, "Guest " + userid + " not found, considering it deleted")
		return nil
	}
	if err != nil {
		return diag.Errorf("Deletion Error: %s", err)
	}

	return nil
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

// Rename a guest, stopping it before and starting it again after if it was running
// Changes that require stopping the guest

// The values of the changed attributes, from the plan (*schema.ResourceDiff) or during the update (*schema.ResourceData)
type changeGetter interface {
	GetChange(key string) (interface{}, interface{})
	HasChange(key string) bool
}

// Tell whether two sizes with units are equal, for example "10G" and "10240M"
func sameSize(size1 string, size2 string) bool {
	megabytes1, err1 := convertToMegabytes(size1)
	megabytes2, err2 := convertToMegabytes(size2)
	return err1 == nil && err2 == nil && megabytes1 == megabytes2
}

func allKnown(key string) bool {
	return true
}

// Explain why the planned changes require stopping the guest, if they do.
// known() tells whether the new value of an attribute is already known
func stopReasons(d changeGetter, known func(string) bool) []string {
	var reasons []string

	if d.HasChange("userid") && known("userid") {
		oldValue, newValue := d.GetChange("userid")
		if oldValue.(string) != "" && !strings.EqualFold(oldValue.(string), newValue.(string)) {
			reasons = append(reasons, "renaming the guest")
		}
	}
	if d.HasChange("vcpus") && known("vcpus") {
		oldValue, newValue := d.GetChange("vcpus")
		if newValue.(int) < oldValue.(int) {
			reasons = append(reasons, "decreasing the number of vCPUs")
		}
	}
	if d.HasChange("memory") && known("memory") {
		oldValue, newValue := d.GetChange("memory")
		oldMemoryMB, err1 := convertToMegabytes(oldValue.(string))
		newMemoryMB, err2 := convertToMegabytes(newValue.(string))
		// conversion errors are reported later
		if err1 == nil && err2 == nil && newMemoryMB < oldMemoryMB {
			reasons = append(reasons, "decreasing the memory size")
		}
	}
	return reasons
}

// Refuse at plan time the changes that require stopping the guest, unless explicitly allowed
func feilongGuestCustomizeDiff(ctx context.Context, d *schema.ResourceDiff, meta any) error {
	if d.Id() == "" {
		return nil
	}

	// the IP address may change with the network
	if d.HasChange("vswitch") {
		err := d.SetNewComputed("ip_address")
		if err != nil {
			return err
		}
	}

	// the guest is recreated when the disk size changes: nothing needs stopping it
	if d.HasChange("disk") {
		oldValue, newValue := d.GetChange("disk")
		if !d.NewValueKnown("disk") || !sameSize(oldValue.(string), newValue.(string)) {
			return nil
		}
	}

	if d.Get("allow_stopping_for_update").(bool) {
		return nil
	}
	reasons := stopReasons(d, d.NewValueKnown)
	if len(reasons) > 0 {
		return fmt.Errorf("%s requires stopping and restarting the guest: set allow_stopping_for_update = true to allow it",
			strings.Join(reasons, " and "))
	}
	return nil
}

// Stop the guest if needed, apply the changes that require it, and start the guest again.
// After an error, the guest is started again if possible, and the attributes keep the values in effect
func updateStoppedGuest(ctx context.Context, d *schema.ResourceData, client feilong.Client) diag.Diagnostics {
	oldUseridValue, newUseridValue := d.GetChange("userid")
	oldUserid := oldUseridValue.(string)
	oldvCPUsValue, newvCPUsValue := d.GetChange("vcpus")
	oldMemoryValue, newMemoryValue := d.GetChange("memory")
	keepOld := func(keys ...string) {
		for _, key := range keys {
			oldValue, _ := d.GetChange(key)
			d.Set(key, oldValue)
		}
	}

	// check the new values before stopping the guest
	newUserid := newUseridValue.(string)
	rename := !strings.EqualFold(oldUserid, newUserid)
	if rename && !validUserid.MatchString(newUserid) {
		keepOld("userid", "vcpus", "memory")
		return diag.Errorf("Cannot change userid \"%s\" to \"%s\": 1 to 8 letters or digits expected", oldUserid, newUserid)
	}
	var newMemorySize string
	resizeMemory := false
	if d.HasChange("memory") {
		oldMemoryMB, err := convertToMegabytes(oldMemoryValue.(string))
		newMemoryMB, err2 := convertToMegabytes(newMemoryValue.(string))
		if err == nil {
			err = err2
		}
		if err == nil {
			// do not resize if value equal but a different unit
			resizeMemory = newMemoryMB != oldMemoryMB
			newMemorySize, err = resizeMemorySize(newMemoryMB)
		}
		if err != nil {
			keepOld("userid", "vcpus", "memory")
			return diag.Errorf("Memory Size Error: %s", err)
		}
	}

	// stop the guest
	powerState, err := client.GetGuestPowerState(oldUserid)
	if err != nil {
		keepOld("userid", "vcpus", "memory")
		return diag.Errorf("Power State Querying Error: %s", err)
	}
	wasOn := powerState.Output == "on"
	if wasOn {
		err = stopGuest(ctx, client, oldUserid, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			keepOld("userid", "vcpus", "memory")
			return stopFailure(client, oldUserid, err)
		}
	}

	// apply the changes
	userid := oldUserid
	var failure diag.Diagnostics
	if rename {
		renameParams := feilong.RenameGuestParams {
			NewUserId:	newUserid,
		}
		result, err := client.RenameGuest(userid, &renameParams)
		if err != nil {
			keepOld("userid", "vcpus", "memory")
			failure = diag.Errorf("Renaming Error: %s", err)
		} else {
			tflog.Info(ctx, "Renamed userid " + result.Output.OldUserId + " to " + result.Output.NewUserId)
			userid = newUserid
		}
	}
	if failure == nil && d.HasChange("vcpus") {
		resizeCPUsParams := feilong.ResizeGuestCPUsParams {
			CPUCount:	newvCPUsValue.(int),
		}
		err = client.ResizeGuestCPUs(userid, &resizeCPUsParams)
		if err != nil {
			keepOld("vcpus", "memory")
			failure = diag.Errorf("CPUs Resizing Error: %s", err)
		} else {
			tflog.Info(ctx, "Changed number of vCPUs from " + strconv.Itoa(oldvCPUsValue.(int)) + " to " + strconv.Itoa(newvCPUsValue.(int)))
		}
	}
	if failure == nil && resizeMemory {
		resizeMemoryParams := feilong.ResizeGuestMemoryParams {
			Size:	newMemorySize,
		}
		err = client.ResizeGuestMemory(userid, &resizeMemoryParams)
		if err != nil {
			keepOld("memory")
			failure = diag.Errorf("Memory Resizing Error: %s", err)
		} else {
			tflog.Info(ctx, "Changed memory size from " + oldMemoryValue.(string) + " to " + newMemoryValue.(string))
		}
	}

	// start the guest again, even after a failure
	if wasOn {
		err = client.StartGuest(userid, nil)
		if err != nil {
			return append(failure, diag.Errorf("Startup Error: %s", err)...)
		}

		// wait until the guest is up again
		var macAddress string
		var ipAddress string
		err = waitForLease(ctx, client, userid, &macAddress, &ipAddress)
		if err != nil {
			return append(failure, diag.Errorf("Error Waiting for an IP Address: %s", err)...)
		}
		d.Set("mac_address", macAddress)
		d.Set("ip_address", ipAddress)
	}

	return failure
}

// Move the first network interface to another vswitch, on the running guest too.
// Returns the IP address of the interface after the change, or nil if the guest is stopped
func changeVSwitch(ctx context.Context, client feilong.Client, userid string, vdev string,
		   oldVSwitch string, newVSwitch string) (*string, error) {
	powerState, err := client.GetGuestPowerState(userid)
	if err != nil {
		return nil, fmt.Errorf("power state querying error: %s", err)
	}
	running := powerState.Output == "on"

	// check that the new vswitch exists, before changing anything
	vswitches, err := client.ListVSwitches()
	if err != nil {
		return nil, fmt.Errorf("vswitches listing error: %s", err)
	}
	found := false
	for _, name := range vswitches.Output {
		if strings.EqualFold(name, newVSwitch) {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("vswitch %s does not exist", newVSwitch)
	}

	err = coupleInterface(client, userid, vdev, newVSwitch, running)
	if err != nil && oldVSwitch == "" {
		// the interface was not coupled before
		return nil, fmt.Errorf("cannot couple interface %s to vswitch %s: %s", vdev, newVSwitch, err)
	}
	if err != nil {
		// a failed coupling may leave the interface of the running guest uncoupled: couple it again to the previous vswitch
		rollbackErr := coupleInterface(client, userid, vdev, oldVSwitch, running)
		if rollbackErr != nil {
			return nil, fmt.Errorf("cannot couple interface %s to vswitch %s: %s; then cannot couple it again to vswitch %s: %s",
				vdev, newVSwitch, err, oldVSwitch, rollbackErr)
		}
		return nil, fmt.Errorf("cannot couple interface %s to vswitch %s: %s", vdev, newVSwitch, err)
	}
	tflog.Info(ctx, "Moved interface " + vdev + " of " + userid + " from vswitch " + oldVSwitch + " to vswitch " + newVSwitch)

	if !running {
		return nil, nil
	}
	// the IP address may change, or be lost, with the network
	var macAddress string
	var ipAddress string
	err = getAddresses(client, userid, &macAddress, &ipAddress)
	if err != nil {
		// the change is done anyway: the next refresh will read the IP address
		tflog.Warn(ctx, "Cannot read the IP address of " + userid + " after the vswitch change: " + err.Error())
		return nil, nil
	}
	return &ipAddress, nil
}

// Couple a network interface to a vswitch, on the running guest too if active is true.
// Feilong cannot couple an interface that is already coupled in the user directory, so it is uncoupled there first;
// uncoupling it on the running guest is not needed (the coupling moves it), and fails with Feilong using vmcp
func coupleInterface(client feilong.Client, userid string, vdev string, vswitch string, active bool) error {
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

// Below this update timeout, the guest could not even be stopped and started again
const minUpdateTimeout = time.Minute

// Ask the operating system to shut down, then wait until the guest is logged off.
// Feilong may stop waiting before the guest is logged off, or log it off too early
// (see https://github.com/openmainframeproject/feilong/issues/1013)
func stopGuest(ctx context.Context, client feilong.Client, userid string, timeout time.Duration) error {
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
	stateConf := &resource.StateChangeConf {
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
func stopFailure(client feilong.Client, userid string, stopErr error) diag.Diagnostics {
	powerState, err := client.GetGuestPowerState(userid)
	if err != nil {
		return diag.Errorf("Shutdown Error: %s; power state unknown: %s", stopErr, err)
	}
	if powerState.Output == "off" {
		err = client.StartGuest(userid, nil)
		if err != nil {
			return diag.Errorf("Shutdown Error: %s; the guest was stopped too late and could not be started again: %s", stopErr, err)
		}
		return diag.Errorf("Shutdown Error: %s; the guest was stopped too late, and was started again without the changes", stopErr)
	}
	// a new stop request during the shutdown would log the guest off at once (seen with Feilong using SMAPI)
	return diag.Errorf("Shutdown Error: %s; the operating system may still be shutting down: the guest will then stay stopped, without the changes. " +
		"Wait until it is stopped before applying again: a new stop request would log it off at once", stopErr)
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
func observeRunningGuest(client feilong.Client, userid string, guestInfo *feilong.GetGuestInfoResult) (*observedGuest, error) {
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
func observeStoppedGuest(client feilong.Client, userid string) (*observedGuest, error) {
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

func waitForLease(ctx context.Context, client feilong.Client, userid string, macAddress *string, ipAddress *string) error {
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

	stateConf := &resource.StateChangeConf {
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

func getAddresses(client feilong.Client, userid string, macAddress *string, ipAddress *string) error {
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
