data "kiri_fleet_machines" "cp" {
  labels       = { env = "prod", role = "cp" }
  wait_for     = 3
  wait_timeout = "5m"
}
