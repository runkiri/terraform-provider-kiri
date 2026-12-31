terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
  }
}

# For local clusters, standalone mTLS nodes, or data.kiri_node_userdata,
# all provider attributes are optional:
# provider "kiri" {}

# For Kiri Fleet (kiri-fleetd) multi-cloud clusters:
provider "kiri" {
  fleet_url            = "https://fleet.example.com:8443" # or KIRI_FLEET_URL
  fleet_token          = var.fleet_token                  # or KIRI_FLEET_TOKEN
  fleet_ca_fingerprint = var.fleet_ca_fingerprint         # or KIRI_FLEET_CA_FP
}
