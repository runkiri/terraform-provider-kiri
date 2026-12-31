data "kiri_hive_secrets" "all" {}

output "secret_names" {
  value = data.kiri_hive_secrets.all.names
}
