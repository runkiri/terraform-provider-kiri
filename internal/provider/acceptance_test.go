package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The acceptance tests run against a real Kiri Cloud with TF_ACC=1. They need an API token for a team where its
// owner is an admin or owner, given as KIRI_TOKEN, and make and remove clusters, roles, projects and bindings
// in that team (use a team made for testing). KIRI_ENDPOINT, KIRI_TEAM and KIRI_CA_FILE are read as by the
// provider. TF_ACC_TERRAFORM_PATH picks the terraform or tofu binary.

func accPreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("KIRI_TOKEN") == "" {
		t.Fatal("KIRI_TOKEN must be set for acceptance tests")
	}
}

// accClient talks to the same Kiri Cloud as the provider, to check what's there after a step.
func accClient(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run with TF_ACC=1 against a real Kiri Cloud")
	}
	accPreCheck(t)
	c, err := NewClient(ClientConfig{Endpoint: os.Getenv("KIRI_ENDPOINT"), Token: os.Getenv("KIRI_TOKEN"), CAFile: os.Getenv("KIRI_CA_FILE"), Version: "acc"})
	if err != nil {
		t.Fatal(err)
	}
	team, err := c.ResolveTeam(context.Background(), os.Getenv("KIRI_TEAM"))
	if err != nil {
		t.Fatal(err)
	}
	c.OrgID = team.ID
	return c
}

// accGroups makes sure the team has these groups, which bindings name. Groups come from the team's settings or
// its identity provider, not from Terraform, so the tests make them through the API and leave them.
func accGroups(t *testing.T, api *Client, names ...string) {
	t.Helper()
	for _, n := range names {
		err := api.call(context.Background(), "POST", fmt.Sprintf("/orgs/%d/groups", api.OrgID), map[string]any{"name": n, "description": "Used by the Terraform provider's acceptance tests"}, nil, false)
		var ae *APIError
		if err != nil && !(errors.As(err, &ae) && (ae.Status == 409 || ae.Status == 422)) {
			t.Fatalf("making group %s: %v", n, err)
		}
	}
}

func accSuffix() string { return strconv.FormatInt(time.Now().UnixNano()%1e8, 36) }

func TestAccCluster(t *testing.T) {
	name := "tf-acc-" + accSuffix()
	api := accClient(t)
	config := func(labels, note string) string {
		return fmt.Sprintf(`
resource "kiri_cluster" "test" {
  name   = %q
  labels = %s
  note   = %q
}

data "kiri_cluster" "test" {
  name = kiri_cluster.test.name
}

data "kiri_team" "this" {}
`, name, labels, note)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "kiri_cluster" {
					continue
				}
				id, _ := strconv.ParseInt(rs.Primary.ID, 10, 64)
				if _, err := api.GetCluster(context.Background(), id); !IsNotFound(err) {
					return fmt.Errorf("cluster %d is still in Kiri (%v)", id, err)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(`{ env = "test" }`, "Made by the provider's acceptance tests"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.test", "name", name),
					resource.TestCheckResourceAttr("kiri_cluster.test", "status", "waiting"),
					resource.TestMatchResourceAttr("kiri_cluster.test", "join_code", regexp.MustCompile(`^kdj_`)),
					resource.TestCheckResourceAttrSet("kiri_cluster.test", "join_expires_at"),
					resource.TestCheckResourceAttr("kiri_cluster.test", "labels.env", "test"),
					resource.TestCheckResourceAttr("kiri_cluster.test", "managed_by", "terraform"),
					resource.TestCheckResourceAttrPair("data.kiri_cluster.test", "id", "kiri_cluster.test", "id"),
					resource.TestCheckResourceAttr("data.kiri_cluster.test", "managed_by", "terraform"),
					resource.TestCheckResourceAttrSet("data.kiri_team.this", "slug"),
					resource.TestCheckResourceAttrSet("data.kiri_team.this", "agent_url"),
					resource.TestCheckResourceAttrSet("data.kiri_team.this", "agent_chart"),
					resource.TestCheckResourceAttr("data.kiri_team.this", "join_code_hours", "24"),
				),
			},
			{
				Config: config(`{ env = "test", owner = "platform" }`, "Changed by the acceptance tests"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_cluster.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_cluster.test", "labels.owner", "platform"),
					resource.TestCheckResourceAttr("kiri_cluster.test", "note", "Changed by the acceptance tests"),
					resource.TestCheckResourceAttr("kiri_cluster.test", "status", "waiting"),
				),
			},
			{
				ResourceName:            "kiri_cluster.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"join_code", "labels"},
			},
		},
	})
}

func TestAccAccess(t *testing.T) {
	s := accSuffix()
	api := accClient(t)
	accGroups(t, api, "tf-acc", "tf-acc-ops")
	config := func(allows, pods, role string) string {
		return fmt.Sprintf(`
resource "kiri_cluster" "a" { name = "tf-acc-a-%[1]s" }

resource "kiri_role" "deployer" {
  name   = "TF acc %[1]s"
  about  = "Ships releases"
  allows = %[2]s
}

resource "kiri_project" "shop" {
  name        = "tf-acc-%[1]s"
  description = "Made by the acceptance tests"
  isolation   = true
  clusters = [
    { cluster_id = kiri_cluster.a.id, namespaces = ["shop", "shop-jobs"], cpu = 4, memory_gb = 8, pods = %[3]s },
  ]
}

resource "kiri_access_binding" "group" {
  subject    = { kind = "group", name = "tf-acc" }
  role       = %[4]s
  scope      = { kind = "project", id = kiri_project.shop.id }
  expires_at = %[5]q
}

resource "kiri_access_binding" "cluster" {
  subject = { kind = "group", name = "tf-acc-ops" }
  role    = "viewer"
  scope   = { kind = "cluster", id = kiri_cluster.a.id }
}

data "kiri_roles" "all" {
  depends_on = [kiri_role.deployer]
}
`, s, allows, pods, role, time.Now().Add(48*time.Hour).UTC().Truncate(time.Hour).Format(time.RFC3339))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy: func(st *terraform.State) error {
			ctx := context.Background()
			for _, rs := range st.RootModule().Resources {
				id, _ := strconv.ParseInt(rs.Primary.ID, 10, 64)
				var err error
				switch rs.Type {
				case "kiri_role":
					_, err = api.GetRole(ctx, rs.Primary.ID)
				case "kiri_project":
					_, err = api.GetProject(ctx, id)
				case "kiri_access_binding":
					_, err = api.GetBinding(ctx, id)
				case "kiri_cluster":
					_, err = api.GetCluster(ctx, id)
				default:
					continue
				}
				if !IsNotFound(err) {
					return fmt.Errorf("%s %s is still in Kiri (%v)", rs.Type, rs.Primary.ID, err)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(`["view", "logs", "restart"]`, "40", "kiri_role.deployer.id"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_role.deployer", "id", "tf-acc-"+s),
					resource.TestCheckResourceAttr("kiri_role.deployer", "cluster_role", "kiri:tf-acc-"+s),
					resource.TestCheckResourceAttr("kiri_role.deployer", "managed_by", "terraform"),
					resource.TestCheckResourceAttr("kiri_project.shop", "managed_by", "terraform"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.0.pods", "40"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.0.namespaces.#", "2"),
					resource.TestCheckResourceAttr("kiri_access_binding.group", "managed_by", "terraform"),
					resource.TestCheckResourceAttr("kiri_access_binding.group", "scope_name", "tf-acc-"+s),
					resource.TestCheckResourceAttrPair("kiri_access_binding.cluster", "scope_name", "kiri_cluster.a", "name"),
					resource.TestCheckResourceAttr("data.kiri_roles.all", "roles.0.id", "viewer"),
				),
			},
			{
				// The role and the project change in place; the bindings stay.
				Config: config(`["view", "logs", "restart", "scale"]`, "60", "kiri_role.deployer.id"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_role.deployer", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("kiri_project.shop", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("kiri_access_binding.group", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_role.deployer", "allows.#", "4"),
					resource.TestCheckResourceAttr("kiri_project.shop", "clusters.0.pods", "60"),
				),
			},
			{
				// A binding has no changes: a new role gives it again.
				Config: config(`["view", "logs", "restart", "scale"]`, "60", `"operator"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("kiri_access_binding.group", plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.TestCheckResourceAttr("kiri_access_binding.group", "role", "operator"),
			},
			{ResourceName: "kiri_role.deployer", ImportState: true, ImportStateVerify: true},
			{ResourceName: "kiri_project.shop", ImportState: true, ImportStateVerify: true},
			{ResourceName: "kiri_access_binding.cluster", ImportState: true, ImportStateVerify: true},
		},
	})
}
