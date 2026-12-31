resource "kiri_hive_node_cordon" "maintenance" {
  machine_id          = "km-worker-03"
  cordoned            = true
  uncordon_on_destroy = true
}
