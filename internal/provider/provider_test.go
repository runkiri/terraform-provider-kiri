package provider_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
	"github.com/canestack/terraform-provider-kiri/internal/nodeclient"
	"github.com/canestack/terraform-provider-kiri/internal/provider"
)

func testProtoV6Factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"kiri": providerserver.NewProtocol6WithError(provider.New("test")()),
	}
}

// --- 1. Pure local data.kiri_node_userdata (no Fleet configured) ---

func TestNodeUserdataDataSource(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: `
provider "kiri" {}

data "kiri_node_userdata" "hetzner" {
  version        = "v0.3.0-alpha.1"
  arch           = "arm64"
  fleet_url      = "https://fleet.example.com:8443"
  ca_fingerprint = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  join_token     = "kjt_demo"
  hostname       = "kiri-cp-1"
  labels         = { env = "prod", cloud = "hetzner" }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.kiri_node_userdata.hetzner", "arch", "aarch64"),
					resource.TestCheckResourceAttr("data.kiri_node_userdata.hetzner", "cloud_raw_gz_url", "https://github.com/libracoder/kiri-linux/releases/download/v0.3.0-alpha.1/kiri-linux-v0.3.0-alpha.1-aarch64-cloud.raw.gz"),
					resource.TestCheckResourceAttr("data.kiri_node_userdata.hetzner", "iso_url", "https://github.com/libracoder/kiri-linux/releases/download/v0.3.0-alpha.1/kiri-linux-v0.3.0-alpha.1-aarch64.iso"),
					resource.TestCheckResourceAttrSet("data.kiri_node_userdata.hetzner", "user_data"),
					resource.TestCheckResourceAttrSet("data.kiri_node_userdata.hetzner", "user_data_toml"),
					resource.TestCheckResourceAttrSet("data.kiri_node_userdata.hetzner", "user_data_base64"),
					resource.TestCheckResourceAttrSet("data.kiri_node_userdata.hetzner", "join_command"),
					resource.TestCheckResourceAttrSet("data.kiri_node_userdata.hetzner", "cloud_init_join"),
					resource.TestCheckResourceAttr("data.kiri_node_userdata.hetzner", "bundle_url", "https://github.com/libracoder/kiri-linux/releases/download/v0.3.0-alpha.1/kiri-linux-v0.3.0-alpha.1-aarch64-bundle.tar.gz"),
					resource.TestCheckResourceAttr("data.kiri_node_userdata.hetzner", "manifest_url", "https://github.com/libracoder/kiri-linux/releases/download/v0.3.0-alpha.1/kiri-linux-v0.3.0-alpha.1-aarch64-manifest.json"),
					resource.TestCheckResourceAttr("data.kiri_node_userdata.hetzner", "install_script_url", "https://raw.githubusercontent.com/libracoder/kiri-linux/v0.3.0-alpha.1/scripts/install.sh"),
				),
			},
		},
	})
}

// --- 2. kiri_local_cluster (create, scale up/down, import, destroy via fake kirictl) ---

func TestLocalClusterResource(t *testing.T) {
	tmp := t.TempDir()
	clustersDir := filepath.Join(tmp, "clusters")
	t.Setenv("KIRI_CLUSTERS_DIR", clustersDir)

	fakeKirictl := filepath.Join(tmp, "fake-kirictl.sh")
	script := `#!/bin/sh
set -eu
CLUSTERS_DIR="${KIRI_CLUSTERS_DIR}"
sub="$1"; shift
case "$sub" in
  cluster)
    action="$1"; shift
    case "$action" in
      create)
        name="$1"; shift
        cp=1; wk=1; rt="auto"; ha="false"
        while [ $# -gt 0 ]; do
          case "$1" in
            --controlplanes) cp="$2"; shift 2;;
            --workers) wk="$2"; shift 2;;
            --runtime) rt="$2"; shift 2;;
            --ha) ha="true"; shift;;
            --engine|--image) shift 2;;
            *) shift;;
          esac
        done
        mkdir -p "$CLUSTERS_DIR/$name"
        python3 -c '
import json, sys, os
name, cp, wk, rt, ha, d = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4], sys.argv[5]=="true", sys.argv[6]
meta = {
  "name": name, "engine_cli": "docker", "engine_name": "docker", "arch": "arm64",
  "image": "ghcr.io/libracoder/kiri-linux:v0.3.0-alpha.1", "runtime": rt,
  "network": f"kiri-{name}", "api_port": 16443, "mtls_port": 17443, "ha": ha,
  "controlplanes": [f"kiri-{name}-cp-{i+1}" for i in range(cp)],
  "workers": [f"kiri-{name}-wk-{i+1}" for i in range(wk)],
}
open(os.path.join(d, "cluster.json"), "w").write(json.dumps(meta))
' "$name" "$cp" "$wk" "$rt" "$ha" "$CLUSTERS_DIR/$name"
        cat <<'KC' > "$CLUSTERS_DIR/$name/kubeconfig"
apiVersion: v1
clusters:
- cluster:
    certificate-authority-data: Q0EtUEVN
    server: https://127.0.0.1:16443
users:
- user:
    client-certificate-data: Q0VSVC1QRU0=
    client-key-data: S0VZLVBFTQ==
KC
        ;;
      join)
        name="$1"; shift
        role="worker"
        while [ $# -gt 0 ]; do
          case "$1" in
            --role) role="$2"; shift 2;;
            *) shift;;
          esac
        done
        python3 -c '
import json, sys, os
name, role, d = sys.argv[1], sys.argv[2], sys.argv[3]
p = os.path.join(d, "cluster.json")
m = json.load(open(p))
if role == "cp":
  n = len(m["controlplanes"]) + 1
  m["controlplanes"].append(f"kiri-{name}-cp-{n}")
else:
  n = len(m["workers"]) + 1
  m["workers"].append(f"kiri-{name}-wk-{n}")
open(p, "w").write(json.dumps(m))
' "$name" "$role" "$CLUSTERS_DIR/$name"
        ;;
      leave)
        name="$1"; node="$2"
        python3 -c '
import json, sys, os
node, d = sys.argv[1], sys.argv[2]
p = os.path.join(d, "cluster.json")
m = json.load(open(p))
m["controlplanes"] = [x for x in m["controlplanes"] if x != node]
m["workers"] = [x for x in m["workers"] if x != node]
open(p, "w").write(json.dumps(m))
' "$node" "$CLUSTERS_DIR/$name"
        ;;
      destroy)
        name="$1"
        rm -rf "$CLUSTERS_DIR/$name"
        ;;
    esac
    ;;
esac
`
	if err := os.WriteFile(fakeKirictl, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	providerCfg := fmt.Sprintf(`provider "kiri" { kirictl_path = %q }`, fakeKirictl)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: providerCfg + `
resource "kiri_local_cluster" "dev" {
  name           = "dev"
  control_planes = 1
  workers        = 1
  runtime        = "kiri"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "name", "dev"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "control_planes", "1"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "workers", "1"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "host", "https://127.0.0.1:16443"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "mtls_endpoint", "127.0.0.1:17443"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "worker_nodes.#", "1"),
				),
			},
			{
				// Scale workers up to 3 in place!
				Config: providerCfg + `
resource "kiri_local_cluster" "dev" {
  name           = "dev"
  control_planes = 1
  workers        = 3
  runtime        = "kiri"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "workers", "3"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "worker_nodes.#", "3"),
				),
			},
			{
				// Scale workers down to 1 in place!
				Config: providerCfg + `
resource "kiri_local_cluster" "dev" {
  name           = "dev"
  control_planes = 1
  workers        = 1
  runtime        = "kiri"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "workers", "1"),
					resource.TestCheckResourceAttr("kiri_local_cluster.dev", "worker_nodes.#", "1"),
				),
			},
			{
				ResourceName:      "kiri_local_cluster.dev",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})

	// Verify destroy cleaned up cluster.json
	if _, err := os.Stat(filepath.Join(clustersDir, "dev", "cluster.json")); !os.IsNotExist(err) {
		t.Fatalf("expected cluster dir to be removed on destroy")
	}
}

// --- 3. Direct mTLS :7443 node resource & data sources ---

func TestNodeDirectMTLSResources(t *testing.T) {
	caPEM, srvCertPEM, srvKeyPEM, cliCertPEM, cliKeyPEM := makePKI(t)
	srvCert, err := tls.X509KeyPair(srvCertPEM, srvKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{srvCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var mu sync.Mutex
	var rev int64 = 1
	var staged string
	caB64 := base64.StdEncoding.EncodeToString([]byte("NODE-CA"))
	kcYAML := "apiVersion: v1\nclusters:\n- cluster:\n    certificate-authority-data: " + caB64 + "\n    server: https://127.0.0.1:6443\n"

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				raw, err := nodeclient.ReadFrameRaw(c)
				if err != nil {
					return
				}
				var req struct {
					Op     string `json:"op"`
					OCIRef string `json:"oci_ref"`
				}
				_ = json.Unmarshal(raw, &req)
				mu.Lock()
				defer mu.Unlock()
				switch req.Op {
				case "get-status":
					_ = nodeclient.WriteFrame(c, map[string]any{
						"kind":            "status",
						"hostname":        "standalone-1",
						"image":           "v0.3.0-alpha.1",
						"active_slot":     "A",
						"boot_state":      map[string]any{"state": "committed"},
						"config_revision": rev,
						"telemetry":       map[string]any{"kernel_version": "6.12.0", "arch": "x86_64", "cpu_cores": 8, "mem_total_kib": 8388608, "state_encrypted": true, "tpm2_present": true},
					})
				case "apply-config":
					rev++
					_ = nodeclient.WriteFrame(c, map[string]any{"kind": "applied", "revision": rev, "dry_run": false})
				case "confirm-transaction":
					_ = nodeclient.WriteFrame(c, map[string]any{"kind": "confirmed", "active_slot": "A"})
				case "stage-upgrade":
					staged = req.OCIRef
					_ = nodeclient.WriteFrame(c, map[string]any{"kind": "upgrade-staged", "target_slot": "B", "oci_ref": req.OCIRef})
				case "get-kubeconfig":
					_ = nodeclient.WriteFrame(c, map[string]any{"kind": "kubeconfig", "kubeconfig": kcYAML})
				}
			}(conn)
		}
	}()

	dir := t.TempDir()
	caFile := filepath.Join(dir, "ca.crt")
	certFile := filepath.Join(dir, "client.crt")
	keyFile := filepath.Join(dir, "client.key")
	_ = os.WriteFile(caFile, caPEM, 0o600)
	_ = os.WriteFile(certFile, cliCertPEM, 0o600)
	_ = os.WriteFile(keyFile, cliKeyPEM, 0o600)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "kiri" {}

resource "kiri_node_config" "edge" {
  endpoint            = %q
  ca_file             = %q
  client_cert_file    = %q
  client_key_file     = %q
  config_json         = jsonencode({ schema = "kiri.node/v1", hostname = "standalone-1" })
  stage_upgrade_image = "ghcr.io/libracoder/kiri-linux:v0.3.1"
}

data "kiri_node_status" "edge" {
  endpoint         = %q
  ca_file          = %q
  client_cert_file = %q
  client_key_file  = %q
  depends_on       = [kiri_node_config.edge]
}

data "kiri_node_kubeconfig" "edge" {
  endpoint         = %q
  ca_file          = %q
  client_cert_file = %q
  client_key_file  = %q
}
`, ln.Addr().String(), caFile, certFile, keyFile, ln.Addr().String(), caFile, certFile, keyFile, ln.Addr().String(), caFile, certFile, keyFile),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_node_config.edge", "hostname", "standalone-1"),
					resource.TestCheckResourceAttr("kiri_node_config.edge", "active_slot", "A"),
					resource.TestCheckResourceAttr("data.kiri_node_status.edge", "cpu_cores", "8"),
					resource.TestCheckResourceAttr("data.kiri_node_status.edge", "state_encrypted", "true"),
					resource.TestCheckResourceAttr("data.kiri_node_kubeconfig.edge", "host", "https://127.0.0.1:6443"),
					resource.TestCheckResourceAttr("data.kiri_node_kubeconfig.edge", "cluster_ca_certificate", "NODE-CA"),
				),
			},
		},
	})

	mu.Lock()
	defer mu.Unlock()
	if staged != "ghcr.io/libracoder/kiri-linux:v0.3.1" {
		t.Fatalf("expected upgrade to be staged, got %q", staged)
	}
}

// --- 4. Full Kiri Fleet lifecycle (tokens, approvals, configs, machines wait, clusters scale+upgrade, kubeconfig, users) ---

type fakeFleetServer struct {
	mu          sync.Mutex
	token       string
	caFP        string
	tokens      map[string]fleetclient.JoinTokenSummary
	machines    map[string]fleetclient.KiriMachine
	clusters    map[string]fleetclient.KiriCluster
	kubeconfigs map[string]string
	users       map[string]fleetclient.TeamUserSummary
	seq         int
}

func newFakeFleet(t *testing.T) (*httptest.Server, *fakeFleetServer) {
	t.Helper()
	st := &fakeFleetServer{
		token:       "kfa_admin_secret",
		tokens:      map[string]fleetclient.JoinTokenSummary{},
		machines:    map[string]fleetclient.KiriMachine{},
		clusters:    map[string]fleetclient.KiriCluster{},
		kubeconfigs: map[string]string{},
		users:       map[string]fleetclient.TeamUserSummary{},
	}

	// Pre-register 3 machines: 2 free (auto-approved), 1 pending (for approval test).
	st.machines["km-cp-1"] = fleetclient.KiriMachine{
		ID: "km-cp-1", Hostname: "cp-1", PairingCode: "AAA-111", Arch: "x86_64",
		OSImage: "v0.3.0-alpha.1", ActiveSlot: "A", MeshIP: "10.100.0.10",
		State: "free", Online: true, Labels: map[string]string{"env": "prod", "role": "cp"},
	}
	st.machines["km-wk-1"] = fleetclient.KiriMachine{
		ID: "km-wk-1", Hostname: "wk-1", PairingCode: "BBB-222", Arch: "x86_64",
		OSImage: "v0.3.0-alpha.1", ActiveSlot: "A", MeshIP: "10.100.0.11",
		State: "free", Online: true, Labels: map[string]string{"env": "prod", "role": "worker"},
	}
	st.machines["km-wk-2"] = fleetclient.KiriMachine{
		ID: "km-wk-2", Hostname: "wk-2", PairingCode: "CCC-333", Arch: "x86_64",
		OSImage: "v0.3.0-alpha.1", ActiveSlot: "A", MeshIP: "10.100.0.12",
		State: "pending", Online: true, Labels: map[string]string{"env": "prod", "role": "worker"},
	}

	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+st.token {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()

		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		segs := strings.Split(strings.Trim(path, "/"), "/")
		writeJSON := func(code int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(v)
		}

		switch {
		case r.Method == http.MethodGet && path == "overview":
			writeJSON(200, fleetclient.FleetOverview{
				FleetName:     "prod-fleet",
				ControllerURL: srv.URL,
				CAFingerprint: st.caFP,
				MeshCIDR:      "10.100.0.0/16",
				TotalMachines: int64(len(st.machines)),
				TotalClusters: int64(len(st.clusters)),
				LatestImage:   "v0.3.0-alpha.1",
			})

		case r.Method == http.MethodGet && path == "tokens":
			out := make([]fleetclient.JoinTokenSummary, 0, len(st.tokens))
			for _, tk := range st.tokens {
				out = append(out, tk)
			}
			writeJSON(200, out)

		case r.Method == http.MethodPost && path == "tokens":
			var req fleetclient.CreateTokenRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			st.seq++
			id := fmt.Sprintf("tok_%d", st.seq)
			plain := fmt.Sprintf("kjt_secret_%d", st.seq)
			if req.Labels == nil {
				req.Labels = map[string]string{}
			}
			sum := fleetclient.JoinTokenSummary{
				ID: id, Prefix: plain[:8], Label: req.Label, Labels: req.Labels,
				AutoApprove: req.AutoApprove, MaxUses: req.MaxUses,
				CreatedEpochSecs: 1700000000, ExpiresEpochSecs: 1700000000 + req.TTLSecs,
			}
			st.tokens[id] = sum
			writeJSON(201, fleetclient.CreateTokenResponse{
				Token: plain, Summary: sum, CAFingerprint: st.caFP, ControllerURL: srv.URL,
				KernelCmdline: fmt.Sprintf("kiri.fleet=%s kiri.ca_fp=%s kiri.join=%s", srv.URL, st.caFP, plain),
			})

		case r.Method == http.MethodDelete && len(segs) == 2 && segs[0] == "tokens":
			tk, ok := st.tokens[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			tk.Revoked = true
			st.tokens[segs[1]] = tk
			writeJSON(200, tk)

		case r.Method == http.MethodGet && path == "machines":
			out := make([]fleetclient.KiriMachine, 0, len(st.machines))
			for _, m := range st.machines {
				out = append(out, m)
			}
			writeJSON(200, out)

		case r.Method == http.MethodGet && len(segs) == 2 && segs[0] == "machines":
			m, ok := st.machines[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			writeJSON(200, m)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "machines" && segs[2] == "approve":
			m, ok := st.machines[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			m.State = "free"
			st.machines[segs[1]] = m
			writeJSON(200, m)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "machines" && segs[2] == "revoke":
			m, ok := st.machines[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			m.State = "revoked"
			st.machines[segs[1]] = m
			writeJSON(200, m)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "machines" && segs[2] == "config":
			m, ok := st.machines[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			m.DesiredFleetRev++
			m.AppliedFleetRev = m.DesiredFleetRev
			st.machines[segs[1]] = m
			writeJSON(200, m)

		case r.Method == http.MethodGet && len(segs) == 3 && segs[0] == "machines" && segs[2] == "kiri-config":
			m, ok := st.machines[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			writeJSON(200, fleetclient.ExportKiriConfigResponse{
				MachineID: m.ID, Hostname: m.Hostname, Addr: m.MeshIP + ":7443", MeshIP: m.MeshIP,
				CACertPEM: "CA-PEM", ClientCertPEM: "CLI-CERT", ClientKeyPEM: "CLI-KEY",
				KiriConfigTOML: "[node]\naddr = \"" + m.MeshIP + ":7443\"\n",
			})

		case r.Method == http.MethodGet && path == "clusters":
			out := make([]fleetclient.KiriCluster, 0, len(st.clusters))
			for _, c := range st.clusters {
				out = append(out, c)
			}
			writeJSON(200, out)

		case r.Method == http.MethodPost && path == "clusters":
			var req fleetclient.CreateClusterRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			c := fleetclient.KiriCluster{
				Name: req.Name, ControlPlane: req.ControlPlane, Workers: req.Workers,
				ContainersEnabled: req.ContainersEnabled, K3sEnabled: req.K3sEnabled,
				K3sVersion: req.K3sVersion, RuntimeEngine: req.RuntimeEngine,
				DesiredImage: "v0.3.0-alpha.1", RollbackTimeoutSecs: req.RollbackTimeoutSecs,
				CreatedEpochSecs: 1700000000, HasKubeconfig: true,
			}
			st.clusters[req.Name] = c
			caB64 := base64.StdEncoding.EncodeToString([]byte("FLEET-K8S-CA"))
			st.kubeconfigs[req.Name] = "apiVersion: v1\nclusters:\n- cluster:\n    certificate-authority-data: " + caB64 + "\n    server: https://10.100.0.10:6443\n"
			writeJSON(201, c)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "clusters" && segs[2] == "join":
			c, ok := st.clusters[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			var req fleetclient.JoinClusterRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Role == "control-plane" {
				c.ControlPlane = append(c.ControlPlane, req.MachineID)
			} else {
				c.Workers = append(c.Workers, req.MachineID)
			}
			st.clusters[segs[1]] = c
			writeJSON(200, c)

		case r.Method == http.MethodDelete && len(segs) == 4 && segs[0] == "clusters" && segs[2] == "machines":
			c, ok := st.clusters[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			rem := func(xs []string, id string) []string {
				var out []string
				for _, x := range xs {
					if x != id {
						out = append(out, x)
					}
				}
				return out
			}
			c.ControlPlane = rem(c.ControlPlane, segs[3])
			c.Workers = rem(c.Workers, segs[3])
			st.clusters[segs[1]] = c
			writeJSON(200, c)

		case r.Method == http.MethodPost && len(segs) == 3 && segs[0] == "clusters" && segs[2] == "upgrade":
			c, ok := st.clusters[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			var req fleetclient.UpgradeClusterRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			c.DesiredImage = req.TargetImage
			c.Rollout = &fleetclient.ClusterRollout{
				FromImage: "v0.3.0-alpha.1", TargetImage: req.TargetImage, Status: "running",
			}
			st.clusters[segs[1]] = c
			writeJSON(200, c)

		case r.Method == http.MethodGet && len(segs) == 3 && segs[0] == "clusters" && segs[2] == "kubeconfig":
			kc, ok := st.kubeconfigs[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not ready"}`, 404)
				return
			}
			w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
			_, _ = w.Write([]byte(kc))

		case r.Method == http.MethodDelete && len(segs) == 2 && segs[0] == "clusters":
			delete(st.clusters, segs[1])
			delete(st.kubeconfigs, segs[1])
			writeJSON(200, map[string]string{"deleted": segs[1]})

		case r.Method == http.MethodGet && path == "users":
			out := make([]fleetclient.TeamUserSummary, 0, len(st.users))
			for _, u := range st.users {
				out = append(out, u)
			}
			writeJSON(200, out)

		case r.Method == http.MethodPost && path == "users":
			var req fleetclient.CreateUserRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			st.seq++
			id := fmt.Sprintf("usr_%d", st.seq)
			plain := fmt.Sprintf("kfu_secret_%d", st.seq)
			u := fleetclient.TeamUserSummary{
				ID: id, Name: req.Name, Email: req.Email, Role: req.Role, TokenPrefix: plain[:8],
			}
			st.users[id] = u
			writeJSON(201, fleetclient.CreateUserResponse{Token: plain, User: u})

		case r.Method == http.MethodDelete && len(segs) == 2 && segs[0] == "users":
			u, ok := st.users[segs[1]]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			u.Revoked = true
			st.users[segs[1]] = u
			writeJSON(200, u)

		default:
			http.Error(w, `{"error":"not found"}`, 404)
		}
	}))

	sum := sha256.Sum256(srv.Certificate().Raw)
	st.caFP = hex.EncodeToString(sum[:])
	return srv, st
}

func TestFleetEndToEnd(t *testing.T) {
	srv, st := newFakeFleet(t)
	defer srv.Close()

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
				Config: providerCfg + `
data "kiri_fleet" "this" {}

resource "kiri_fleet_token" "hetzner" {
  label        = "hetzner-prod"
  labels       = { env = "prod", cloud = "hetzner" }
  auto_approve = true
  max_uses     = 5
  ttl_secs     = 3600
}

resource "kiri_fleet_machine_approval" "wk2" {
  machine_id = "km-wk-2"
}

resource "kiri_fleet_machine_config" "cp1" {
  machine_id  = "km-cp-1"
  config_toml = "schema = \"kiri.node/v1\"\nhostname = \"cp-1\"\n"
}

data "kiri_fleet_machines" "cp" {
  labels   = { env = "prod", role = "cp" }
  state    = "free"
  wait_for = 1
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod"
  control_plane  = data.kiri_fleet_machines.cp.ids
  workers        = ["km-wk-1"]
  runtime_engine = "kiri"
  ha_enabled     = true
  depends_on     = [kiri_fleet_machine_approval.wk2]
}

data "kiri_fleet_cluster_kubeconfig" "prod" {
  cluster = kiri_fleet_cluster.prod.name
}

data "kiri_fleet_machine_kiri_config" "cp1" {
  machine_id = "km-cp-1"
}

resource "kiri_fleet_user" "ci" {
  name  = "github-actions"
  email = "ci@runkiri.com"
  role  = "operator"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.kiri_fleet.this", "fleet_name", "prod-fleet"),
					resource.TestCheckResourceAttr("kiri_fleet_token.hetzner", "label", "hetzner-prod"),
					resource.TestCheckResourceAttrSet("kiri_fleet_token.hetzner", "user_data"),
					resource.TestCheckResourceAttrSet("kiri_fleet_token.hetzner", "join_command"),
					resource.TestCheckResourceAttrSet("kiri_fleet_token.hetzner", "cloud_init_join"),
					resource.TestCheckResourceAttr("kiri_fleet_machine_approval.wk2", "state", "free"),
					resource.TestCheckResourceAttr("kiri_fleet_machine_config.cp1", "desired_fleet_rev", "1"),
					resource.TestCheckResourceAttr("kiri_fleet_cluster.prod", "name", "prod"),
					resource.TestCheckResourceAttr("kiri_fleet_cluster.prod", "workers.#", "1"),
					resource.TestCheckResourceAttr("data.kiri_fleet_cluster_kubeconfig.prod", "host", "https://10.100.0.10:6443"),
					resource.TestCheckResourceAttr("data.kiri_fleet_cluster_kubeconfig.prod", "cluster_ca_certificate", "FLEET-K8S-CA"),
					resource.TestCheckResourceAttr("data.kiri_fleet_machine_kiri_config.cp1", "addr", "10.100.0.10:7443"),
					resource.TestCheckResourceAttr("kiri_fleet_user.ci", "role", "operator"),
					resource.TestCheckResourceAttrSet("kiri_fleet_user.ci", "token"),
				),
			},
			{
				// Scale cluster workers up to 2 AND trigger canary OS upgrade!
				Config: providerCfg + `
resource "kiri_fleet_machine_approval" "wk2" {
  machine_id = "km-wk-2"
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod"
  control_plane  = ["km-cp-1"]
  workers        = ["km-wk-1", kiri_fleet_machine_approval.wk2.machine_id]
  runtime_engine = "kiri"
  ha_enabled     = true
  desired_image  = "v0.3.1"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_fleet_cluster.prod", "workers.#", "2"),
					resource.TestCheckResourceAttr("kiri_fleet_cluster.prod", "desired_image", "v0.3.1"),
					resource.TestCheckResourceAttr("kiri_fleet_cluster.prod", "rollout_status", "running"),
				),
			},
			{
				// Scale workers back down to 1 in place!
				Config: providerCfg + `
resource "kiri_fleet_machine_approval" "wk2" {
  machine_id = "km-wk-2"
}

resource "kiri_fleet_cluster" "prod" {
  name           = "prod"
  control_plane  = ["km-cp-1"]
  workers        = ["km-wk-1"]
  runtime_engine = "kiri"
  ha_enabled     = true
  desired_image  = "v0.3.1"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kiri_fleet_cluster.prod", "workers.#", "1"),
				),
			},
			{
				ResourceName:            "kiri_fleet_cluster.prod",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"ha_enabled"},
			},
		},
	})
}

func makePKI(t *testing.T) (caPEM, serverCertPEM, serverKeyPEM, clientCertPEM, clientKeyPEM []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "kiri-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	sign := func(cn string, isServer bool) ([]byte, []byte) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(time.Now().UnixNano()),
			Subject:      pkix.Name{CommonName: cn},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
		}
		if isServer {
			tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
			tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
		} else {
			tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &k.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		kb, err := x509.MarshalECPrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
			pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
	}

	serverCertPEM, serverKeyPEM = sign("kiri-node", true)
	clientCertPEM, clientKeyPEM = sign("admin", false)
	return
}
