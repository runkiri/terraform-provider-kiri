data "kiri_hive_plan" "preflight" {
  name         = "demo"
  compose_yaml = file("${path.module}/compose.yml")
}

output "hive_plan" {
  value = {
    deployable    = data.kiri_hive_plan.preflight.deployable
    next_revision = data.kiri_hive_plan.preflight.next_revision
    services      = data.kiri_hive_plan.preflight.services
    diagnostics   = data.kiri_hive_plan.preflight.diagnostics
  }
}
