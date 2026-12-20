package fleetclient

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCAFingerprintPinning(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"fleet_name":"demo","controller_url":"https://127.0.0.1:8443","ca_fingerprint":"abc","mesh_cidr":"10.100.0.0/16","latest_image":"v0.3.0-alpha.1"}`))
	}))
	defer srv.Close()

	cert := srv.Certificate()
	sum := sha256.Sum256(cert.Raw)
	goodPin := hex.EncodeToString(sum[:])

	cli, err := New(Config{
		Endpoint:      srv.URL,
		Token:         "test-token",
		CAFingerprint: goodPin,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	ov, err := cli.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview with valid pin failed: %v", err)
	}
	if ov.FleetName != "demo" {
		t.Fatalf("unexpected fleet name: %s", ov.FleetName)
	}

	badCli, err := New(Config{
		Endpoint:      srv.URL,
		Token:         "test-token",
		CAFingerprint: strings.Repeat("0", 64),
	})
	if err != nil {
		t.Fatalf("new bad client: %v", err)
	}
	if _, err := badCli.Overview(context.Background()); err == nil || !strings.Contains(err.Error(), "fingerprint mismatch") {
		t.Fatalf("expected fingerprint mismatch error, got: %v", err)
	}
}

func TestParseKubeconfig(t *testing.T) {
	ca := base64.StdEncoding.EncodeToString([]byte("CA-PEM"))
	cert := base64.StdEncoding.EncodeToString([]byte("CERT-PEM"))
	key := base64.StdEncoding.EncodeToString([]byte("KEY-PEM"))
	raw := "apiVersion: v1\nclusters:\n- cluster:\n    certificate-authority-data: " + ca + "\n    server: https://10.100.0.10:6443\nusers:\n- user:\n    client-certificate-data: " + cert + "\n    client-key-data: " + key + "\n"

	p := ParseKubeconfig(raw)
	if p.Host != "https://10.100.0.10:6443" {
		t.Fatalf("host: %q", p.Host)
	}
	if p.ClusterCACertificate != "CA-PEM" || p.ClientCertificate != "CERT-PEM" || p.ClientKey != "KEY-PEM" {
		t.Fatalf("unexpected parsed certs: %+v", p)
	}
}
