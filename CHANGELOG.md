# Changelog

## v0.3.2 (2027-01-02)

### Changed
- Bumped default Kiri Linux release version from `v0.4.0-alpha.3` to `v0.4.0-alpha.4` across `internal/userdata`, examples, and Registry docs (preserving existing `kiri_fleet_token` state with zero plan diff on upgrade).
- Clarified `kiri_fleet_user` documentation to reflect that Team RBAC (`/api/v1/users`) requires a Kiri Enterprise controller licensed with the `sso` module.

## v0.3.1 (2026-12-31)

### Changed
- Migrated provider repository, Go module path, and Terraform Registry namespace from `runkiri/kiri` to `canestack/kiri` (`github.com/canestack/terraform-provider-kiri`).

## v0.3.0 (2026-12-31)

Adds full **Kiri Hive** multi-node Docker Compose orchestration support and updates defaults and bootstrap helpers for **Kiri Linux `v0.4.0-alpha.3`** (hybrid Legacy BIOS + UEFI boot, in-place Linux host join, and A/B release bundles).

### Added
- **Kiri Hive resources**:
  - `kiri_hive`: deploy, update (with optimistic concurrency `expected_revision`), scale in place (`service_replicas` via `/api/v1/hives/{name}/scale`), trigger rollouts on secret rotation (`triggers`), wait for steady/scaled convergence (`wait_for_steady`), import, and remove Compose stacks.
  - `kiri_hive_secret`: create, rotate, drift-detect via sensitive SHA-256 digest, import, and delete AES-256-GCM encrypted external secrets (`value` or `value_base64`) with automatic `409 Conflict` retry while removed Hive tasks drain.
  - `kiri_hive_node_cordon`: declaratively cordon/uncordon Hive worker nodes with automatic uncordon on destroy.
- **Kiri Hive data sources**: `data.kiri_hive`, `data.kiri_hive_nodes` (with label/arch/health/cordon filters, GPU inventory, and `wait_for` polling), `data.kiri_hive_routes`, `data.kiri_hive_secrets`, and `data.kiri_hive_plan` (live Compose dry-run validation).
- **In-place Linux host join**: added `join_command`, `#cloud-config` `cloud_init_join`, and optional `install_version` to `kiri_fleet_token` and `data.kiri_node_userdata` so stock Ubuntu/Debian/Rocky cloud VMs can join Kiri Fleet and Kiri Hive with zero disk wipe or custom OS snapshot (preserving existing `v0.2.x` `kiri_fleet_token` state with zero plan diff on upgrade).
- **v0.4.0-alpha.3 release artifacts**: added `bundle_url`, `manifest_url`, and `install_script_url` outputs to `data.kiri_node_userdata`.
- End-to-end 3-node Hetzner Kiri Hive example ([examples/hive-hetzner](examples/hive-hetzner)) and Registry guide (`deploy-kiri-hive`).

### Changed
- Default Kiri Linux release version bumped from `v0.3.0-alpha.2` to `v0.4.0-alpha.3`.
- Updated `iso_url` and `cloud_raw_gz_url` docs to reflect hybrid Legacy BIOS (SeaBIOS) + UEFI support on `x86_64`.

## v0.2.1 (2026-12-20)

Validated live end-to-end on Hetzner Cloud (ARM64 UEFI `cax11`) with real `kiri-fleetd` and Kiri Linux `v0.3.0-alpha.2`.

### Changed
- Default Kiri Linux release version in `data.kiri_node_userdata` bumped to `v0.3.0-alpha.2` (first release bundling native Hetzner/AWS/GCP/DigitalOcean/Azure/Proxmox IMDS `user-data` bootstrap).
- Updated cloud deployment examples to use `runtime_engine = "containerd"` so stock Kiri Linux cloud images bootstrap k3s out of the box without requiring extra Kiri CRI binaries.

## v0.2.0 (2026-12-20)

Complete rewrite targeting real **Kiri Linux** and **Kiri Fleet (`kiri-fleetd`)** deployments across local machines, bare metal, and all major clouds (Hetzner, AWS, GCP, DigitalOcean, Azure, Proxmox).

### Added
- **Local clusters**: `kiri_local_cluster` resource (create, scale control planes & workers in-place, import, destroy via `kirictl`).
- **Cloud bootstrap & release artifacts**: `data.kiri_node_userdata` (pure local generator for `kv`, `toml`, and `base64` user-data plus official `cloud.raw.gz`, UEFI ISO, and Azure VHD URLs).
- **Direct mTLS `:7443` node control**: `kiri_node_config` resource, `data.kiri_node_status`, and `data.kiri_node_kubeconfig` speaking `kiri-node-proto` 4-byte framed JSON over mTLS with no Fleet server required.
- **Kiri Fleet (`kiri-fleetd`) management**: `kiri_fleet_token`, `kiri_fleet_machine_approval`, `kiri_fleet_machine_config`, `kiri_fleet_cluster` (in-place node scale up/down + canary A/B OS rollout upgrades), `kiri_fleet_user`, `data.kiri_fleet`, `data.kiri_fleet_machines` (with `wait_for` polling), `data.kiri_fleet_cluster_kubeconfig`, and `data.kiri_fleet_machine_kiri_config`.
- **SHA-256 CA fingerprint pinning** (`fleet_ca_fingerprint` / `KIRI_FLEET_CA_FP`) for self-signed `kiri-fleetd` CAs.
- End-to-end cloud examples and Registry guides for Local, Hetzner, AWS, GCP, DigitalOcean, Azure, Proxmox, and Standalone mTLS nodes.

### Removed
- Legacy unshipped Kiri Cloud prototype resources (`kiri_cluster`, `kiri_project`, `kiri_role`, `kiri_access_binding`, `data.kiri_team`, `data.kiri_roles`). Kiri Cloud and Kiri Enterprise resources will be added back to this unified provider once shipped.

## v0.1.0 (2026-12-20)

Initial Terraform Registry release.
