## 0.1.0 (Unreleased)

FEATURES:

* **New resource:** `kiri_cluster`, a cluster in Kiri waiting for its agent, with a one-time join code that a
  new apply renews when it runs out unused.
* **New resource:** `kiri_access_binding`, a person or group given a role on the whole team, a cluster or a
  project, with an optional end time.
* **New resource:** `kiri_project`, namespaces across clusters with their shared quota and network isolation.
* **New resource:** `kiri_role`, a role of the team's own.
* **New data source:** `kiri_team`, the token's team and where the agent chart is published.
* **New data source:** `kiri_cluster`, a cluster by id or name, optionally waiting for its agent to join.
* **New data source:** `kiri_roles`, every role in the team.
* Everything the provider makes is marked as managed by Terraform; the Kiri dashboard shows it read-only.
