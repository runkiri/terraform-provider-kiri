---
page_title: "Keep access in a file"
subcategory: ""
description: |-
  Roles, projects and bindings: who can open which clusters, kept in Terraform.
---

# Keep access in a file

Access in Kiri is a list of **bindings**. Each one gives a person or a group a **role** in a **scope**:

| Scope | What it covers |
| --- | --- |
| `team` | every cluster in the team |
| `cluster` | one cluster |
| `project` | a project's namespaces, on each cluster it has a share of |

The roles are Kiri's built-in `viewer`, `operator` and `admin`, and any the team makes with `kiri_role`. Kiri's
agent in each cluster writes the matching Kubernetes roles and bindings; Terraform never touches the clusters.

A binding can't be changed, only given and removed, so any change to one makes Terraform remove it and give it
again. With `expires_at` a binding ends by itself; Terraform then sees it gone and gives it again on the next apply,
unless you take it out of the file.

Kiri won't remove a role while a binding still gives it. Keep the bindings that use a role in the same
configuration as the role, and Terraform removes them first.

People are named by their Kiri login, and groups by their name in the team (groups come from the team's settings
or its identity provider).

```terraform
# Who can open which clusters, kept in a file. Kiri writes the matching Kubernetes RBAC through each cluster's
# agent; Terraform never touches the clusters.

terraform {
  required_providers {
    kiri = {
      source = "runkiri/kiri"
    }
  }
}

provider "kiri" {}

data "kiri_cluster" "prod_eu" {
  name = "prod-eu"
}

data "kiri_cluster" "staging" {
  name = "staging"
}

# A role of the team's own.
resource "kiri_role" "deployer" {
  name   = "Deployer"
  about  = "Ships releases: restart, scale and read logs"
  allows = ["view", "logs", "restart", "scale"]
}

# The payments project's namespaces on both clusters.
resource "kiri_project" "payments" {
  name      = "payments"
  isolation = true
  clusters = [
    { cluster_id = data.kiri_cluster.prod_eu.id, namespaces = ["payments"], cpu = 16, memory_gb = 64, pods = 200 },
    { cluster_id = data.kiri_cluster.staging.id, namespaces = ["payments"] },
  ]
}

# Everyone in the team may look; SRE may operate everything.
resource "kiri_access_binding" "everyone" {
  subject = { kind = "group", name = "engineering" }
  role    = "viewer"
  scope   = { kind = "team" }
}

resource "kiri_access_binding" "sre" {
  subject = { kind = "group", name = "sre" }
  role    = "operator"
  scope   = { kind = "team" }
}

# The payments team deploys its own project.
resource "kiri_access_binding" "payments" {
  subject = { kind = "group", name = "payments" }
  role    = kiri_role.deployer.id
  scope   = { kind = "project", id = kiri_project.payments.id }
}

# A contractor gets staging for a month.
resource "kiri_access_binding" "contractor" {
  subject    = { kind = "person", name = "sam-contractor" }
  role       = "operator"
  scope      = { kind = "cluster", id = data.kiri_cluster.staging.id }
  expires_at = "2027-01-31T18:00:00Z"
}
```
