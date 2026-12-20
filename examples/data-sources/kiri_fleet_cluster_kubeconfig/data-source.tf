data "kiri_fleet_cluster_kubeconfig" "prod" {
  cluster      = kiri_fleet_cluster.prod.name
  wait         = true
  wait_timeout = "5m"
}
