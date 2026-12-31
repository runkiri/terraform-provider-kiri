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
