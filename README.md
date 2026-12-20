# Terraform provider for Kiri

Add Kubernetes clusters to [Kiri Cloud](https://runkiri.com) and set who can open them from a Terraform file
instead of the dashboard.

A cluster joins Kiri when its Kiri agent connects. `kiri_cluster` makes a waiting cluster and returns a one-time
join code, which HashiCorp's `helm_release` passes to the agent chart. Roles, projects and access bindings are
kept the same way, and Kiri's agent writes the matching Kubernetes RBAC in each cluster.

The provider doesn't build clusters, write Kubernetes RBAC itself, or touch access Kiri doesn't own.

```terraform
terraform {
  required_providers {
    kiri = { source = "runkiri/kiri" }
    helm = { source = "hashicorp/helm", version = "~> 3.0" }
  }
}

provider "kiri" {} # KIRI_TOKEN: a team API token

data "kiri_team" "this" {}

resource "kiri_cluster" "prod_eu" {
  name   = "prod-eu"
  labels = { env = "prod" }
}

resource "helm_release" "kiri_agent" {
  name             = "kiri-agent"
  namespace        = "kiri-system"
  create_namespace = true
  chart            = data.kiri_team.this.agent_chart
  values = [yamlencode({
    joinCode = kiri_cluster.prod_eu.join_code
    apiURL   = data.kiri_team.this.agent_url
  })]
}

resource "kiri_access_binding" "sre" {
  subject = { kind = "group", name = "sre" }
  role    = "operator"
  scope   = { kind = "cluster", id = kiri_cluster.prod_eu.id }
}
```

## What's in it

| | |
| --- | --- |
| `kiri_cluster` | A cluster in Kiri, waiting for its agent, with a join code (once, 24 hours). |
| `kiri_access_binding` | A person or group, a role, and a scope: the whole team, a cluster or a project. |
| `kiri_project` | Namespaces across clusters, with the quota they share and optional network isolation. |
| `kiri_role` | A role of the team's own, besides the built-in `viewer`, `operator` and `admin`. |
| `kiri_team` (data) | The token's team, and where the agent chart is published. |
| `kiri_cluster` (data) | A cluster by id or name; can wait for its agent to join. |
| `kiri_roles` (data) | Every role in the team. |

Everything the provider makes is marked as managed by Terraform, and the Kiri dashboard shows it read-only.

The documentation is in [docs/](docs/), with two guides: [Connect a cluster](docs/guides/connect-a-cluster.md)
and [Keep access in a file](docs/guides/access.md). Full examples are in [examples/](examples/).

## Authentication

Make a **team API token** on the Kiri dashboard (a team admin or owner can) and set it as `KIRI_TOKEN`. The
provider acts in the token's team; set `team` (or `KIRI_TEAM`) to have it check that. `endpoint` (`KIRI_ENDPOINT`)
and `ca_file` (`KIRI_CA_FILE`) are for a private copy of Kiri Cloud.

## Building

Go 1.25 or newer:

```sh
go build ./...
make install     # into $GOPATH/bin
make generate    # docs/ from the schema, templates/ and examples/
```

To try a local build, point Terraform at it with a `dev_overrides` block in `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "runkiri/kiri" = "/path/to/go/bin"
  }
  direct {}
}
```

## Tests

`make test` runs the unit tests. The resource tests run the real `terraform` binary (or `tofu`, given as
`TF_ACC_TERRAFORM_PATH`) against an in-memory Kiri Cloud, so they need no account.

`make testacc` runs the acceptance tests against a real Kiri Cloud. They make and remove clusters, roles, projects
and bindings, so give them a team made for testing:

```sh
export KIRI_TOKEN=ks_...              # a token for the test team, made by an admin or owner
export KIRI_TEAM=my-test-team         # optional
make testacc
```

With OpenTofu, also set `TF_ACC_PROVIDER_HOST=registry.opentofu.org` and `TF_ACC_PROVIDER_NAMESPACE=runkiri`.

## Releasing

Push a `v*` tag. The release workflow builds the zips with GoReleaser, signs the `SHA256SUMS` file with the
release GPG key (repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`) and publishes a GitHub release, which the
Terraform Registry picks up automatically. See [RELEASING.md](RELEASING.md) for the full release runbook, GPG
key details, and one-time Registry setup guide.

## Licence

Apache License 2.0. See [LICENSE](LICENSE).
