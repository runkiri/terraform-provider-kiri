---
page_title: "Deploy a Multi-Cloud Kiri Linux Cluster"
subcategory: "Guides"
description: |-
  End-to-end Terraform workflows for Hetzner Cloud, AWS EC2, Google Cloud (GCP), DigitalOcean, Microsoft Azure, and Proxmox VE.
---

# Deploy a Multi-Cloud Kiri Linux Cluster

Every cloud platform supported by Kiri Linux follows the same 4-step Terraform flow:

1. **Mint a CA-pinned Fleet join token** with `kiri_fleet_token` (`auto_approve = true`), which automatically renders `user_data`, `user_data_toml`, and `user_data_base64`.
2. **Boot Kiri Linux VMs** with your cloud provider (`hcloud_server`, `aws_instance`, `google_compute_instance`, `digitalocean_droplet`, `azurerm_linux_virtual_machine`, or `proxmox_virtual_environment_vm`) passing `kiri_fleet_token.<name>.user_data` (or `user_data_base64` on Azure).
3. **Wait for nodes to enroll** using `data.kiri_fleet_machines` with `wait_for` and `labels`.
4. **Create the HA cluster and export kubeconfig** using `kiri_fleet_cluster` and `data.kiri_fleet_cluster_kubeconfig`, wiring `host` and PEM certs straight into `provider "kubernetes"` or `provider "helm"`.

Scaling workers up or down edits `kiri_fleet_cluster.workers` in place; bumping `desired_image` triggers a canary rolling A/B OS upgrade with 90-second automatic rollback protection.

## Hetzner Cloud

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    hcloud = {
      source  = "hetznercloud/hcloud"
      version = "~> 1.49"
    }
  }
}

variable "hcloud_token" {
  type      = string
  sensitive = true
}

variable "kiri_snapshot_id" {
  type        = string
  description = "Hetzner snapshot ID containing the Kiri Linux cloud.raw image."
}

provider "hcloud" {
  token = var.hcloud_token
}

# Uses KIRI_FLEET_URL, KIRI_FLEET_TOKEN, and KIRI_FLEET_CA_FP from environment.
provider "kiri" {}

resource "kiri_fleet_token" "hetzner" {
  label        = "hetzner-prod"
  labels       = { env = "prod", cloud = "hetzner" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "hcloud_server" "nodes" {
  count       = 3
  name        = "kiri-prod-${count.index + 1}"
  image       = var.kiri_snapshot_id
  server_type = "cax21"
  location    = "nbg1"
  user_data   = kiri_fleet_token.hetzner.user_data
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "prod", cloud = "hetzner" }
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [hcloud_server.nodes]
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod-hetzner"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}

data "kiri_fleet_cluster_kubeconfig" "prod" {
  cluster = kiri_fleet_cluster.prod.name
}

output "k8s_api_host" {
  value = data.kiri_fleet_cluster_kubeconfig.prod.host
}
```

## AWS EC2 (IMDSv2)

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.80"
    }
  }
}

variable "kiri_ami_id" {
  type        = string
  description = "Imported Kiri Linux EBS AMI ID."
}

variable "subnet_id" {
  type = string
}

provider "aws" {
  region = "eu-central-1"
}

provider "kiri" {}

resource "kiri_fleet_token" "aws" {
  label        = "aws-prod"
  labels       = { env = "prod", cloud = "aws" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "aws_instance" "nodes" {
  count         = 3
  ami           = var.kiri_ami_id
  instance_type = "t4g.medium"
  subnet_id     = var.subnet_id
  user_data     = kiri_fleet_token.aws.user_data

  metadata_options {
    http_endpoint = "enabled"
    http_tokens   = "required" # Kiri Linux natively supports IMDSv2
  }

  tags = {
    Name = "kiri-aws-${count.index + 1}"
  }
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "prod", cloud = "aws" }
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [aws_instance.nodes]
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod-aws"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}

data "kiri_fleet_cluster_kubeconfig" "prod" {
  cluster = kiri_fleet_cluster.prod.name
}

output "k8s_api_host" {
  value = data.kiri_fleet_cluster_kubeconfig.prod.host
}
```

## Google Cloud (GCP)

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}

variable "gcp_project" {
  type = string
}

variable "kiri_gcp_image" {
  type        = string
  description = "Custom GCE image created from Kiri Linux cloud.raw."
}

provider "google" {
  project = var.gcp_project
  region  = "europe-west3"
  zone    = "europe-west3-a"
}

provider "kiri" {}

resource "kiri_fleet_token" "gcp" {
  label        = "gcp-prod"
  labels       = { env = "prod", cloud = "gcp" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "google_compute_instance" "nodes" {
  count        = 3
  name         = "kiri-gcp-${count.index + 1}"
  machine_type = "e2-standard-2"

  boot_disk {
    initialize_params {
      image = var.kiri_gcp_image
    }
  }

  network_interface {
    network = "default"
    access_config {}
  }

  metadata = {
    user-data = kiri_fleet_token.gcp.user_data
  }
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "prod", cloud = "gcp" }
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [google_compute_instance.nodes]
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod-gcp"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}
```

## DigitalOcean

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    digitalocean = {
      source  = "digitalocean/digitalocean"
      version = "~> 2.40"
    }
  }
}

variable "do_kiri_image_id" {
  type        = string
  description = "DigitalOcean custom image ID imported from Kiri Linux cloud.raw.gz."
}

provider "digitalocean" {}
provider "kiri" {}

resource "kiri_fleet_token" "do" {
  label        = "do-prod"
  labels       = { env = "prod", cloud = "digitalocean" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "digitalocean_droplet" "nodes" {
  count     = 3
  name      = "kiri-do-${count.index + 1}"
  image     = var.do_kiri_image_id
  region    = "fra1"
  size      = "s-2vcpu-4gb"
  user_data = kiri_fleet_token.do.user_data
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "prod", cloud = "digitalocean" }
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [digitalocean_droplet.nodes]
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod-do"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}
```

## Microsoft Azure

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 4.0"
    }
  }
}

variable "resource_group_name" {
  type = string
}

variable "kiri_image_id" {
  type        = string
  description = "Azure Managed Image ID built from Kiri Linux Gen2 VHD."
}

variable "network_interface_ids" {
  type = list(string)
}

provider "azurerm" {
  features {}
}

provider "kiri" {}

resource "kiri_fleet_token" "azure" {
  label        = "azure-prod"
  labels       = { env = "prod", cloud = "azure" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "azurerm_linux_virtual_machine" "nodes" {
  count                 = length(var.network_interface_ids)
  name                  = "kiri-az-${count.index + 1}"
  resource_group_name   = var.resource_group_name
  location              = "westeurope"
  size                  = "Standard_B2s"
  admin_username        = "kiri"
  source_image_id       = var.kiri_image_id
  network_interface_ids = [var.network_interface_ids[count.index]]
  custom_data           = kiri_fleet_token.azure.user_data_base64

  os_disk {
    caching              = "ReadWrite"
    storage_account_type = "Standard_LRS"
  }
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "prod", cloud = "azure" }
  wait_for     = length(var.network_interface_ids)
  wait_timeout = "5m"
  depends_on   = [azurerm_linux_virtual_machine.nodes]
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod-azure"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}
```

## Proxmox VE (NoCloud)

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
    proxmox = {
      source  = "bpg/proxmox"
      version = "~> 0.70"
    }
  }
}

variable "proxmox_node" {
  type    = string
  default = "pve"
}

variable "kiri_template_vm_id" {
  type        = number
  description = "Proxmox VM template ID imported from Kiri Linux cloud.raw."
}

provider "proxmox" {}
provider "kiri" {}

resource "kiri_fleet_token" "pve" {
  label        = "proxmox-homelab"
  labels       = { env = "lab", cloud = "proxmox" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "proxmox_virtual_environment_file" "userdata" {
  content_type = "snippets"
  datastore_id = "local"
  node_name    = var.proxmox_node

  source_raw {
    data      = kiri_fleet_token.pve.user_data
    file_name = "kiri-lab-userdata.yaml"
  }
}

resource "proxmox_virtual_environment_vm" "nodes" {
  count     = 3
  name      = "kiri-pve-${count.index + 1}"
  node_name = var.proxmox_node

  clone {
    vm_id = var.kiri_template_vm_id
  }

  cpu {
    cores = 4
  }

  memory {
    dedicated = 4096
  }

  initialization {
    user_data_file_id = proxmox_virtual_environment_file.userdata.id
  }
}

data "kiri_fleet_machines" "nodes" {
  labels       = { env = "lab", cloud = "proxmox" }
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [proxmox_virtual_environment_vm.nodes]
}

resource "kiri_fleet_cluster" "lab" {
  name           = "homelab"
  control_plane  = data.kiri_fleet_machines.nodes.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}
```
