data "kiri_team" "this" {}

output "agent_chart" {
  value = data.kiri_team.this.agent_chart
}
