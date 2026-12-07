## Guest Resources

The guests are the virtual machines provided by z/VM.

Here is an example of `feilong_guest` resource:

```terraform
resource "feilong_guest" "opensuse" {
  name       = "leap"
  memory     = "2G"
  disk       = "20G"
  image      = "opensuse156"
  os_version = "sles15.6"

  // optional parameters:
  userid           = "LINUX097"
  vcpus            = 2
  adapter_address  = "0600"
  method           = "static"
  ip               = "10.20.11.5"
  gateway          = "10.20.255.254"
  network          = "10.20.0.0/16"
  dns_servers      = ["10.0.53.53"]
  mac              = "12:34:56:78:9a:bc"
  cloudinit_params = feilong_cloudinit_params.cloudinit.file
  vswitch          = feilong_vswitch.switch.vswitch
  allow_stopping_for_update = true

  timeouts {
    update = "20m"
  }
}
```


### Guest Sections

The `feilong_guest` resource sections are optional. They may be used to define the following options:

 * `name` (mandatory): any arbitrary name to identify this resource. Please try to make it unique.
 * `memory` (optional): desired memory size, as an integer number followed by B, K, M, or G. If omitted, it will be set to `2G`. Decreasing it requires stopping the guest (see [Updating a Guest](#updating-a-guest)).
 * `disk` (optional): desired disk size, as an integer number followed by B, K, M, or G. If omitted, it will be set to `10G`. Changing it destroys the guest and creates it again (see [Replacing a Guest](#replacing-a-guest)).
 * `image` (mandatory): the image used to create the guest. This image has to be prepared as explained in Feilong documentation.
 * `os_version` (mandatory): the Operating System flavour used to configure the network interfaces, for example `sles15.7` will prepare files for Wicked, `rhel10.3` will prepare files for NetworkManager, and `ubuntu26.04` will prepare files for Netplan. Refer to Feilong documentation for the exact list of operating system versions accepted, for a given version of Feilong. Use the `rhel` values for RHEL derivatives like AlmaLinux, and `sles` values for SLES derivatives like openSUSE.
 * `userid` (optional): the desired name of the guest on the z/VM side, maximum 8 characters, all capital letters. If omitted, it will be derived from the `name`. Changing it renames the guest, which requires stopping it (see [Updating a Guest](#updating-a-guest)). The rename operation requires z/VM 7.4 with APAR VM66893.
 * `vcpus` (optional): the desired number of virtual CPUs on the guest. If omitted, it will be set to `1`. Decreasing it requires stopping the guest (see [Updating a Guest](#updating-a-guest)).
 * `adapter_address` (optional): the desired virtual device address of the first network interface of the guest, as 4 hexadecimal digits. If omitted, it will be set to `1000`.
 * `method` (optional): the network method used to configure the first network interface, either `"static"` or `"dhcp"`. If omitted, it will be set to `"dhcp"`.
 * `ip` (optional): with `static` method, the IPv4 address of the first network interface.
 * `dns_servers` (optional): with `static` method, a list of IPv4 addresses of the DNS servers associated to the first network interface.
 * `gateway` (optional): with `static` method, the IPv4 address of the gateway for the first network interface.
 * `network` (optional): with `static` method, the network of the first network interface in CIDR notation.
 * `mac` (optional): the desired MAC address of the first network interface of the guest, as 6 hexadecimal digits separated by colons. Only last 3 bytes will be used, the first 3 will be ignored by Feilong. Feilong will set these first 3 bytes arbitrarily.
 * `cloudinit_params` (optional): the path to a local file containing an ISO 9660 image containing cloud-init parameters in the format used by openstack.
 * `vswitch` (optional): the name of the virtual switch to connect to. If omitted, it will be set to `"DEVNET"`. Changing it moves the first network interface to the new virtual switch, without stopping the guest (see [Updating a Guest](#updating-a-guest)).
 * `allow_stopping_for_update` (optional): set it to `true` to allow changes that require stopping and restarting the guest. If omitted, it is `false`, and such changes are refused when planning. See [Updating a Guest](#updating-a-guest).
 * `timeouts` (optional block): `update` is the maximum time to apply a change, including stopping and restarting the guest, as a number followed by s, m or h. If omitted, it is 15 minutes. It must be at least 1 minute. If the guest is not stopped in time, the changes are not applied: the guest is started again if it is stopped by then, otherwise its shutdown goes on and it stays stopped. In that case, wait until the guest is stopped before applying again: a new stop request during the shutdown logs the guest off at once.

You can prepare the cloud-init parameters file yourself, taking your inspiration from the contents of the `provider/files/cfgdrive/` directory in this project. Alternatively, you can use a `feilong_cloudinit_params` section to prepare it automatically. If you do so, use `feilong_cloudinit_params.<CLOUDINIT_RESOURCE_NAME>.file` instead of a hardcoded path.
In both cases, you must declare the user and hostname of your local machine in `local_user` field of the provider, and accept Feilong's public SSH key.

You can use any already existing vswitch, or use a `feilong_vswitch` section to define your own vswitch. If you do so, use `feilong_vswitch.<VSWITCH_RESOURCE_NAME>.vswitch` instead of a hardcoded name.


### Updating a Guest

> **Warning:** some changes stop the guest and start it again. The services running on the guest are interrupted, and the operating system may not have enough time to stop them cleanly (see below). These changes are refused unless `allow_stopping_for_update = true` is set. Plan them like a maintenance window.

When the configuration of an existing guest changes, the provider applies the changes as follows:

| Attribute | Change | How it is applied |
|---|---|---|
| `vcpus` | increase | live, without stopping the guest |
| `memory` | increase | live, without stopping the guest |
| `vcpus` | decrease | **stop and restart** |
| `memory` | decrease | **stop and restart** |
| `userid` | other name | **stop and restart** (renamed while stopped) |
| `userid` | same name, other case | nothing to do |
| `vswitch` | other virtual switch | live, without stopping the guest; the network of the guest is interrupted briefly, and its IP address may change |
| `disk` | other size | **destroy and recreate** (see [Replacing a Guest](#replacing-a-guest)) |
| `disk` | same size, other unit | nothing to do |
| `name`, `image`, `os_version`, `adapter_address`, `method`, `ip`, `dns_servers`, `gateway`, `network`, `mac`, `cloudinit_params` | any | refused: destroy and recreate the guest instead |

When several changes require a stop, they are applied together, with a single stop and restart. When the guest is already stopped, it stays stopped, but `allow_stopping_for_update = true` is still required. Increasing the number of vCPUs or the memory size of a stopped guest does not require it: the change is applied while the guest stays stopped. While the guest is stopped, `ip_address` keeps its last known value.

#### What happens when the guest is stopped

The provider asks Feilong to stop the guest gracefully (the `softstop` action, see the [Feilong documentation](https://feilong.readthedocs.io/en/latest/restapi.html#softstop-guest)), then waits until the guest is logged off, within the `update` timeout. Feilong first asks the operating system to shut down (`shutdown -h now`, through IUCV), then logs the guest off. How much time the operating system gets depends on the configuration of Feilong (measured with Feilong 1.6.7 on z/VM 7.4):

 * with `use_smapi = True` (the default), the guest is logged off about 10 minutes after the shutdown started, if it is not finished by then;
 * with `use_smapi = False`, the guest is logged off **15 seconds** after the shutdown started, whatever the services are doing (see [Feilong issue #1013](https://github.com/openmainframeproject/feilong/issues/1013)).

If a service needs more time to stop, stop it by yourself before applying the change.

After the change, the guest is started again, and the provider waits until it obtains its IP address. If a change fails while the guest is stopped, the provider still tries to start it again.

> **Warning:** decreasing the memory too much leaves a guest that cannot start. Feilong defines the guests with a maximum memory of 64 GB by default (`user_default_max_memory` in its configuration), and Linux needs about 1/64 of that maximum at boot, around 1 GB, to manage the memory that can be added later. With this default, keep at least 2 GB.


### Replacing a Guest

> **Warning:** replacing a guest destroys it, with all the data on its disk, and creates it again from its image, as when it was created the first time.

Changing the disk size replaces the guest: z/VM cannot grow the disk of a Linux guest while keeping its contents. `terraform plan` shows it with `-/+` and "must be replaced". The guest is destroyed first, then created again with the same name; `allow_stopping_for_update` does not apply.

The new guest is a fresh installation:

 * the data on its disk is lost, and the operating system creates new SSH host keys at first boot;
 * unless `mac` is set, its MAC address may change, and with it an IP address obtained by DHCP;
 * the changes made to the guest outside of Terraform are lost too, including those made to its z/VM user directory entry (links, disks, privileges...).

To make Terraform refuse any plan that destroys the guest, including a replacement, use the `prevent_destroy` lifecycle argument:

```terraform
resource "feilong_guest" "opensuse" {
  ...
  lifecycle {
    prevent_destroy = true
  }
}
```
