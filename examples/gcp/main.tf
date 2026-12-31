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
