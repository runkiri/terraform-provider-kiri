resource "kiri_fleet_token" "hetzner" {
  label        = "hetzner-prod"
  labels       = { env = "prod", cloud = "hetzner" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}
