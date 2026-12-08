## 0.1.2 - (unreleased)

BUGS:
 * documentation was not following the structure for providers
 * VLAN id changes of vswitches without authorized users were silently ignored, they now give a warning

FEATURES:
 * explain the operating system versions accepted by Feilong
 * binaries for Linux on IBM Z (s390x) in the releases


## 0.1.1 - 2026-12-07

BUGS:
 * releases were not published in the Terraform registry anymore

FEATURES:
 * require Go 1.24 or later (Go 1.21 is not supported anymore)


## 0.1.0 - 2026-12-06

BUGS:
 * plan and destroy failed when the guest was deleted outside of Terraform
 * changes that cannot be applied were silently accepted, they are now refused
 * vswitch attributes chosen by z/VM caused permanent differences
 * VLAN id changes of vswitches were not applied
 * a lost cloud-init disk (for example after a reboot) was not detected, it is now recreated
 * importing a resource failed with an internal error, import is now explicitly not supported
 * guests created with the default memory size (512M) could not boot, the default is now 2G
 * a stopped guest could not be read (plan and destroy failed), and its vCPUs and memory could not be increased
 * an empty memory or disk size crashed the provider
 * a multicast MAC address reported by z/VM was taken for the MAC address of the guest, and blocked later updates
 * changing only the unit of the memory or disk size was shown as a change in the plan
 * every change made the IP and MAC addresses unknown in the plan, even when they could not change

FEATURES:
 * update base library to version 0.2.0
 * regenerate the cloud-init disk when the hostname or the public key changes
 * decrease the number of vCPUs and the memory size by stopping and restarting the guest
 * new attribute allow_stopping_for_update: changes that stop the guest, including renaming it, are refused unless it is true
 * timeouts block, to limit the time taken by updates (at least 1 minute)
 * wait until the guest is really logged off before applying changes that require stopping it
 * change the virtual switch of the first network interface, without stopping the guest
 * change the disk size by destroying and recreating the guest


## 0.0.11 - 2026-12-04

BUGS:
 * update base library to version 0.1.8
 * updates failed when the userid was not declared
 * avoid crash when the MAC address is not declared or not known yet

FEATURES:
 * rename the guest when the userid changes


## 0.0.10 - 2026-11-01

BUGS:
 * desired MAC is a purely optional parameter
 * 60 seconds timeout is not enough for SLES 16
 * Feilong documentation has moved

FEATURES:
 * mention IIM in the doc


## 0.0.9 - 2025-12-08

BUGS:
 * configure first network interface at OS level
 * booleans did not always get marshalled into json

FEATURES:
 * allow to configure static IPs


## 0.0.8 - 2025-11-29

BUGS:
 * updated base library to version 0.1.4


## 0.0.7 - 2025-11-28

FEATURES:
 * Read() for custom switch
 * Update() for custom switch
 * new `adapter_address` parameter for guest
 * building and usage instructions for OpenTofu


## 0.0.6 - 2024-02-18

FEATURES:
 * Read() for feilong guest
 * Update() for feilong guest


## 0.0.5 - 2023-12-24

FEATURES:
 * removed support for network parameters


## 0.0.4 - 2023-12-16

FEATURES:
 * support for authentication token
 * support for HTTPS


## 0.0.3 - 2023-12-11

FEATURES:
 * support for custom switches


## 0.0.2 - 2023-12-02

FEATURES:
 * returns IP address of guest


## 0.0.1 - 2023-11-15

FEATURES:
 * first skeleton for provider
 * can create and delete guests
 * unfinished acceptance tests
