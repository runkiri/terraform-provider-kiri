# Deployers may restart and scale workloads and read their logs, but not open a shell or change anything else.
resource "kiri_role" "deployer" {
  name   = "Deployer"
  about  = "Ships releases: restart, scale and read logs"
  allows = ["view", "logs", "restart", "scale"]
}
