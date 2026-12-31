package provider_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

type fakeHiveState struct {
	mu                  sync.Mutex
	token               string
	caFP                string
	deployCalls         int
	scaleCalls          int
	lastExpectedRev     *int64
	secretDelete409Left map[string]int
	forceFailHive       string
	nodes               map[string]fleetclient.HiveNodeInfo
	secrets             map[string]fleetclient.HiveSecretMetadata
	hives               map[string]*fleetclient.HiveDetailResponse
	routeGen            int64
}

func newFakeHiveFleet(t *testing.T) (*httptest.Server, *fakeHiveState) {
	t.Helper()
	vram := int64(24576)
	st := &fakeHiveState{
		token:               "hive-admin-token",
		routeGen:            1,
		secretDelete409Left: map[string]int{},
		nodes: map[string]fleetclient.HiveNodeInfo{
			"km-hive-1": {
				MachineID:          "km-hive-1",
				Approved:           true,
				Cordoned:           false,
				Healthy:            true,
				LeaseExpiresAtMs:   1900000000000,
				Arch:               "amd64",
				Labels:             map[string]string{"provider": "hetzner", "region": "eu", "role": "db"},
				CPUMillicoresTotal: 2000,
				MemoryMiBTotal:     4096,
				GPUs: []fleetclient.HiveGPUDevice{
					{
						PhysicalID: "GPU-1111",
						CDIID:      "nvidia.com/gpu=0",
						Vendor:     "nvidia",
						Model:      "RTX 4090",
						VRAMMiB:    &vram,
						HooksFree:  true,
						VFIOBound:  false,
					},
				},
			},
			"km-hive-2": {
				MachineID:          "km-hive-2",
				Approved:           true,
				Cordoned:           false,
				Healthy:            true,
				LeaseExpiresAtMs:   1900000000000,
				Arch:               "amd64",
				Labels:             map[string]string{"provider": "hetzner", "region": "eu", "role": "app"},
				CPUMillicoresTotal: 2000,
				MemoryMiBTotal:     4096,
			},
			"km-hive-3": {
				MachineID:          "km-hive-3",
				Approved:           true,
				Cordoned:           false,
				Healthy:            true,
				LeaseExpiresAtMs:   1900000000000,
				Arch:               "arm64",
				Labels:             map[string]string{"provider": "hetzner", "region": "eu", "role": "app"},
				CPUMillicoresTotal: 4000,
				MemoryMiBTotal:     8192,
			},
		},
		secrets: map[string]fleetclient.HiveSecretMetadata{},
		hives:   map[string]*fleetclient.HiveDetailResponse{},
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+st.token {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()

		writeJSON := func(code int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(v)
		}

		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		segs := strings.Split(strings.Trim(path, "/"), "/")

		switch {
		case r.Method == http.MethodGet && path == "hive-nodes":
			out := make([]fleetclient.HiveNodeInfo, 0, len(st.nodes))
			for _, n := range st.nodes {
				out = append(out, n)
			}
			writeJSON(200, out)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "hive-nodes" && (segs[2] == "cordon" || segs[2] == "uncordon"):
			n, ok := st.nodes[segs[1]]
			if !ok {
				http.Error(w, `{"error":"node not found"}`, 404)
				return
			}
			n.Cordoned = segs[2] == "cordon"
			st.nodes[segs[1]] = n
			writeJSON(200, fleetclient.HiveActionResponse{OK: true, EffectsCount: 1})

		case r.Method == http.MethodGet && path == "secrets":
			out := make([]fleetclient.HiveSecretMetadata, 0, len(st.secrets))
			for _, s := range st.secrets {
				out = append(out, s)
			}
			writeJSON(200, out)

		case r.Method == http.MethodPut && len(segs) == 2 && segs[0] == "secrets":
			var req fleetclient.PutHiveSecretRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, `{"error":"bad request"}`, 400)
				return
			}
			var raw []byte
			if req.Value != nil {
				raw = []byte(*req.Value)
			} else if req.ValueB64 != nil {
				var err error
				raw, err = base64.StdEncoding.DecodeString(*req.ValueB64)
				if err != nil {
					http.Error(w, `{"error":"bad base64"}`, 400)
					return
				}
			}
			sum := sha256.Sum256(raw)
			prev := st.secrets[segs[1]]
			meta := fleetclient.HiveSecretMetadata{
				Name:        segs[1],
				Digest:      "sha256:" + hex.EncodeToString(sum[:]),
				Version:     prev.Version + 1,
				ByteLen:     int64(len(raw)),
				UpdatedAtMs: 1700000000000 + prev.Version + 1,
			}
			st.secrets[segs[1]] = meta
			writeJSON(200, meta)

		case r.Method == http.MethodDelete && len(segs) == 2 && segs[0] == "secrets":
			if _, ok := st.secrets[segs[1]]; !ok {
				http.Error(w, `{"error":"secret not found"}`, 404)
				return
			}
			// Simulate real kiri-fleetd returning 409 SecretInUse while removed Hive tasks drain.
			if left := st.secretDelete409Left[segs[1]]; left > 0 {
				st.secretDelete409Left[segs[1]] = left - 1
				http.Error(w, `{"error":"secret is still referenced by draining hive tasks"}`, http.StatusConflict)
				return
			}
			delete(st.secrets, segs[1])
			writeJSON(200, map[string]bool{"ok": true})

		case r.Method == http.MethodPost && path == "hives/plan":
			var req fleetclient.HiveComposeInput
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req.HiveName
			if name == "" {
				name = "demo"
			}
			if strings.Contains(req.ComposeYAML, "missing_secret_marker") {
				hint := "Create the secret first"
				writeJSON(200, fleetclient.HivePlanResponse{
					Deployable: false,
					Diagnostics: []fleetclient.HiveDiagnostic{
						{Severity: "error", Path: "secrets.missing", Code: "missing_secret", Message: "secret missing is not defined", Hint: &hint},
					},
				})
				return
			}
			curRev := int64(0)
			action := "create"
			if existing, ok := st.hives[name]; ok {
				curRev = existing.Hive.ActiveRevision
				action = "update"
			}
			writeJSON(200, fleetclient.HivePlanResponse{
				Deployable: true,
				Plan: &fleetclient.HivePlan{
					Hive:            name,
					CurrentRevision: curRev,
					NextRevision:    curRev + 1,
					Services:        map[string]string{"api": action},
				},
			})

		case r.Method == http.MethodPost && path == "hives":
			var req fleetclient.HiveDeployRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			st.deployCalls++
			st.lastExpectedRev = req.ExpectedRevision
			name := req.HiveName
			if name == "" {
				name = "demo"
			}
			var prevRev *int64
			nextRev := int64(1)
			revisions := map[string]json.RawMessage{}
			if existing, ok := st.hives[name]; ok {
				if req.ExpectedRevision != nil && *req.ExpectedRevision != existing.Hive.LatestRevision() {
					http.Error(w, `{"error":"revision conflict"}`, http.StatusConflict)
					return
				}
				prev := existing.Hive.ActiveRevision
				prevRev = &prev
				nextRev = existing.Hive.LatestRevision() + 1
				for k, v := range existing.Hive.Revisions {
					revisions[k] = v
				}
			}
			specJSON := json.RawMessage(`{"name":"` + name + `","services":{"api":{"replicas":1}}}`)
			revisions[fmt.Sprintf("%d", nextRev)] = specJSON
			st.routeGen++
			meshIP := "10.100.0.12"
			status := "steady"
			var events []fleetclient.HiveDeploymentEvent
			if st.forceFailHive == name {
				status = "failed"
				events = []fleetclient.HiveDeploymentEvent{
					{Hive: name, Revision: nextRev, Kind: "deploy-failed", Message: "container exited with status 1"},
				}
			}
			routes := fleetclient.HivePublishedRouteTable{
				Generation:      st.routeGen,
				AckedGeneration: st.routeGen,
				Routes: []fleetclient.HivePublishedRoute{
					{
						Hive:    name,
						Service: "api",
						Domain:  fleetclient.HiveDomainSpec{Host: "app.example.com", Port: 80, TLS: "auto"},
						Backends: []fleetclient.HiveRouteBackend{
							{TaskID: "t-api-1", MachineID: "km-hive-2", Address: meshIP, Port: 80},
						},
					},
				},
			}
			det := &fleetclient.HiveDetailResponse{
				Hive: fleetclient.HiveRecord{
					Name:                    name,
					ActiveRevision:          nextRev,
					PreviousRevision:        prevRev,
					Status:                  status,
					Revisions:               revisions,
					ServiceReplicaOverrides: map[string]int64{},
				},
				ActiveSpec: specJSON,
				Tasks: []fleetclient.HiveTaskRecord{
					{
						TaskID:    "t-api-1",
						AttemptID: "a-1",
						Hive:      name,
						Service:   "api",
						Revision:  nextRev,
						MachineID: "km-hive-2",
						State:     "running",
						Health:    "healthy",
						MeshIP:    &meshIP,
					},
				},
				Events: events,
				Routes: routes,
			}
			st.hives[name] = det
			writeJSON(200, fleetclient.HiveDeployResponse{
				Hive:         det.Hive,
				Tasks:        det.Tasks,
				EffectsCount: 1,
			})

		case r.Method == http.MethodGet && len(segs) == 2 && segs[0] == "hives":
			det, ok := st.hives[segs[1]]
			if !ok {
				http.Error(w, `{"error":"hive not found"}`, 404)
				return
			}
			writeJSON(200, det)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "hives" && segs[2] == "scale":
			det, ok := st.hives[segs[1]]
			if !ok {
				http.Error(w, `{"error":"hive not found"}`, 404)
				return
			}
			var req fleetclient.HiveScaleRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			st.scaleCalls++
			if det.Hive.ServiceReplicaOverrides == nil {
				det.Hive.ServiceReplicaOverrides = map[string]int64{}
			}
			det.Hive.ServiceReplicaOverrides[req.Service] = req.Replicas
			var kept []fleetclient.HiveTaskRecord
			for _, tk := range det.Tasks {
				if tk.Service != req.Service {
					kept = append(kept, tk)
				}
			}
			for i := int64(1); i <= req.Replicas; i++ {
				ip := fmt.Sprintf("10.100.0.%d", 10+i)
				kept = append(kept, fleetclient.HiveTaskRecord{
					TaskID:    fmt.Sprintf("t-%s-%d", req.Service, i),
					AttemptID: "a-1",
					Hive:      segs[1],
					Service:   req.Service,
					Revision:  det.Hive.ActiveRevision,
					MachineID: "km-hive-2",
					State:     "running",
					Health:    "healthy",
					MeshIP:    &ip,
				})
			}
			det.Tasks = kept
			writeJSON(200, fleetclient.HiveActionResponse{OK: true, Hive: &det.Hive, EffectsCount: 1})

		case r.Method == http.MethodDelete && len(segs) == 2 && segs[0] == "hives":
			if _, ok := st.hives[segs[1]]; !ok {
				http.Error(w, `{"error":"hive not found"}`, 404)
				return
			}
			delete(st.hives, segs[1])
			// Simulate async task drain causing 409 SecretInUse on the first 2 secret deletes.
			st.secretDelete409Left["db_pass"] = 2
			writeJSON(200, fleetclient.HiveActionResponse{OK: true, EffectsCount: 1})

		case r.Method == http.MethodGet && path == "hive-routes":
			var allRoutes []fleetclient.HivePublishedRoute
			names := make([]string, 0, len(st.hives))
			for name := range st.hives {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				allRoutes = append(allRoutes, st.hives[name].Routes.Routes...)
			}
			writeJSON(200, fleetclient.HivePublishedRouteTable{
				Generation:      st.routeGen,
				AckedGeneration: st.routeGen,
				Routes:          allRoutes,
			})

		default:
			http.Error(w, `{"error":"not found"}`, 404)
		}
	}))

	sum := sha256.Sum256(srv.Certificate().Raw)
	st.caFP = hex.EncodeToString(sum[:])
	return srv, st
}

func TestHiveEndToEnd(t *testing.T) {
	srv, st := newFakeHiveFleet(t)
	defer srv.Close()

	providerCfg := fmt.Sprintf(`
provider "kiri" {
  fleet_url            = %q
  fleet_token          = %q
  fleet_ca_fingerprint = %q
}
`, srv.URL, st.token, st.caFP)

	const composeV1 = `services:
  api:
    image: nginx:1.27-alpine
    deploy:
      replicas: 1
    x-kiri:
      domains:
        - "app.example.com:80"
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: providerCfg + fmt.Sprintf(`
data "kiri_hive_nodes" "all" {
  labels        = { provider = "hetzner", region = "eu" }
  healthy_only  = true
  approved_only = true
  wait_for      = 3
  wait_timeout  = "5s"
}

data "kiri_hive_nodes" "schedulable" {
  labels           = { provider = "hetzner", region = "eu" }
  healthy_only     = true
  exclude_cordoned = true
  depends_on       = [kiri_hive_node_cordon.maint]
}

data "kiri_hive_nodes" "missing_empty_label" {
  labels = { nonexistent = "" }
}

data "kiri_hive_nodes" "db" {
  labels = { role = "db" }
  arch   = "amd64"
}

resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = "s3cr3t-v1"
}

resource "kiri_hive_secret" "tls_key" {
  name         = "tls_key"
  value_base64 = base64encode("binary-key-bytes")
}

data "kiri_hive_secrets" "all" {
  depends_on = [kiri_hive_secret.db_pass, kiri_hive_secret.tls_key]
}

data "kiri_hive_plan" "ok" {
  name         = "demo"
  compose_yaml = %q
}

data "kiri_hive_plan" "blocked" {
  name         = "demo"
  compose_yaml = "missing_secret_marker"
}

resource "kiri_hive" "demo" {
  name            = "demo"
  compose_yaml    = %q
  env             = { APP_ENV = "prod" }
  profiles        = ["web"]
  triggers        = { db_pass = tostring(kiri_hive_secret.db_pass.version) }
  wait_for_steady = true
  wait_timeout    = "30s"
  depends_on      = [kiri_hive_secret.db_pass]
}

data "kiri_hive" "demo" {
  name       = kiri_hive.demo.name
  depends_on = [kiri_hive.demo]
}

data "kiri_hive_routes" "demo" {
  hive       = kiri_hive.demo.name
  service    = "api"
  depends_on = [kiri_hive.demo]
}

resource "kiri_hive_node_cordon" "maint" {
  machine_id = "km-hive-3"
  cordoned   = true
}
`, composeV1, composeV1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.kiri_hive_nodes.all", "ids.#", "3"),
					resource.TestCheckResourceAttr("data.kiri_hive_nodes.schedulable", "ids.#", "2"),
					resource.TestCheckResourceAttr("data.kiri_hive_nodes.missing_empty_label", "ids.#", "0"),
					resource.TestCheckResourceAttr("data.kiri_hive_nodes.db", "ids.0", "km-hive-1"),
					resource.TestCheckResourceAttr("data.kiri_hive_nodes.db", "nodes.0.gpus.#", "1"),
					resource.TestCheckResourceAttr("data.kiri_hive_nodes.db", "nodes.0.gpus.0.model", "RTX 4090"),
					resource.TestCheckResourceAttr("kiri_hive_secret.db_pass", "version", "1"),
					resource.TestCheckResourceAttr("kiri_hive_secret.db_pass", "byte_len", "9"),
					resource.TestCheckResourceAttr("kiri_hive_secret.tls_key", "version", "1"),
					resource.TestCheckResourceAttr("data.kiri_hive_secrets.all", "names.#", "2"),
					resource.TestCheckResourceAttr("data.kiri_hive_plan.ok", "deployable", "true"),
					resource.TestCheckResourceAttr("data.kiri_hive_plan.ok", "services.api", "create"),
					resource.TestCheckResourceAttr("data.kiri_hive_plan.blocked", "deployable", "false"),
					resource.TestCheckResourceAttr("data.kiri_hive_plan.blocked", "diagnostics.0.code", "missing_secret"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "status", "steady"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "active_revision", "1"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "latest_revision", "1"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "running_tasks", "1"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "domains.0", "app.example.com"),
					resource.TestCheckResourceAttr("data.kiri_hive.demo", "status", "steady"),
					resource.TestCheckResourceAttr("data.kiri_hive_routes.demo", "routes.#", "1"),
					resource.TestCheckResourceAttr("data.kiri_hive_routes.demo", "routes.0.host", "app.example.com"),
					resource.TestCheckResourceAttr("kiri_hive_node_cordon.maint", "cordoned", "true"),
					resource.TestCheckResourceAttr("kiri_hive_node_cordon.maint", "arch", "arm64"),
				),
			},
			{
				// Step 2: Scale in place via service_replicas (must call /scale without redeploying!),
				// and uncordon the maintenance node in place.
				Config: providerCfg + fmt.Sprintf(`
resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = "s3cr3t-v1"
}

resource "kiri_hive" "demo" {
  name             = "demo"
  compose_yaml     = %q
  env              = { APP_ENV = "prod" }
  profiles         = ["web"]
  triggers         = { db_pass = tostring(kiri_hive_secret.db_pass.version) }
  service_replicas = { api = 3 }
  wait_for_steady  = true
  wait_timeout     = "30s"
}

resource "kiri_hive_node_cordon" "maint" {
  machine_id = "km-hive-3"
  cordoned   = false
}
`, composeV1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_hive.demo", "active_revision", "1"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "running_tasks", "3"),
					resource.TestCheckResourceAttr("kiri_hive_node_cordon.maint", "cordoned", "false"),
				),
			},
			{
				// Step 3: Rotate secret -> triggers changes -> forces Hive rolling re-deploy to revision 2
				// with expected_revision = 1!
				Config: providerCfg + fmt.Sprintf(`
resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = "s3cr3t-v2-rotated"
}

resource "kiri_hive" "demo" {
  name            = "demo"
  compose_yaml    = %q
  env             = { APP_ENV = "prod" }
  profiles        = ["web"]
  triggers        = { db_pass = tostring(kiri_hive_secret.db_pass.version) }
  wait_for_steady = true
  wait_timeout    = "30s"
}

resource "kiri_hive_node_cordon" "maint" {
  machine_id = "km-hive-3"
  cordoned   = true
}
`, composeV1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_hive_secret.db_pass", "version", "2"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "active_revision", "2"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "previous_revision", "1"),
					resource.TestCheckResourceAttr("kiri_hive.demo", "running_tasks", "1"),
					resource.TestCheckResourceAttr("kiri_hive_node_cordon.maint", "cordoned", "true"),
				),
			},
			{
				ResourceName:            "kiri_hive_secret.db_pass",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"value"},
			},
			{
				ResourceName:      "kiri_hive_node_cordon.maint",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:            "kiri_hive.demo",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"compose_yaml", "env", "profiles", "triggers", "wait_for_steady", "wait_timeout"},
			},
		},
	})

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.deployCalls != 2 {
		t.Fatalf("expected exactly 2 deploy calls (initial + trigger rotation), got %d", st.deployCalls)
	}
	if st.scaleCalls != 1 {
		t.Fatalf("expected exactly 1 in-place scale call, got %d", st.scaleCalls)
	}
	if st.lastExpectedRev == nil || *st.lastExpectedRev != 1 {
		t.Fatalf("expected optimistic concurrency expected_revision=1 on update, got %v", st.lastExpectedRev)
	}
	if len(st.hives) != 0 {
		t.Fatalf("expected all hives removed on destroy, remaining: %d", len(st.hives))
	}
	if len(st.secrets) != 0 {
		t.Fatalf("expected all secrets deleted on destroy (after 409 drain retries), remaining: %d", len(st.secrets))
	}
	if st.nodes["km-hive-3"].Cordoned {
		t.Fatalf("expected km-hive-3 to be uncordoned on destroy")
	}
}

func TestHiveGuardrailsAndPartialState(t *testing.T) {
	srv, st := newFakeHiveFleet(t)
	defer srv.Close()

	// Pre-seed an unmanaged Hive and secret to verify Create refuses to overwrite them.
	st.mu.Lock()
	st.hives["existing-hive"] = &fleetclient.HiveDetailResponse{
		Hive: fleetclient.HiveRecord{Name: "existing-hive", ActiveRevision: 1, Status: "steady"},
	}
	st.secrets["existing_sec"] = fleetclient.HiveSecretMetadata{Name: "existing_sec", Version: 1}
	st.forceFailHive = "flaky-hive"
	st.mu.Unlock()

	providerCfg := fmt.Sprintf(`
provider "kiri" {
  fleet_url            = %q
  fleet_token          = %q
  fleet_ca_fingerprint = %q
}
`, srv.URL, st.token, st.caFP)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6Factories(),
		Steps: []resource.TestStep{
			{
				// Non-canonical Hive name rejected at plan time.
				Config: providerCfg + `
resource "kiri_hive" "bad" {
  name         = "My_App"
  compose_yaml = "services:\n  api:\n    image: nginx:1.27\n"
}
`,
				ExpectError: regexp.MustCompile(`canonical lowercase DNS label`),
			},
			{
				// Repeated dash rejected at plan time.
				Config: providerCfg + `
resource "kiri_hive" "bad2" {
  name         = "my--app"
  compose_yaml = "services:\n  api:\n    image: nginx:1.27\n"
}
`,
				ExpectError: regexp.MustCompile(`canonical lowercase DNS label`),
			},
			{
				// Unmanaged existing Hive is not overwritten on Create.
				Config: providerCfg + `
resource "kiri_hive" "existing" {
  name         = "existing-hive"
  compose_yaml = "services:\n  api:\n    image: nginx:1.27\n"
}
`,
				ExpectError: regexp.MustCompile(`already exists in kiri-fleetd`),
			},
			{
				// Unmanaged existing secret is not overwritten on Create.
				Config: providerCfg + `
resource "kiri_hive_secret" "existing" {
  name  = "existing_sec"
  value = "do-not-clobber"
}
`,
				ExpectError: regexp.MustCompile(`already exists in kiri-fleetd`),
			},
			{
				// Replicas above MAX_REPLICAS (1024) rejected BEFORE DeployHive is called.
				Config: providerCfg + `
resource "kiri_hive" "toomany" {
  name             = "too-many-replicas"
  compose_yaml     = "services:\n  api:\n    image: nginx:1.27\n"
  service_replicas = { api = 1025 }
}
`,
				ExpectError: regexp.MustCompile(`must be between 0 and 1024`),
			},
			{
				// Deploy succeeds then wait_for_steady fails -> state MUST be persisted so destroy cleans it up!
				Config: providerCfg + `
resource "kiri_hive" "flaky" {
  name            = "flaky-hive"
  compose_yaml    = "services:\n  api:\n    image: nginx:1.27\n"
  wait_for_steady = true
  wait_timeout    = "5s"
}
`,
				ExpectError: regexp.MustCompile(`did not converge \(failed`),
			},
		},
	})

	st.mu.Lock()
	defer st.mu.Unlock()
	if _, leaked := st.hives["flaky-hive"]; leaked {
		t.Fatalf("expected flaky-hive to be tracked in state after failed wait_for_steady and cleaned up on destroy")
	}
}

func TestFleetTokenNoChurnOnInstallVersionOrUnsetLabels(t *testing.T) {
	srv, st := newFakeFleet(t)
	defer srv.Close()

	providerCfg := fmt.Sprintf(`
provider "kiri" {
  fleet_url            = %q
  fleet_token          = %q
  fleet_ca_fingerprint = %q
}
`, srv.URL, st.token, st.caFP)

	var initialUserData, initialJoinCmd string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6Factories(),
		Steps: []resource.TestStep{
			{
				// Token with NO labels and NO install_version (mirrors v0.2.1 configs).
				Config: providerCfg + `
resource "kiri_fleet_token" "minimal" {
  label = "minimal"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_fleet_token.minimal", "label", "minimal"),
					resource.TestCheckNoResourceAttr("kiri_fleet_token.minimal", "install_version"),
					resource.TestCheckResourceAttrSet("kiri_fleet_token.minimal", "user_data"),
					resource.TestCheckResourceAttrSet("kiri_fleet_token.minimal", "join_command"),
					resource.TestCheckResourceAttrWith("kiri_fleet_token.minimal", "user_data", func(v string) error {
						initialUserData = v
						return nil
					}),
					resource.TestCheckResourceAttrWith("kiri_fleet_token.minimal", "join_command", func(v string) error {
						initialJoinCmd = v
						return nil
					}),
				),
			},
			{
				// Endpoint-only update preserves stored join_command/cloud_init_join identically
				// between ModifyPlan and Update while updating user_data.
				Config: providerCfg + `
resource "kiri_fleet_token" "minimal" {
  label    = "minimal"
  endpoint = "203.0.113.10:51820"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("kiri_fleet_token.minimal", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_fleet_token.minimal", "endpoint", "203.0.113.10:51820"),
					resource.TestCheckResourceAttrWith("kiri_fleet_token.minimal", "user_data", func(v string) error {
						initialUserData = v
						return nil
					}),
					resource.TestCheckResourceAttrWith("kiri_fleet_token.minimal", "join_command", func(v string) error {
						if v != initialJoinCmd {
							return fmt.Errorf("join_command changed on endpoint-only update: got %q want %q", v, initialJoinCmd)
						}
						return nil
					}),
				),
			},
			{
				// Setting install_version in place MUST update only join_command/cloud_init_join
				// and MUST NOT replace the token or change user_data!
				Config: providerCfg + `
resource "kiri_fleet_token" "minimal" {
  label           = "minimal"
  endpoint        = "203.0.113.10:51820"
  install_version = "v0.4.0-alpha.4"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("kiri_fleet_token.minimal", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_fleet_token.minimal", "install_version", "v0.4.0-alpha.4"),
					resource.TestCheckResourceAttrWith("kiri_fleet_token.minimal", "user_data", func(v string) error {
						if v != initialUserData {
							return fmt.Errorf("user_data changed when only install_version changed: got %q want %q", v, initialUserData)
						}
						return nil
					}),
				),
			},
		},
	})
}
