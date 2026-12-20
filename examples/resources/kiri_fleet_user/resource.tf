resource "kiri_fleet_user" "ci" {
  name  = "github-actions"
  email = "ci@example.com"
  role  = "operator"
}
