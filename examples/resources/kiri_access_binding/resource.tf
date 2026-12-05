# The SRE group may operate every cluster in the team.
resource "kiri_access_binding" "sre" {
  subject = { kind = "group", name = "sre" }
  role    = "operator"
  scope   = { kind = "team" }
}

# One person may administer one cluster, until the end of the year.
resource "kiri_access_binding" "ada_prod" {
  subject    = { kind = "person", name = "ada" }
  role       = "admin"
  scope      = { kind = "cluster", id = kiri_cluster.prod_eu.id }
  expires_at = "2026-12-31T18:00:00Z"
}

# A team role, on a project.
resource "kiri_access_binding" "payments_deployers" {
  subject = { kind = "group", name = "payments" }
  role    = kiri_role.deployer.id
  scope   = { kind = "project", id = kiri_project.payments.id }
}
