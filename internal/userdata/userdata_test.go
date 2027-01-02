package userdata

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestRenderFormats(t *testing.T) {
	r := Render(Params{
		Version:       "0.4.0-alpha.4", // leading "v" should be normalized automatically
		FleetURL:      "https://fleet.example.com:8443",
		CAFingerprint: strings.Repeat("a", 64),
		JoinToken:     "kjt_secret123",
		Hostname:      "kiri-cp-1",
		Endpoint:      "1.2.3.4:51820",
		MeshPort:      51820,
		LanIface:      "eth1",
		LanIP:         "10.0.0.10/24",
		Labels:        map[string]string{"role": "cp", "env": "prod"},
	})

	for _, want := range []string{
		"kiri.fleet=https://fleet.example.com:8443",
		"kiri.ca_fp=" + strings.Repeat("a", 64),
		"kiri.join=kjt_secret123",
		"kiri.hostname=kiri-cp-1",
		"kiri.endpoint=1.2.3.4:51820",
		"kiri.mesh_port=51820",
		"kiri.lan_iface=eth1",
		"kiri.lan_ip=10.0.0.10/24",
		"kiri.labels=env=prod,role=cp",
	} {
		if !strings.Contains(r.KV, want) {
			t.Fatalf("KV missing %q:\n%s", want, r.KV)
		}
	}

	if !strings.Contains(r.TOML, "[fleet]\n") || !strings.Contains(r.TOML, `controller = "https://fleet.example.com:8443"`) {
		t.Fatalf("unexpected TOML:\n%s", r.TOML)
	}

	decoded, err := base64.StdEncoding.DecodeString(r.Base64)
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	if string(decoded) != r.KV {
		t.Fatalf("base64 roundtrip mismatch: got %q want %q", string(decoded), r.KV)
	}

	for _, want := range []string{
		"tmp=$(mktemp) && trap 'rm -f \"$tmp\"' EXIT && curl -fsSL 'https://raw.githubusercontent.com/libracoder/kiri-linux/v0.4.0-alpha.4/scripts/install.sh' -o \"$tmp\" && sudo sh \"$tmp\" join",
		"--version 'v0.4.0-alpha.4'",
		"--fleet 'https://fleet.example.com:8443'",
		"--ca-fp '" + strings.Repeat("a", 64) + "'",
		"--join 'kjt_secret123'",
		"--hostname 'kiri-cp-1'",
		"--mesh-port 51820",
		"--labels 'env=prod,role=cp'",
	} {
		if !strings.Contains(r.JoinCommand, want) {
			t.Fatalf("JoinCommand missing %q:\n%s", want, r.JoinCommand)
		}
	}

	if !strings.HasPrefix(r.CloudInitJoin, "#cloud-config\n") || !strings.Contains(r.CloudInitJoin, `["sh", "-eu", "-c", `) {
		t.Fatalf("unexpected CloudInitJoin:\n%s", r.CloudInitJoin)
	}
}

func TestRenderShellQuotingAndControlCharSafety(t *testing.T) {
	r := Render(Params{
		FleetURL:      "https://fleet.example.com:8443",
		CAFingerprint: strings.Repeat("b", 64),
		JoinToken:     "kjt_tok",
		Hostname:      "node'$(id)\nkiri.fleet=evil",
		Labels:        map[string]string{"note": "a'b\"c"},
	})
	if strings.Contains(r.KV, "\nkiri.fleet=evil") {
		t.Fatalf("control chars injected extra line into KV:\n%s", r.KV)
	}
	if !strings.Contains(r.JoinCommand, `'node'\''$(id)kiri.fleet=evil'`) {
		t.Fatalf("expected single-quote escaping in JoinCommand, got: %s", r.JoinCommand)
	}
	if !strings.Contains(r.CloudInitJoin, `\"c`) {
		t.Fatalf("expected JSON/YAML-safe double-quote escaping in CloudInitJoin, got: %s", r.CloudInitJoin)
	}
}

func TestArtifacts(t *testing.T) {
	arm := Artifacts("0.4.0-alpha.4", "arm64")
	if arm.Version != "v0.4.0-alpha.4" || arm.Arch != "aarch64" {
		t.Fatalf("expected v0.4.0-alpha.4 / aarch64, got %+v", arm)
	}
	if !strings.HasSuffix(arm.CloudRawGzURL, "/v0.4.0-alpha.4/kiri-linux-v0.4.0-alpha.4-aarch64-cloud.raw.gz") {
		t.Fatalf("unexpected cloud url: %s", arm.CloudRawGzURL)
	}
	if !strings.HasSuffix(arm.ISOURL, "/v0.4.0-alpha.4/kiri-linux-v0.4.0-alpha.4-aarch64.iso") {
		t.Fatalf("unexpected iso url: %s", arm.ISOURL)
	}
	if !strings.HasSuffix(arm.BundleURL, "/v0.4.0-alpha.4/kiri-linux-v0.4.0-alpha.4-aarch64-bundle.tar.gz") {
		t.Fatalf("unexpected bundle url: %s", arm.BundleURL)
	}
	if !strings.HasSuffix(arm.ManifestURL, "/v0.4.0-alpha.4/kiri-linux-v0.4.0-alpha.4-aarch64-manifest.json") {
		t.Fatalf("unexpected manifest url: %s", arm.ManifestURL)
	}
	if arm.InstallScriptURL != "https://raw.githubusercontent.com/libracoder/kiri-linux/v0.4.0-alpha.4/scripts/install.sh" {
		t.Fatalf("unexpected install script url: %s", arm.InstallScriptURL)
	}

	def := Artifacts("", "amd64")
	if def.Version != DefaultReleaseVersion || def.Arch != "x86_64" {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	if def.Version != "v0.4.0-alpha.4" {
		t.Fatalf("expected default version v0.4.0-alpha.4, got %s", def.Version)
	}
}
