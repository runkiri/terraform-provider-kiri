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
