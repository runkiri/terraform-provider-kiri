# Terraform Provider for Kiri (`canestack/kiri`)

Official unified Terraform provider for **Kiri Linux**, **Kiri Fleet** (`kiri-fleetd`), and **Kiri Hive**: deploy local clusters, configure standalone nodes over mTLS `:7443`, generate cloud bootstrap user-data and in-place Linux host join cloud-init configs, manage multi-cloud HA Kubernetes clusters, and deploy multi-node Docker Compose stacks (**Kiri Hive**) with encrypted secrets and `kiri-edge` ingress across **Hetzner Cloud, AWS EC2, Google Cloud (GCP), DigitalOcean, Microsoft Azure, Proxmox VE, and bare metal**.

- **Terraform Registry**: https://registry.terraform.io/providers/canestack/kiri/latest
- **Kiri Linux**: https://os.runkiri.com
- **Deploy Docs**: https://docs.runkiri.com/kiri-linux/deploy/

## Quick Start

```hcl
terraform {
  required_providers {
    kiri = {
      source  = "canestack/kiri"
      version = "~> 0.3.0"
    }
  }
}

# Local cluster (no cloud account or Fleet controller needed)
provider "kiri" {}

resource "kiri_local_cluster" "dev" {
  name           = "dev"
  control_planes = 1
  workers        = 2
  runtime        = "kiri"
}
```

### Multi-Node Kiri Hive (Compose Orchestration on Hetzner / Cloud VMs)

```hcl
provider "kiri" {
  fleet_url            = "https://fleet.example.com:8443" # or KIRI_FLEET_URL
  fleet_token          = var.fleet_token                  # or KIRI_FLEET_TOKEN
  fleet_ca_fingerprint = var.fleet_ca_fp                  # or KIRI_FLEET_CA_FP
}

resource "kiri_fleet_token" "hive" {
  label        = "hetzner-hive"
  labels       = { provider = "hetzner", region = "eu" }
  auto_approve = true
  max_uses     = 3
  ttl_secs     = 3600
}

# Pass kiri_fleet_token.hive.cloud_init_join to stock Ubuntu 24.04 VMs
# (or kiri_fleet_token.hive.user_data to immutable Kiri Linux OS VMs),
# then wait for healthy Hive worker heartbeats:
data "kiri_hive_nodes" "workers" {
  labels       = { provider = "hetzner", region = "eu" }
  healthy_only = true
  wait_for     = 3
}

resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = var.db_password
}

resource "kiri_hive" "demo" {
  name            = "demo"
  compose_yaml    = file("${path.module}/compose.yml")
  triggers        = { db_pass = tostring(kiri_hive_secret.db_pass.version) }
  wait_for_steady = true
  depends_on      = [data.kiri_hive_nodes.workers, kiri_hive_secret.db_pass]
}

data "kiri_hive_routes" "demo" {
  hive = kiri_hive.demo.name
}
```

### Multi-Cloud Fleet & HA Kubernetes Cluster (Hetzner, AWS, GCP, DigitalOcean, Azure, Proxmox)

```hcl
resource "kiri_fleet_token" "prod" {
  label        = "hetzner-prod"
  labels       = { env = "prod", cloud = "hetzner" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

data "kiri_fleet_machines" "cp" {
  labels   = { env = "prod", cloud = "hetzner" }
  wait_for = 3
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod"
  control_plane  = data.kiri_fleet_machines.cp.ids
  runtime_engine = "containerd"
  ha_enabled     = true
}

data "kiri_fleet_cluster_kubeconfig" "prod" {
  cluster = kiri_fleet_cluster.prod.name
}
```

## Resources & Data Sources

### Kiri Hive (Multi-Node Docker Compose Orchestration)
| Name | Kind | Purpose |
| --- | --- | --- |
| `kiri_hive` | Resource | Deploy, update, scale in place (`/scale`), and remove multi-node Compose stacks with optional `wait_for_steady` convergence and secret-rotation `triggers`. |
| `kiri_hive_secret` | Resource | Create, rotate, and delete AES-256-GCM encrypted external secrets (`/api/v1/secrets/{name}`) mounted into worker container tmpfs. |
| `kiri_hive_node_cordon` | Resource | Declaratively cordon and uncordon Hive worker nodes for maintenance windows. |
| `kiri_hive` | Data source | Inspect live Hive status, revisions, tasks, and published `kiri-edge` routes. |
| `kiri_hive_nodes` | Data source | List/filter Hive worker nodes (labels, arch, health, GPU inventory) with `wait_for` polling for cloud bootstrap and stateful `x-kiri.node` pinning. |
| `kiri_hive_routes` | Data source | Read the authoritative `kiri-edge` published route table and backend endpoints. |
| `kiri_hive_secrets` | Data source | List encrypted secret metadata (name, version, SHA-256 digest, byte length; never plaintext). |
| `kiri_hive_plan` | Data source | Dry-run validate a Compose YAML file against live cluster state (translation, secrets, domains, capacity). |

### Local & Standalone Kiri Linux (no Fleet required)
| Name | Kind | Purpose |
| --- | --- | --- |
| `kiri_local_cluster` | Resource | Create, scale (`join`/`leave`), and destroy local Kiri Linux + Kubernetes clusters via `kirictl`. |
| `kiri_node_config` | Resource | Push `kiri.node/v1` config and stage A/B OS upgrades directly over mTLS `:7443`. |
| `kiri_node_userdata` | Data source | Pure local generator for Kiri Linux cloud `user_data` (`kv`, `toml`, `base64`), in-place Linux host `join_command` / `cloud_init_join`, and official release artifact URLs (`cloud.raw.gz`, hybrid BIOS/UEFI ISO, A/B bundle, manifest). |
| `kiri_node_status` | Data source | Query live `NodeStatus` directly over mTLS `:7443`. |
| `kiri_node_kubeconfig` | Data source | Fetch and parse k3s kubeconfig directly over mTLS `:7443`. |

### Kiri Fleet (`kiri-fleetd`) & Multi-Cloud HA Clusters
| Name | Kind | Purpose |
| --- | --- | --- |
| `kiri_fleet_token` | Resource | Mint and revoke CA-pinned join tokens; renders `user_data`, `user_data_toml`, `user_data_base64`, `kernel_cmdline`, `join_command`, and `cloud_init_join`. |
| `kiri_fleet_machine_approval` | Resource | Declaratively approve pending machines into Fleet and revoke on destroy. |
| `kiri_fleet_machine_config` | Resource | Push declarative `kiri.node/v1` TOML (firewall, extra disks, security, registries) via Fleet. |
| `kiri_fleet_cluster` | Resource | Create, scale in-place (`/join`, `DELETE /machines/:id`), canary A/B upgrade (`/upgrade`), and delete WireGuard-meshed HA k3s clusters. |
| `kiri_fleet_user` | Resource | Manage Fleet Team RBAC user API tokens (`viewer`, `operator`, `admin`). |
| `kiri_fleet` | Data source | Read Fleet overview (`ca_fingerprint`, `controller_url`, `mesh_cidr`, `latest_image`, counts). |
| `kiri_fleet_machines` | Data source | List/filter machines by labels, state, cluster, or hostnames with `wait_for` polling. |
| `kiri_fleet_cluster_kubeconfig` | Data source | Wait for cluster bootstrap and export raw + parsed kubeconfig (`host`, CA, client cert/key). |
| `kiri_fleet_machine_kiri_config` | Data source | Export mTLS `:7443` client credentials and `kirictl` config for a Fleet machine. |

## Examples

Complete Terraform configurations live under [examples/](examples/):

- [examples/hive-hetzner](examples/hive-hetzner) - 3-node Hetzner Cloud Kiri Hive (in-place Ubuntu join + Compose stack + encrypted secret + routes)
- [examples/local](examples/local) - Local Kiri Linux cluster via `terraform apply`
- [examples/hetzner](examples/hetzner) - Hetzner Cloud VMs + Kiri Fleet + HA cluster + kubeconfig
- [examples/aws](examples/aws) - AWS EC2 (IMDSv2) + Kiri Fleet + HA cluster + kubeconfig
- [examples/gcp](examples/gcp) - Google Cloud Compute Engine + Kiri Fleet + HA cluster
- [examples/digitalocean](examples/digitalocean) - DigitalOcean Droplets + Kiri Fleet + HA cluster
- [examples/azure](examples/azure) - Microsoft Azure VMs (base64 `custom_data`) + Kiri Fleet + HA cluster
- [examples/proxmox](examples/proxmox) - Proxmox VE (NoCloud) + Kiri Fleet + HA cluster
- [examples/standalone-node](examples/standalone-node) - Direct mTLS `:7443` node config & A/B upgrade without Fleet

## Building & Testing

Requires Go 1.25+:

```sh
make build     # compile provider binary
make test      # Go unit tests + real terraform CLI tests
make generate  # format examples/ and regenerate docs/
```

## Releasing

Push a `v*` tag to trigger GoReleaser + GPG signing + automatic Terraform Registry publishing. See [RELEASING.md](RELEASING.md) for the full release runbook and one-time Registry setup notes.

## License

Apache License 2.0. See [LICENSE](LICENSE).
