# The payments project: its namespaces on two clusters, with the quota they share on each.
resource "kiri_project" "payments" {
  name        = "payments"
  description = "Card payments and refunds"
  isolation   = true

  clusters = [
    {
      cluster_id = kiri_cluster.prod_eu.id
      namespaces = ["payments", "payments-jobs"]
      cpu        = 16
      memory_gb  = 64
      pods       = 200
    },
    {
      # Quota left out: 8 CPU, 16 GB and 100 pods.
      cluster_id = kiri_cluster.staging.id
      namespaces = ["payments"]
    },
  ]
}
