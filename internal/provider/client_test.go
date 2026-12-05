package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient(ClientConfig{Endpoint: srv.URL, Token: "ks_test", Version: "1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	c.OrgID = 7
	return c
}

func TestNewClientEndpoints(t *testing.T) {
	for _, ok := range []string{"", "https://edge.example.com", "https://edge.example.com/", "https://edge.example.com/v1", "http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080"} {
		if _, err := NewClient(ClientConfig{Endpoint: ok}); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://edge.example.com", "ftp://x", "edge.example.com", "https://user:pw@edge.example.com", "https://edge.example.com/?x=1"} {
		if _, err := NewClient(ClientConfig{Endpoint: bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	c, _ := NewClient(ClientConfig{})
	if c.base.String() != DefaultEndpoint {
		t.Fatalf("default endpoint %s", c.base)
	}
	c, _ = NewClient(ClientConfig{Endpoint: "https://edge.example.com/v1/"})
	if got := c.base.JoinPath("/v1", "/orgs").String(); got != "https://edge.example.com/v1/orgs" {
		t.Fatalf("path %s", got)
	}
}

func TestNewClientCAFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewClient(ClientConfig{CAFile: filepath.Join(dir, "missing.pem")}); err == nil || !strings.Contains(err.Error(), "can't read ca_file") {
		t.Fatalf("missing file: %v", err)
	}
	junk := filepath.Join(dir, "junk.pem")
	_ = os.WriteFile(junk, []byte("not a certificate"), 0o600)
	if _, err := NewClient(ClientConfig{CAFile: junk}); err == nil || !strings.Contains(err.Error(), "no PEM certificate") {
		t.Fatalf("junk file: %v", err)
	}
}

func TestCallSendsTokenHeadersAndManagedMark(t *testing.T) {
	var got http.Header
	var path string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		got, path = r.Header.Clone(), r.URL.Path
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id": 5, "name": "prod", "join_code": "kdj_x"}`))
	})
	out, err := c.CreateCluster(context.Background(), clusterCreate{Note: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != 5 || out.JoinCode != "kdj_x" || path != "/v1/orgs/7/deck/clusters" {
		t.Fatalf("out %+v path %s", out, path)
	}
	if got.Get("Authorization") != "Bearer ks_test" || got.Get("Kiri-Managed-By") != "terraform" || got.Get("Content-Type") != "application/json" || got.Get("User-Agent") != "terraform-provider-kiri/1.2.3" {
		t.Fatalf("headers %v", got)
	}
	// Reads and removals don't carry the mark.
	_, _ = c.GetCluster(context.Background(), 5)
	if got.Get("Kiri-Managed-By") != "" {
		t.Fatal("GET carried the managed-by mark")
	}
}

func TestRetriesOnlyOn429And5xx(t *testing.T) {
	cases := []struct {
		method string
		codes  []int
		calls  int32
		ok     bool
	}{
		{"GET", []int{429, 503, 200}, 3, true},
		{"GET", []int{500, 502, 504, 200}, 4, true},
		{"GET", []int{404}, 1, false},
		{"GET", []int{401}, 1, false},
		{"GET", []int{409}, 1, false},
		{"PATCH", []int{502, 200}, 2, true},
		{"DELETE", []int{500, 204}, 2, true},
		// A POST is tried again only when Kiri says it didn't carry it out (429, 503): a repeat could make two.
		{"POST", []int{429, 201}, 2, true},
		{"POST", []int{503, 201}, 2, true},
		{"POST", []int{502}, 1, false},
		{"GET", []int{503, 503, 503, 503, 503, 503}, 5, false},
	}
	for _, tc := range cases {
		var n atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			i := int(n.Add(1)) - 1
			code := tc.codes[min(i, len(tc.codes)-1)]
			w.WriteHeader(code)
			if code >= 400 {
				_, _ = w.Write([]byte(`{"error":"nope"}`))
			} else {
				_, _ = w.Write([]byte(`{}`))
			}
		})
		err := c.call(context.Background(), tc.method, "/x", nil, nil, false)
		if (err == nil) != tc.ok || n.Load() != tc.calls {
			t.Errorf("%s %v: err %v after %d calls, want ok=%v after %d", tc.method, tc.codes, err, n.Load(), tc.ok, tc.calls)
		}
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	var waited []time.Duration
	var n atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	c.sleep = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	if err := c.call(context.Background(), "GET", "/x", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if len(waited) != 1 || waited[0] != 7*time.Second {
		t.Fatalf("waited %v", waited)
	}
}

func TestErrorsInPlainWords(t *testing.T) {
	cases := map[int]string{
		401: "Kiri Cloud didn't accept the API token",
		409: "The team already has a cluster by that name (HTTP 409)",
		403: "Only the team's admins and owners connect clusters (HTTP 403)",
	}
	for code, want := range cases {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			switch code {
			case 409:
				_, _ = w.Write([]byte(`{"error":"the team already has a cluster by that name"}`))
			case 403:
				_, _ = w.Write([]byte(`{"error":"only the team's admins and owners connect clusters"}`))
			default:
				_, _ = w.Write([]byte(`{"error":"not signed in"}`))
			}
		})
		err := c.call(context.Background(), "POST", "/x", map[string]any{}, nil, false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v, want %q", code, err, want)
		}
	}
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`<html>gone</html>`))
	})
	err := c.call(context.Background(), "GET", "/x", nil, nil, false)
	if !IsNotFound(err) || strings.Contains(err.Error(), "html") {
		t.Fatalf("404: %v", err)
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("not an APIError: %v", err)
	}
}

func TestUnreachableSaysWhere(t *testing.T) {
	c, _ := NewClient(ClientConfig{Endpoint: "http://127.0.0.1:1"})
	c.retries = 0
	err := c.call(context.Background(), "GET", "/orgs", nil, nil, false)
	if err == nil || !strings.Contains(err.Error(), "couldn't reach Kiri Cloud at http://127.0.0.1:1") {
		t.Fatalf("%v", err)
	}
}

func TestUntrustedCertificateSuggestsCAFile(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	c, _ := NewClient(ClientConfig{Endpoint: srv.URL})
	err := c.call(context.Background(), "GET", "/orgs", nil, nil, false)
	if err == nil || !strings.Contains(err.Error(), "set ca_file") {
		t.Fatalf("%v", err)
	}
}

func TestResolveTeam(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":42,"slug":"acme-platform","name":"Acme Platform","role":"owner","current":true}],"current":42}`))
	})
	ctx := context.Background()
	for _, want := range []string{"", "acme-platform", "Acme-Platform", "42"} {
		team, err := c.ResolveTeam(ctx, want)
		if err != nil || team.ID != 42 || team.Role != "owner" {
			t.Errorf("%q: %+v %v", want, team, err)
		}
	}
	_, err := c.ResolveTeam(ctx, "other-team")
	if err == nil || !strings.Contains(err.Error(), `acts in team "Acme Platform" (acme-platform), not "other-team"`) {
		t.Fatalf("wrong team: %v", err)
	}
	empty := testClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"items":[],"current":0}`)) })
	if _, err := empty.ResolveTeam(ctx, ""); err == nil {
		t.Fatal("no team accepted")
	}
}
