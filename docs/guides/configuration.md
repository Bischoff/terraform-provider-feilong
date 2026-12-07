---
page_title: "Configuration of the Provider"
---

## Configuration of the Provider

### Global Structure of the Configuration File

The `main.tf` file is made of the following sections:

```terraform
terraform {
  (...)
}

provider "feilong" {
  (...)
}

(other providers)


resource "feilong_cloudinit_params" "(some name)" {
  (...)
}

resource "feilong_vswitch" "(some name)" {
  (...)
}

resource "feilong_guest" "(some name)" {
  (...)
}

(other resources for Feilong)

(other resources for the other providers)


output "feilong_guest_mac_address" {
  value = feilong_guest.(some name).mac_address
}

output "feilong_guest_ip_address" {
  value = feilong_guest.(some name).ip_address
}

(other values for output)
```

The `terraform` section allows to define the required versions of Terraform or OpenTofu and of the various providers. The `provider` section allows to define global settings, like the IP address or the domain name of the Feilong connector. Both are described more in details in the [Global Parameters](#global-parameters) section below.

The `feilong_cloudinit_params` resource sections allow to create locally a file that can be used to store parameters for [cloud-init](https://github.com/canonical/cloud-init) during the initial deployment. It is described more in details in the [feilong_cloudinit_params](../resources/cloudinit_params.md) page.

The `feilong_vswitch` resource sections allow to create s/390 [virtual switches](https://www.redbooks.ibm.com/redbooks/pdfs/sg247023.pdf), in the case that the existing vswitches do not match your needs. They are described more in details in the [feilong_vswitch](../resources/vswitch.md) page.

The `feilong_guest` resource sections allow to create s/390 guest VMs (`userid`s in z/VM parlance). They are described more in details in the [feilong_guest](../resources/guest.md) page.

The `output` sections allow to display computed values at the end of the terraform deployment. These are values that were unknown at the start of the deployment.

Terraform and OpenTofu also have the notion of "data sources". They are currently not used in the Terraform provider for Feilong.


### Global Parameters

Here is an example of global parameters:

```terraform
terraform {
  // for OpenTofu:
  required_version = ">= 1.6.0"
  // or, for Terraform:
  // required_version = ">= 1.0.10"
  required_providers {
    feilong = {
      source = "bischoff/feilong"
      version = "0.1.2"
    }
  }
}

provider "feilong" {
  connector   = "http://feilong.example.org"
  admin_token = "zvX2mFxuj8HcrYkAacLReV0RTQ0K5IIEighOR9F8AG"
  local_user  = "johndoe@client.example.org"
}
```


#### Terraform Section

The `terraform` section is mandatory. The possible variables are:

 * `required_version`: the version of Terraform or OpenTofu itself.
 * `required_providers`: a map of all providers to use in this deployment. For each of them, the `source` (from the Terraform or the OpenTofu registry) and the `version` are needed.

You can bypass the Terraform or OpenTofu registry by compiling the Terraform provider yourself, and by creating the a symbolic link like this:

```bash
# -- Terraform --
# mkdir -p /usr/share/terraform/plugins/registry.terraform.io/bischoff/feilong/0.1.2/linux_amd64/
# cd /usr/share/terraform/plugins/registry.terraform.io/bischoff/feilong/0.1.2/linux_amd64/
# ln -s /home/someuser/bin/terraform-provider-feilong
# -- OpenTofu --
# mkdir -p /usr/share/terraform/plugins/registry.opentofu.org/bischoff/feilong/0.1.2/linux_amd64/
# cd /usr/share/terraform/plugins/registry.opentofu.org/bischoff/feilong/0.1.2/linux_amd64/
# ln -s <GOPATH>/bin/terraform-provider-feilong
```


#### Feilong Provider Section

The `provider` section is mandatory. The possible variables are:

 * `connector` (mandatory): the URL of the z/VM connector, i.e. the VM where Feilong runs. Allowed protocols are `http://` and `https://`.
 * `admin_token` (optional): the secret shared with the z/VM connector for authentication, in case this was set up. See the [Token Usage](https://feilong.readthedocs.io/en/latest/setuphttpd.html#token-usage) chapter of the Feilong documentation for more information on how to set this up. If you don't want to store it in the `main.tf` file, you can use [Terraform variables](https://developer.hashicorp.com/terraform/language/values/variables) to pass it at run time.
 * `local_user` (optional): user name and IP address or domain name of the workstation where you run terraform. You need to specify it if you intend to use cloud-init parameters and/or network parameters. In that case, you must drop the public SSH key of the z/VM connector into file `.ssh/authorized_keys` in the home directory of that user. This will allow Feilong to upload the cloud-init parameters file and/or the network parameters file.
