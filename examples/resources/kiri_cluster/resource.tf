# A waiting cluster in Kiri. Its agent joins with join_code (works once, for 24 hours); see the
# "Connect a cluster" guide for the agent install with helm_release.
resource "kiri_cluster" "prod_eu" {
  name = "prod-eu"
  labels = {
    env    = "prod"
    region = "eu-west-1"
  }
  note = "Payments, EU. Owned by the platform team."
}

# Leave name out for a placeholder name (such as cluster-3fa9c1); set it any time later to rename the cluster.
resource "kiri_cluster" "edge" {
  labels = { site = "dc1" }
}
