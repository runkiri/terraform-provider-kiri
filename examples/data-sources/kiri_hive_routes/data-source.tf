data "kiri_hive_routes" "demo" {
  hive = "demo"
}

output "published_routes" {
  value = {
    generation       = data.kiri_hive_routes.demo.generation
    acked_generation = data.kiri_hive_routes.demo.acked_generation
    hosts            = [for r in data.kiri_hive_routes.demo.routes : r.host]
  }
}
