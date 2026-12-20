package userdata

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestRenderFormats(t *testing.T) {
	r := Render(Params{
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
}

func TestArtifacts(t *testing.T) {
	arm := Artifacts("v0.3.0-alpha.1", "arm64")
	if arm.Arch != "aarch64" {
		t.Fatalf("expected aarch64, got %s", arm.Arch)
	}
	if !strings.HasSuffix(arm.CloudRawGzURL, "/v0.3.0-alpha.1/kiri-linux-v0.3.0-alpha.1-aarch64-cloud.raw.gz") {
		t.Fatalf("unexpected cloud url: %s", arm.CloudRawGzURL)
	}
	if !strings.HasSuffix(arm.ISOURL, "/v0.3.0-alpha.1/kiri-linux-v0.3.0-alpha.1-aarch64.iso") {
		t.Fatalf("unexpected iso url: %s", arm.ISOURL)
	}

	def := Artifacts("", "amd64")
	if def.Version != DefaultReleaseVersion || def.Arch != "x86_64" {
		t.Fatalf("unexpected defaults: %+v", def)
	}
}
