package nodeclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"
)

func generateTestPKI(t *testing.T) (caPEM, serverCertPEM, serverKeyPEM, clientCertPEM, clientKeyPEM []byte) {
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

func TestDirectMTLSProtocol(t *testing.T) {
	caPEM, srvCertPEM, srvKeyPEM, cliCertPEM, cliKeyPEM := generateTestPKI(t)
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

	go func() {
		var rev int64 = 1
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				raw, err := ReadFrameRaw(c)
				if err != nil {
					return
				}
				var req struct {
					Op     string `json:"op"`
					OCIRef string `json:"oci_ref"`
				}
				_ = json.Unmarshal(raw, &req)
				switch req.Op {
				case "get-status":
					_ = WriteFrame(c, map[string]any{
						"kind":            "status",
						"hostname":        "node-1",
						"image":           "v0.3.0-alpha.1",
						"active_slot":     "A",
						"boot_state":      map[string]any{"state": "committed"},
						"config_revision": rev,
						"telemetry":       map[string]any{"kernel_version": "6.12.0", "arch": "aarch64", "cpu_cores": 4, "mem_total_kib": 4194304},
					})
				case "apply-config":
					rev++
					_ = WriteFrame(c, map[string]any{"kind": "applied", "revision": rev, "dry_run": false})
				case "confirm-transaction":
					_ = WriteFrame(c, map[string]any{"kind": "confirmed", "active_slot": "A"})
				case "stage-upgrade":
					_ = WriteFrame(c, map[string]any{"kind": "upgrade-staged", "target_slot": "B", "oci_ref": req.OCIRef})
				case "get-kubeconfig":
					_ = WriteFrame(c, map[string]any{"kind": "kubeconfig", "kubeconfig": "apiVersion: v1\nclusters:\n- cluster:\n    server: https://127.0.0.1:6443\n"})
				}
			}(conn)
		}
	}()

	cli, err := New(Config{
		Endpoint:      ln.Addr().String(),
		CACertPEM:     string(caPEM),
		ClientCertPEM: string(cliCertPEM),
		ClientKeyPEM:  string(cliKeyPEM),
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	st, err := cli.GetStatus(ctx)
	if err != nil || st.Hostname != "node-1" || st.ActiveSlot != "A" {
		t.Fatalf("unexpected status: %+v err=%v", st, err)
	}
	ap, err := cli.ApplyConfigJSON(ctx, json.RawMessage(`{"api_version":"kiri.node/v1","hostname":"node-1"}`), false)
	if err != nil || ap.Revision != 2 {
		t.Fatalf("unexpected apply: %+v err=%v", ap, err)
	}
	slot, err := cli.ConfirmTransaction(ctx)
	if err != nil || slot != "A" {
		t.Fatalf("unexpected confirm: %q err=%v", slot, err)
	}
	up, err := cli.StageUpgrade(ctx, "ghcr.io/libracoder/kiri-linux:v0.3.0")
	if err != nil || up.TargetSlot != "B" {
		t.Fatalf("unexpected upgrade: %+v err=%v", up, err)
	}
	kc, err := cli.GetKubeconfig(ctx)
	if err != nil || kc == "" {
		t.Fatalf("unexpected kubeconfig: %q err=%v", kc, err)
	}
}
