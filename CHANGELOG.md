# Changelog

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
