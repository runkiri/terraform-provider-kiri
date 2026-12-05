data "kiri_roles" "all" {}

# The ids of the team's own roles.
output "team_roles" {
  value = [for r in data.kiri_roles.all.roles : r.id if !r.builtin]
}
