resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = var.db_password
}

resource "kiri_hive_secret" "tls_key" {
  name         = "tls_key"
  value_base64 = filebase64("${path.module}/certs/service.key")
}
