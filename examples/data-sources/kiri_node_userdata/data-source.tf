data "kiri_node_userdata" "hetzner" {
  version        = "v0.4.0-alpha.3"
  arch           = "arm64"
  fleet_url      = "https://fleet.example.com:8443"
  ca_fingerprint = var.fleet_ca_fingerprint
  join_token     = var.join_token
  labels         = { env = "prod", cloud = "hetzner" }
}
