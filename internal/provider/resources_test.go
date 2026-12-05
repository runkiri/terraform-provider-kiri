package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

var testFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"kiri": providerserver.NewProtocol6WithError(New("test")()),
}

// These tests run the real terraform binary against the fake Kiri Cloud in fake_api_test.go: no network and no
// TF_ACC needed. The acceptance tests in acceptance_test.go run the same lifecycles against a real Kiri Cloud.

func TestClusterLifecycle(t *testing.T) {
	f := newFakeKiri(t)
	var firstCode string
	config := func(labels, note string) string {
		return f.providerBlock() + fmt.Sprintf(`
resource "kiri_cluster" "prod" {
  name   = "prod-eu"
  labels = %s
  note   = %q
}
`, labels, note)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy: func(*terraform.State) error {
			if f.clusterByName("prod-eu") != nil {
				return fmt.Errorf("the cluster is still in Kiri")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// A trailing newline is tidied by Kiri; the template adds tier=gold, which stays out of labels.
				Config: config(`{ env = "prod" }`, "Made by Terraform\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.prod", "status", "waiting"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "name_pending", "false"),
					resource.TestMatchResourceAttr("kiri_cluster.prod", "join_code", regexp.MustCompile(`^kdj_`)),
					resource.TestCheckResourceAttrSet("kiri_cluster.prod", "join_expires_at"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "labels.%", "1"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "all_labels.%", "2"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "all_labels.tier", "gold"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "note", "Made by Terraform\n"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "managed_by", "terraform"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "added_by", "ada"),
					resource.TestCheckNoResourceAttr("kiri_cluster.prod", "distribution"),
					func(s *terraform.State) error {
						firstCode = s.RootModule().Resources["kiri_cluster.prod"].Primary.Attributes["join_code"]
						return nil
					},
				),
			},
			{
				// Changing labels keeps the template's label and the join code.
				Config: config(`{ env = "prod", team = "payments" }`, "Made by Terraform\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_cluster.prod", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.prod", "all_labels.%", "3"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "all_labels.tier", "gold"),
					resource.TestCheckResourceAttrWith("kiri_cluster.prod", "join_code", func(v string) error {
						if v != firstCode {
							return fmt.Errorf("join code changed on a label change")
						}
						return nil
					}),
				),
			},
			{
				// A day passes with no agent: the next apply makes a new code.
				PreConfig: func() { f.expire(f.clusterByName("prod-eu").ID) },
				Config:    config(`{ env = "prod", team = "payments" }`, "Made by Terraform\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_cluster.prod", plancheck.ResourceActionUpdate),
					plancheck.ExpectUnknownValue("kiri_cluster.prod", tfjsonpath.New("join_code")),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.prod", "status", "waiting"),
					resource.TestCheckResourceAttrWith("kiri_cluster.prod", "join_code", func(v string) error {
						if v == firstCode || v == "" {
							return fmt.Errorf("join code %q wasn't renewed", v)
						}
						return nil
					}),
				),
			},
			{
				// The agent joins and reports: Terraform sees it, and plans nothing.
				PreConfig: func() { f.connectLocked(f.clusterByName("prod-eu").ID, "") },
				Config:    config(`{ env = "prod", team = "payments" }`, "Made by Terraform\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.prod", "status", "connected"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "distribution", "k3s"),
					resource.TestCheckResourceAttr("kiri_cluster.prod", "api_host", "203.0.113.10:6443"),
					resource.TestCheckNoResourceAttr("kiri_cluster.prod", "join_expires_at"),
				),
			},
			{
				ResourceName:            "kiri_cluster.prod",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"join_code", "labels", "note"},
			},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.managed["clusters"] < 2 {
		t.Fatalf("the managed-by mark was sent %d times on cluster writes", f.managed["clusters"])
	}
}

func TestClusterNamedByItsAgent(t *testing.T) {
	f := newFakeKiri(t)
	config := f.providerBlock() + `
resource "kiri_cluster" "edge" {
  labels = { site = "dc1" }
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("kiri_cluster.edge", "name", regexp.MustCompile(`^cluster-`)),
					resource.TestCheckResourceAttr("kiri_cluster.edge", "name_pending", "true"),
				),
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					var id int64
					for k := range f.clusters {
						id = k
					}
					f.mu.Unlock()
					f.connectLocked(id, "edge-dc1")
				},
				Config:           config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.edge", "name", "edge-dc1"),
					resource.TestCheckResourceAttr("kiri_cluster.edge", "name_pending", "false"),
				),
			},
		},
	})
}

func TestRoleBindingProjectLifecycle(t *testing.T) {
	f := newFakeKiri(t)
	config := func(allows, role, quota, expires string) string {
		return f.providerBlock() + fmt.Sprintf(`
resource "kiri_cluster" "a" { name = "a" }
resource "kiri_cluster" "b" { name = "b" }

resource "kiri_role" "deployer" {
  name   = "Deployer"
  about  = "Ships releases"
  allows = %s
}

resource "kiri_project" "shop" {
  name        = "shop"
  description = "The shop"
  isolation   = true
  clusters = [
    { cluster_id = kiri_cluster.b.id, namespaces = ["shop", "shop-jobs"], cpu = 4, memory_gb = 8.5, pods = %s },
    { cluster_id = kiri_cluster.a.id, namespaces = ["shop"] },
  ]
}

resource "kiri_access_binding" "sre" {
  subject = { kind = "group", name = "SRE" }
  role    = %s
  scope   = { kind = "project", id = kiri_project.shop.id }
  %s
}

resource "kiri_access_binding" "everyone" {
  subject = { kind = "person", name = "cy" }
  role    = "viewer"
  scope   = { kind = "team" }
}
`, allows, quota, role, expires)
	}
	var bindingID, projectID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy: func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.roles)+len(f.bindings)+len(f.projects)+len(f.clusters) != 0 {
				return fmt.Errorf("left behind: %d roles, %d bindings, %d projects, %d clusters", len(f.roles), len(f.bindings), len(f.projects), len(f.clusters))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(`["restart", "view"]`, "kiri_role.deployer.id", "40", `expires_at = "2026-12-31T19:00:00+01:00"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_role.deployer", "id", "deployer"),
					resource.TestCheckResourceAttr("kiri_role.deployer", "cluster_role", "kiri:deployer"),
					resource.TestCheckResourceAttr("kiri_role.deployer", "managed_by", "terraform"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.#", "2"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.0.pods", "40"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.1.cpu", "8"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.1.memory_gb", "16"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.1.pods", "100"),
					resource.TestCheckResourceAttr("kiri_project.shop", "managed_by", "terraform"),
					// Kiri spells the group in lower case and the time in UTC; the file's spelling stays.
					resource.TestCheckResourceAttr("kiri_access_binding.sre", "subject.name", "SRE"),
					resource.TestCheckResourceAttr("kiri_access_binding.sre", "expires_at", "2026-12-31T19:00:00+01:00"),
					resource.TestCheckResourceAttr("kiri_access_binding.sre", "scope_name", "shop"),
					resource.TestCheckResourceAttr("kiri_access_binding.everyone", "scope_name", "the whole team"),
					resource.TestCheckNoResourceAttr("kiri_access_binding.everyone", "scope.id"),
					func(s *terraform.State) error {
						bindingID = s.RootModule().Resources["kiri_access_binding.sre"].Primary.ID
						projectID = s.RootModule().Resources["kiri_project.shop"].Primary.ID
						return nil
					},
				),
			},
			{
				// The role and the project change in place; the binding is given again only when its role changes.
				Config: config(`["view", "restart", "logs"]`, "kiri_role.deployer.id", "60", `expires_at = "2026-12-31T19:00:00+01:00"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_role.deployer", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("kiri_project.shop", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("kiri_access_binding.sre", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_role.deployer", "allows.#", "3"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.0.pods", "60"),
					resource.TestCheckResourceAttrWith("kiri_project.shop", "id", func(v string) error {
						if v != projectID {
							return fmt.Errorf("project %s was made again (was %s)", v, projectID)
						}
						return nil
					}),
				),
			},
			{
				Config: config(`["view", "restart", "logs"]`, `"operator"`, "60", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_access_binding.sre", plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.TestCheckResourceAttrWith("kiri_access_binding.sre", "id", func(v string) error {
					if v == bindingID {
						return fmt.Errorf("binding %s wasn't given again", v)
					}
					return nil
				}),
			},
			{ResourceName: "kiri_role.deployer", ImportState: true, ImportStateVerify: true},
			// An import lists the shares in Kiri's order (by cluster id), not the file's.
			{ResourceName: "kiri_project.shop", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"clusters"}},
			{ResourceName: "kiri_access_binding.sre", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"subject.name"}},
		},
	})
}

func TestRoleHeldByABindingIsRefusedInPlainWords(t *testing.T) {
	f := newFakeKiri(t)
	f.mu.Lock()
	by := "ada"
	f.roles["oncall"] = &apiRole{ID: "oncall", Name: "Oncall", Allows: []string{"view"}, ClusterRole: "kiri:oncall", CreatedBy: &by}
	f.bindings[1] = &apiBinding{ID: 1, Role: "oncall"}
	f.mu.Unlock()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config:             f.providerBlock() + "resource \"kiri_role\" \"oncall\" {\n  name   = \"Oncall\"\n  allows = [\"view\"]\n}\n",
				ResourceName:       "kiri_role.oncall",
				ImportState:        true,
				ImportStateId:      "oncall",
				ImportStatePersist: true,
			},
			{
				Config:      f.providerBlock(),
				ExpectError: regexp.MustCompile(`1 bindings still give this role; remove them first`),
			},
			{
				PreConfig: func() { f.mu.Lock(); delete(f.bindings, 1); f.mu.Unlock() },
				Config:    f.providerBlock(),
			},
		},
	})
}

func TestBuiltinRolesAndBadConfigAreRefused(t *testing.T) {
	f := newFakeKiri(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config:      f.providerBlock() + "resource \"kiri_role\" \"v\" {\n  name   = \"Viewer\"\n  allows = [\"view\"]\n}\n",
				ExpectError: regexp.MustCompile(`(?s)value must be none of`),
			},
			{
				Config:      f.providerBlock() + "resource \"kiri_role\" \"v\" {\n  name   = \"x\"\n  allows = [\"fly\"]\n}\n",
				ExpectError: regexp.MustCompile(`(?s)value must be one of`),
			},
			{
				Config:      f.providerBlock() + `resource "kiri_access_binding" "b" {` + "\n" + `subject = { kind = "person", name = "cy" }` + "\n" + `role = "viewer"` + "\n" + `scope = { kind = "team", id = "4" }` + "\n}",
				ExpectError: regexp.MustCompile(`The whole team takes no id`),
			},
			{
				Config:      f.providerBlock() + `resource "kiri_access_binding" "b" {` + "\n" + `subject = { kind = "person", name = "cy" }` + "\n" + `role = "viewer"` + "\n" + `scope = { kind = "cluster" }` + "\n}",
				ExpectError: regexp.MustCompile(`Scope needs an id`),
			},
			{
				Config:      f.providerBlock() + `resource "kiri_access_binding" "b" {` + "\n" + `subject = { kind = "person", name = "cy" }` + "\n" + `role = "viewer"` + "\n" + `scope = { kind = "team" }` + "\n" + `expires_at = "next week"` + "\n}",
				ExpectError: regexp.MustCompile(`expires_at is a time such as`),
			},
			{
				Config:      f.providerBlock() + `resource "kiri_cluster" "c" { name = "Not_OK" }`,
				ExpectError: regexp.MustCompile(`lowercase letters, digits and dashes`),
			},
		},
	})
}

func TestProviderConfiguration(t *testing.T) {
	f := newFakeKiri(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config:      fmt.Sprintf("provider \"kiri\" {\n endpoint = %q\n token = \"ks_test\"\n team = \"elsewhere\"\n}\ndata \"kiri_team\" \"t\" {}\n", f.srv.URL),
				ExpectError: regexp.MustCompile(`acts in team "Acme" \(acme\), not "elsewhere"`),
			},
			{
				Config:      fmt.Sprintf("provider \"kiri\" {\n endpoint = %q\n token = \"ks_wrong\"\n}\ndata \"kiri_team\" \"t\" {}\n", f.srv.URL),
				ExpectError: regexp.MustCompile(`didn't accept the API token`),
			},
			{
				Config:      "provider \"kiri\" {\n endpoint = \"http://kiri.example.com\"\n token = \"ks_test\"\n}\ndata \"kiri_team\" \"t\" {}\n",
				ExpectError: regexp.MustCompile(`plain HTTP to another computer`),
			},
		},
	})
}

func TestDataSources(t *testing.T) {
	f := newFakeKiri(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerBlock() + `
resource "kiri_cluster" "prod" { name = "prod" }
data "kiri_team" "this" {}
data "kiri_roles" "all" {}
data "kiri_cluster" "by_name" {
  name       = kiri_cluster.prod.name
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.kiri_team.this", "slug", "acme"),
					resource.TestCheckResourceAttr("data.kiri_team.this", "id", "7"),
					resource.TestCheckResourceAttr("data.kiri_team.this", "role", "owner"),
					resource.TestCheckResourceAttr("data.kiri_team.this", "agent_url", "https://edge.example.com"),
					resource.TestCheckResourceAttr("data.kiri_team.this", "join_code_hours", "24"),
					resource.TestCheckResourceAttr("data.kiri_roles.all", "roles.#", "3"),
					resource.TestCheckResourceAttr("data.kiri_roles.all", "roles.0.id", "viewer"),
					resource.TestCheckResourceAttrPair("data.kiri_cluster.by_name", "id", "kiri_cluster.prod", "id"),
					resource.TestCheckResourceAttr("data.kiri_cluster.by_name", "status", "waiting"),
				),
			},
			{
				// The agent connects while Terraform waits for it.
				PreConfig: func() {
					c := f.clusterByName("prod")
					f.mu.Lock()
					f.connectAfter[c.ID] = f.reads[c.ID] + 6
					f.mu.Unlock()
				},
				Config: f.providerBlock() + `
resource "kiri_cluster" "prod" { name = "prod" }
data "kiri_cluster" "connected" {
  id                  = kiri_cluster.prod.id
  wait_for_connection = "2m"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.kiri_cluster.connected", "status", "connected"),
					resource.TestCheckResourceAttr("data.kiri_cluster.connected", "distribution", "k3s"),
				),
			},
			{
				Config:      f.providerBlock() + `data "kiri_cluster" "none" { name = "nope" }`,
				ExpectError: regexp.MustCompile(`the team has no cluster named "nope"`),
			},
		},
	})
}
