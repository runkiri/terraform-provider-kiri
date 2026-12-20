resource "kiri_local_cluster" "dev" {
  name           = "dev"
  control_planes = 1
  workers        = 2
  runtime        = "kiri"
}
