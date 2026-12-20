data "kiri_fleet_machine_kiri_config" "cp1" {
  machine_id = data.kiri_fleet_machines.cp.ids[0]
}
