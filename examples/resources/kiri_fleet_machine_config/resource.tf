resource "kiri_fleet_machine_config" "cp1" {
  machine_id = "km-0123456789abcdef"

  config_toml = <<-TOML
    schema = "kiri.node/v1"

    [node]
    hostname = "cp-1"
    image    = "ghcr.io/libracoder/kiri-linux:v0.3.0-alpha.2"

    [network.firewall]
    default_input = "drop"
    allow_ports   = ["6443/tcp", "7443/tcp", "51820/udp"]
  TOML
}
