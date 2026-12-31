terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
  }
}

# No Fleet controller or cloud credentials needed for local clusters.
provider "kiri" {}

resource "kiri_local_cluster" "dev" {
  name           = "dev"
  control_planes = 1
  workers        = 2
  runtime        = "kiri"
}

output "kubeconfig_path" {
  value = kiri_local_cluster.dev.kubeconfig_path
}

output "k8s_api_host" {
  value = kiri_local_cluster.dev.host
}

output "mtls_endpoint" {
  value = kiri_local_cluster.dev.mtls_endpoint
}
