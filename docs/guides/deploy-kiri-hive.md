---
page_title: "Deploy Multi-Node Docker Compose Stacks with Kiri Hive"
subcategory: "Guides"
description: |-
  Provision a 3-node Kiri Hive cluster on Hetzner Cloud (or AWS, GCP, DigitalOcean, Azure, Proxmox) and deploy Compose stacks, encrypted secrets, and kiri-edge routes with Terraform.
---

# Deploy Multi-Node Docker Compose Stacks with Kiri Hive

**Kiri Hive** (shipped in Kiri Linux `v0.4.0-alpha.3`) turns any set of Kiri Fleet machines into a multi-node Docker Compose orchestrator with:

- Zero Kubernetes required (or run alongside Kubernetes on the same Fleet)
- Automatic WireGuard mesh networking (`kiri-wg0` UDP `51821` on in-place Ubuntu/Debian joins, `wg0` UDP `51820` on immutable Kiri Linux OS)
- Zero-downtime `start-first` rolling updates with automatic rollback
- AES-256-GCM encrypted external secrets mounted strictly into container tmpfs (`/run/secrets/<name>`, mode `0400`)
- Deterministic node pinning (`x-kiri.node`) for single-writer stateful volumes
- Built-in `kiri-edge` L7 HTTP routing (`data.kiri_hive_routes`)

## Two Ways to Provision Worker Nodes

1. **Path A (Fastest, zero custom OS image):** Provision stock `ubuntu-24.04` (or Debian/Rocky) VMs and pass `user_data = kiri_fleet_token.<name>.cloud_init_join`. Cloud-init runs `install.sh join` and enrolls each server into `kiri-fleetd` in place without wiping the disk.
2. **Path B (Full immutable Kiri Linux OS):** Boot the hybrid Legacy BIOS + UEFI `kiri-linux-v0.4.0-alpha.3-<arch>-cloud.raw.gz` image and pass `user_data = kiri_fleet_token.<name>.user_data` (or `user_data_base64` on Azure).

## End-to-End 3-Node Hetzner Example

The example below provisions a Hetzner Cloud firewall, three `cx23` workers (`role=db` + two `role=app`), waits for healthy Hive heartbeats via `data.kiri_hive_nodes`, creates an encrypted `kiri_hive_secret`, deploys a 3-service Compose stack (`api`, `worker`, and node-pinned `pg`), and exports the live `kiri-edge` route table.

```terraform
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

variable "db_password" {
  type      = string
  sensitive = true
}

variable "ssh_key_name" {
  type        = string
  description = "Existing Hetzner Cloud SSH key name."
  default     = "kiri-ops"
}

variable "location" {
  type    = string
  default = "fsn1"
}

variable "server_type" {
  type    = string
  default = "cx23"
}

provider "hcloud" {
  token = var.hcloud_token
}

# Uses KIRI_FLEET_URL, KIRI_FLEET_TOKEN, and KIRI_FLEET_CA_FP from environment.
provider "kiri" {}

# Opens Fleet HTTPS (8443), node mTLS (7443), WireGuard (51820 immutable / 51821 in-place join),
# kiri-edge ingress (80, 443), and SSH (22).
resource "hcloud_firewall" "hive" {
  name = "prod-hive-fw"

  dynamic "rule" {
    for_each = [
      { protocol = "tcp", port = "22" },
      { protocol = "tcp", port = "80" },
      { protocol = "tcp", port = "443" },
      { protocol = "tcp", port = "7443" },
      { protocol = "tcp", port = "8443" },
      { protocol = "udp", port = "51820" },
      { protocol = "udp", port = "51821" },
    ]
    content {
      direction  = "in"
      protocol   = rule.value.protocol
      port       = rule.value.port
      source_ips = ["0.0.0.0/0", "::/0"]
    }
  }
}

# Path A (zero disk wipe): join stock Ubuntu 24.04 nodes in place via cloud_init_join.
# For Path B (immutable Kiri OS), pass `image = var.kiri_snapshot_id` and `user_data = kiri_fleet_token.*.user_data`.
resource "kiri_fleet_token" "db" {
  label           = "hetzner-hive-db"
  labels          = { provider = "hetzner", region = "eu", role = "db" }
  install_version = "v0.4.0-alpha.3"
  auto_approve    = true
  max_uses        = 1
  ttl_secs        = 3600
}

resource "kiri_fleet_token" "app" {
  label           = "hetzner-hive-app"
  labels          = { provider = "hetzner", region = "eu", role = "app" }
  install_version = "v0.4.0-alpha.3"
  auto_approve    = true
  max_uses        = 2
  ttl_secs        = 3600
}

resource "hcloud_server" "db" {
  name         = "hive-node-1"
  image        = "ubuntu-24.04"
  server_type  = var.server_type
  location     = var.location
  ssh_keys     = [var.ssh_key_name]
  firewall_ids = [hcloud_firewall.hive.id]
  user_data    = kiri_fleet_token.db.cloud_init_join
}

resource "hcloud_server" "app" {
  count        = 2
  name         = "hive-node-${count.index + 2}"
  image        = "ubuntu-24.04"
  server_type  = var.server_type
  location     = var.location
  ssh_keys     = [var.ssh_key_name]
  firewall_ids = [hcloud_firewall.hive.id]
  user_data    = kiri_fleet_token.app.cloud_init_join
}

# Wait until all 3 Hive workers have enrolled and sent healthy worker heartbeats.
data "kiri_hive_nodes" "all" {
  labels       = { provider = "hetzner", region = "eu" }
  healthy_only = true
  wait_for     = 3
  wait_timeout = "5m"
  depends_on   = [hcloud_server.db, hcloud_server.app]
}

data "kiri_hive_nodes" "db" {
  labels       = { provider = "hetzner", region = "eu", role = "db" }
  healthy_only = true
  wait_for     = 1
  wait_timeout = "5m"
  depends_on   = [hcloud_server.db]
}

resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = var.db_password
}

resource "kiri_hive" "demo" {
  name = "demo"

  compose_yaml = <<-YAML
    services:
      api:
        image: nginx:1.27-alpine
        deploy:
          replicas: 3
        x-kiri:
          spread: node
          domains:
            - "app.example.com:80"
          update:
            order: start-first
            parallelism: 1
            failure_action: rollback
          healthcheck:
            http: { path: /, port: 80 }
            interval: 10s
            timeout: 3s
      worker:
        image: busybox:1.36
        command: ["sh", "-c", "while true; do sleep 30; done"]
        deploy:
          replicas: 2
        x-kiri:
          spread: node
      pg:
        image: postgres:16-alpine
        environment:
          POSTGRES_PASSWORD_FILE: /run/secrets/db_pass
        secrets:
          - db_pass
        volumes:
          - pgdata:/var/lib/postgresql/data
        deploy:
          replicas: 1
        x-kiri:
          node: "${data.kiri_hive_nodes.db.ids[0]}"
          update:
            order: stop-first

    secrets:
      db_pass:
        external: true

    volumes:
      pgdata:
  YAML

  triggers = {
    db_pass = tostring(kiri_hive_secret.db_pass.version)
  }

  wait_for_steady = true
  wait_timeout    = "5m"

  depends_on = [data.kiri_hive_nodes.all, kiri_hive_secret.db_pass]
}

data "kiri_hive_routes" "demo" {
  hive       = kiri_hive.demo.name
  depends_on = [kiri_hive.demo]
}

output "hive_status" {
  value = {
    status          = kiri_hive.demo.status
    active_revision = kiri_hive.demo.active_revision
    running_tasks   = kiri_hive.demo.running_tasks
    domains         = kiri_hive.demo.domains
    routes          = data.kiri_hive_routes.demo.routes
  }
}
```

## Day-2 Operations in Terraform

- **Scale a service in place** without editing `compose_yaml`: update `service_replicas = { api = 6 }` on `kiri_hive`. Terraform calls `POST /api/v1/hives/{name}/scale` directly.
- **Rotate an encrypted secret**: change `kiri_hive_secret.db_pass.value` and reference `tostring(kiri_hive_secret.db_pass.version)` inside `kiri_hive.triggers` so Terraform automatically triggers a rolling deploy with the newly pinned secret version.
- **Maintenance windows**: add a `kiri_hive_node_cordon` resource for the target `machine_id` to pause new scheduling, and remove it (or set `cordoned = false`) when maintenance completes.
- **Preflight CI validation**: use `data.kiri_hive_plan` to validate Compose syntax, secrets, domain conflicts, and cluster capacity before running `terraform apply`.
