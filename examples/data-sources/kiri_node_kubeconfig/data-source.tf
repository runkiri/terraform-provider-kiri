data "kiri_node_kubeconfig" "edge" {
  endpoint         = "10.100.0.10:7443"
  ca_file          = "${path.module}/pki/ca.crt"
  client_cert_file = "${path.module}/pki/client.crt"
  client_key_file  = "${path.module}/pki/client.key"
}
