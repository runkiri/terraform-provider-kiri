resource "kiri_fleet_cluster" "prod" {
  name           = "prod"
  control_plane  = data.kiri_fleet_machines.cp.ids
  workers        = data.kiri_fleet_machines.workers.ids
  runtime_engine = "containerd"
  ha_enabled     = true
  desired_image  = "v0.3.0-alpha.2"
}
