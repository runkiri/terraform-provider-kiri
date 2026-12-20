# Terraform Provider for Kiri (`runkiri/kiri`)

Official unified Terraform provider for **Kiri Linux** and **Kiri Fleet** (`kiri-fleetd`): deploy local clusters, configure standalone nodes over mTLS `:7443`, generate cloud bootstrap user-data, and create, scale, upgrade, and destroy multi-cloud HA Kubernetes clusters across **Hetzner Cloud, AWS EC2, Google Cloud (GCP), DigitalOcean, Microsoft Azure, Proxmox VE, and bare metal**.

- **Terraform Registry**: https://registry.terraform.io/providers/runkiri/kiri/latest
- **Kiri Linux**: https://os.runkiri.com
- **Deploy Docs**: https://docs.runkiri.com/kiri-linux/deploy/

## Quick Start

```hcl
terraform {
  required_providers {
    kiri = {
      source  = "runkiri/kiri"
      version = "~> 0.2.0"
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

### Multi-Cloud Fleet & HA Cluster (Hetzner, AWS, GCP, DigitalOcean, Azure, Proxmox)

```hcl
provider "kiri" {
  fleet_url            = "https://fleet.example.com:8443" # or KIRI_FLEET_URL
  fleet_token          = var.fleet_token                  # or KIRI_FLEET_TOKEN
  fleet_ca_fingerprint = var.fleet_ca_fp                  # or KIRI_FLEET_CA_FP
}

resource "kiri_fleet_token" "prod" {
  label        = "hetzner-prod"
  labels       = { env = "prod", cloud = "hetzner" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

# Boot cloud VMs passing kiri_fleet_token.prod.user_data (or user_data_base64 on Azure),
# then wait for enrollment and form a WireGuard-meshed HA cluster:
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

### Local & Standalone Kiri Linux (no Fleet required)
| Name | Kind | Purpose |
| --- | --- | --- |
| `kiri_local_cluster` | Resource | Create, scale (`join`/`leave`), and destroy local Kiri Linux + Kubernetes clusters via `kirictl`. |
| `kiri_node_config` | Resource | Push `kiri.node/v1` config and stage A/B OS upgrades directly over mTLS `:7443`. |
| `kiri_node_userdata` | Data source | Pure local generator for Kiri Linux cloud `user_data` (`kv`, `toml`, `base64`) and official release image URLs (`cloud.raw.gz`, UEFI ISO, Azure VHD). |
| `kiri_node_status` | Data source | Query live `NodeStatus` directly over mTLS `:7443`. |
| `kiri_node_kubeconfig` | Data source | Fetch and parse k3s kubeconfig directly over mTLS `:7443`. |

### Kiri Fleet (`kiri-fleetd`) & Multi-Cloud HA Clusters
| Name | Kind | Purpose |
| --- | --- | --- |
| `kiri_fleet_token` | Resource | Mint and revoke CA-pinned join tokens; renders `user_data`, `user_data_toml`, `user_data_base64`, and `kernel_cmdline`. |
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
