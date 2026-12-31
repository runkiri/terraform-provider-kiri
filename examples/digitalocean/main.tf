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
