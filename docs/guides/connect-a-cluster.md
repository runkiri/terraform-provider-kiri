---
page_title: "Connect a cluster"
subcategory: ""
description: |-
  Add a Kubernetes cluster to Kiri and install its agent in one apply.
---

# Connect a cluster

This configuration adds an existing Kubernetes cluster to Kiri in one `terraform apply`:

1. `kiri_cluster` makes a waiting cluster and returns its join code.
2. `helm_release` installs the Kiri agent with that code, from the chart address `kiri_team` gives.
3. The `kiri_cluster` data source with `wait_for_connection` waits until the agent has joined, so anything after
   it in the configuration runs on a connected cluster.

The agent needs to reach Kiri Cloud over HTTPS (port 443) from inside the cluster. Nothing has to reach the
cluster from outside.

```terraform
# Add an existing Kubernetes cluster to Kiri: make a waiting cluster, install the Kiri agent into the cluster with
# its join code, and wait until the agent has joined.
#
#   export KIRI_TOKEN=ks_...          # a team API token, made by a team admin or owner
#   terraform init && terraform apply
#
# The kubernetes block below reads a kubeconfig; point it at your cluster however you usually do (an EKS, GKE or
# AKS data source works the same way).

terraform {
  required_providers {
    kiri = {
      source = "runkiri/kiri"
    }
    helm = {
      source  = "hashicorp/helm"
      version = "~> 3.0"
    }
  }
}

variable "kubeconfig" {
  description = "Path to the cluster's kubeconfig."
  type        = string
  default     = "~/.kube/prod-eu.yaml"
}

provider "kiri" {}

provider "helm" {
  kubernetes = {
    config_path = pathexpand(var.kubeconfig)
  }
}

# Where the agent chart is published and the address the agent calls.
data "kiri_team" "this" {}

# The cluster in Kiri, waiting for its agent.
resource "kiri_cluster" "prod_eu" {
  name   = "prod-eu"
  labels = { env = "prod", region = "eu-west-1" }
  note   = "Added with Terraform"
}

# The agent, joining with the cluster's one-time code. Once it has joined, the agent keeps its own token in the
# cluster and the code stays as it is. If the code runs out before the agent joins, the next apply makes a new one
# and this release passes it on.
resource "helm_release" "kiri_agent" {
  name             = "kiri-agent"
  namespace        = "kiri-system"
  create_namespace = true
  chart            = data.kiri_team.this.agent_chart
  wait             = true

  values = [yamlencode({
    joinCode = kiri_cluster.prod_eu.join_code
    apiURL   = data.kiri_team.this.agent_url
  })]
}

# Waits up to five minutes for the agent to join, and fails with a plain reason if it doesn't.
data "kiri_cluster" "prod_eu" {
  id                  = kiri_cluster.prod_eu.id
  wait_for_connection = "5m"
  depends_on          = [helm_release.kiri_agent]
}

output "cluster" {
  value = {
    id                 = data.kiri_cluster.prod_eu.id
    status             = data.kiri_cluster.prod_eu.status
    distribution       = data.kiri_cluster.prod_eu.distribution
    kubernetes_version = data.kiri_cluster.prod_eu.kubernetes_version
  }
}
```

## The join code

- It works **once** and for **24 hours**. `terraform apply` shows it as sensitive and keeps it in the state, so
  treat the state as a secret, as you would for any provider that returns credentials.
- If the code runs out before the agent joins, the cluster shows as `expired` and the next `terraform apply` makes
  a new code; `helm_release` passes it to the agent.
- Once the agent has joined it keeps its own token in the cluster. The code is then spent, and changing it does
  nothing.
- An imported cluster has no code in the state.

## Removing a cluster

`terraform destroy` uninstalls the agent (the `helm_release`) and then removes the cluster from Kiri, together
with the bindings and project shares on it. The Kubernetes cluster itself, and its workloads, are left alone.
