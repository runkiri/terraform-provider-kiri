data "kiri_hive" "demo" {
  name = "demo"
}

output "demo_status" {
  value = {
    status          = data.kiri_hive.demo.status
    active_revision = data.kiri_hive.demo.active_revision
    running_tasks   = data.kiri_hive.demo.running_tasks
    domains         = data.kiri_hive.demo.domains
  }
}
