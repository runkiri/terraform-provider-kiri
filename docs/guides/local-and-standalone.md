---
page_title: "Local Clusters and Standalone Nodes"
subcategory: "Guides"
description: |-
  Boot local Kiri Linux Kubernetes clusters on macOS/Linux and configure standalone Kiri Linux nodes directly over mTLS :7443 with no Fleet server required.
---

# Local Clusters and Standalone Nodes

You do not need a `kiri-fleetd` controller to use `canestack/kiri`. Leave the `provider "kiri" {}` block empty to run local clusters or talk directly to nodes over mTLS `:7443`.

## Local Cluster (`kiri_local_cluster`)

```terraform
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
```

## Standalone Node over Direct mTLS `:7443`

```terraform
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
  }
}

# No Fleet controller needed: talks directly to kiri-initd over mTLS :7443.
provider "kiri" {}

resource "kiri_node_config" "edge" {
  endpoint         = "192.168.10.20:7443"
  ca_file          = "${path.module}/pki/ca.crt"
  client_cert_file = "${path.module}/pki/client.crt"
  client_key_file  = "${path.module}/pki/client.key"

  config_json = jsonencode({
    schema = "kiri.node/v1"
    node = {
      hostname = "edge-node-01"
      image    = "ghcr.io/libracoder/kiri-linux:v0.4.0-alpha.3"
    }
  })

  confirm_transaction = true
}

data "kiri_node_status" "edge" {
  endpoint         = kiri_node_config.edge.endpoint
  ca_file          = kiri_node_config.edge.ca_file
  client_cert_file = kiri_node_config.edge.client_cert_file
  client_key_file  = kiri_node_config.edge.client_key_file
}

data "kiri_node_kubeconfig" "edge" {
  endpoint         = kiri_node_config.edge.endpoint
  ca_file          = kiri_node_config.edge.ca_file
  client_cert_file = kiri_node_config.edge.client_cert_file
  client_key_file  = kiri_node_config.edge.client_key_file
}

output "node_slot" {
  value = data.kiri_node_status.edge.active_slot
}

output "k8s_host" {
  value = data.kiri_node_kubeconfig.edge.host
}
```
