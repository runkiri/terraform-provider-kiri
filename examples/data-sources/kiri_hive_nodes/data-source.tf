data "kiri_hive_nodes" "workers" {
  labels           = { provider = "hetzner", region = "eu" }
  healthy_only     = true
  approved_only    = true
  exclude_cordoned = true
  wait_for         = 3
  wait_timeout     = "5m"
}

data "kiri_hive_nodes" "db" {
  labels       = { provider = "hetzner", role = "db" }
  healthy_only = true
  wait_for     = 1
  wait_timeout = "5m"
}

output "db_node_id" {
  value = data.kiri_hive_nodes.db.ids[0]
}
