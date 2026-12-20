resource "kiri_fleet_machine_approval" "node" {
  machine_id        = "km-0123456789abcdef"
  revoke_on_destroy = true
}
