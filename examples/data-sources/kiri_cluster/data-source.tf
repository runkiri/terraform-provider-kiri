# A cluster added elsewhere, by name.
data "kiri_cluster" "shared" {
  name = "shared-tools"
}

# Wait for a new cluster's agent to join before going on.
data "kiri_cluster" "joined" {
  id                  = kiri_cluster.prod_eu.id
  wait_for_connection = "5m"
  depends_on          = [helm_release.kiri_agent]
}
