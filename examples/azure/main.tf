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
