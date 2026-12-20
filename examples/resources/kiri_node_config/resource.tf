resource "kiri_node_config" "edge" {
  endpoint         = "10.100.0.10:7443"
  ca_file          = "${path.module}/pki/ca.crt"
  client_cert_file = "${path.module}/pki/client.crt"
  client_key_file  = "${path.module}/pki/client.key"

  config_json = jsonencode({
    schema = "kiri.node/v1"
    node = {
      hostname = "edge-01"
      image    = "ghcr.io/libracoder/kiri-linux:v0.3.0-alpha.2"
    }
  })
}
