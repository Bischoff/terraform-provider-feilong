## Terraform Provider for Feilong

### Introduction and Ecosystem

The Terraform provider for Feilong enables to dynamically deploy guests on a [s/390 system](https://www.ibm.com/history/eserver-zseries) that runs [z/VM](https://www.ibm.com/products/zvm) operating system. It leverages [Feilong](https://openmainframeproject.org/projects/feilong/) connector, which is at the core of the [Cloud Infrastructure Center](https://www.ibm.com/products/cloud-infrastructure-center) of IBM, and its successor, the [IBM Infrastructure Management for Z and LinuxONE](https://www.ibm.com/products/infrastructure-management-for-z-and-linuxone). However, Feilong can be used alone, without a full CIC or IIM deployment.

Feilong offers an HTTP REST API that manages VMs by transmitting requests to the more complex [Systems Management API](https://www.ibm.com/docs/en/zvm/7.2?topic=introduction-smapi-quick-start-guide), also known as SMAPI, or to the [Control Program](https://www.ibm.com/docs/en/zvm/7.4.0?topic=zvm-overview-control-program-cp), also known as CP. The [Go library for Feilong](https://github.com/Bischoff/feilong-client-go) allows to call that REST API in a simple manner from a Go program. The Terraform provider for Feilong relies on that library and is seen by the [Terraform](https://www.terraform.io/) or [OpenTofu](https://opentofu.org/) automation tools as a plugin.

Terraform or OpenTofu relies on `main.tf` files for deploying VMs. The Feilong provider extends the syntax of those configuration files to take into account the specificities of z/VM.

A normal cycle of commands to use the `main.tf` file is:
```bash
$ tofu init
$ tofu apply
(use the VMS)
$ tofu destroy
```
or
```bash
$ terraform init
$ terraform apply
(use the VMS)
$ terraform destroy
```


### Configuration of the Provider

Refer to the following sections:

 * [Configuration of the Provider](guides/configuration.md): structure of the `main.tf` file, `terraform` and `provider` sections
 * [feilong_cloudinit_params](resources/cloudinit_params.md): local files storing cloud-init parameters
 * [feilong_vswitch](resources/vswitch.md): z/VM virtual switches
 * [feilong_guest](resources/guest.md): z/VM guests
