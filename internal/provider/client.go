package provider

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultEndpoint is Kiri Cloud's API, the same address the Kiri CLI uses.
const DefaultEndpoint = "https://edge.runkiri.com"

// managedByHeader marks what the provider makes as kept in a Terraform file. Kiri Cloud stores it on the record and
// the dashboard shows the record read-only with "Managed by Terraform".
const managedByHeader = "Kiri-Managed-By"

const maxResponse = 4 << 20

// Client talks to the Kiri Cloud API with a team API token.
type Client struct {
	base      *url.URL
	token     string
	http      *http.Client
	userAgent string
	// OrgID is the team every call acts in, resolved from the token at configure time.
	OrgID int64
	// retries is how many times a call is tried again after 429 or a server error; backoff is the first wait.
	retries int
	backoff time.Duration
	sleep   func(context.Context, time.Duration) error
}

// ClientConfig is what the provider block (or its environment variables) says.
type ClientConfig struct {
	Endpoint string
	Token    string
	CAFile   string
	Version  string
}

// NewClient checks the endpoint and builds the HTTP client. Plain HTTP is allowed only to this computer, so a token
// never crosses a network unencrypted.
func NewClient(cfg ClientConfig) (*Client, error) {
	raw := strings.TrimSpace(cfg.Endpoint)
	if raw == "" {
		raw = DefaultEndpoint
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("endpoint %q isn't an address such as %s", raw, DefaultEndpoint)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("endpoint %q has a user name, query or fragment; give only the scheme, host and port", raw)
	}
	if u.Scheme == "http" && !loopback(u.Hostname()) {
		return nil, fmt.Errorf("endpoint %q uses plain HTTP to another computer; use https so the API token isn't sent unencrypted", raw)
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1")
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("can't read ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ca_file %s has no PEM certificate in it", cfg.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsCfg
	version := cfg.Version
	if version == "" {
		version = "dev"
	}
	return &Client{
		base:      u,
		token:     cfg.Token,
		http:      &http.Client{Transport: transport, Timeout: 60 * time.Second},
		userAgent: "terraform-provider-kiri/" + version,
		retries:   4,
		backoff:   time.Second,
		sleep:     sleepCtx,
	}, nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// APIError is a refusal from Kiri Cloud, with the sentence it gave.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "Kiri Cloud didn't accept the API token (it may be revoked or mistyped). Make a team API token on the dashboard and set it as token or KIRI_TOKEN"
	case http.StatusTooManyRequests:
		return "Kiri Cloud asked the provider to slow down, and it still refused after waiting: " + e.Message
	}
	if e.Message == "" {
		return fmt.Sprintf("Kiri Cloud answered HTTP %d", e.Status)
	}
	return fmt.Sprintf("%s (HTTP %d)", upperFirst(e.Message), e.Status)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// IsNotFound is true for a 404: the record isn't in the team any more.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// retryable says whether a status is worth trying again. 429 and 503 mean the call wasn't carried out, so any call
// is tried again; other server errors only for calls that are safe to repeat (a repeated POST could make two).
func retryable(method string, status int) bool {
	switch {
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable:
		return true
	case status >= 500:
		return method != http.MethodPost
	}
	return false
}

// call is one API call: path is under /v1 (for example "/orgs/12/deck/clusters"). managed adds the
// Kiri-Managed-By header. out, when not nil, receives the JSON answer.
func (c *Client) call(ctx context.Context, method, path string, body, out any, managed bool) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	target := c.base.JoinPath("/v1", path)
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if managed {
			req.Header.Set(managedByHeader, "terraform")
		}
		res, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return reachError(c.base, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(res.Body, maxResponse))
		_ = res.Body.Close()
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			if readErr != nil {
				return fmt.Errorf("couldn't read Kiri Cloud's answer: %w", readErr)
			}
			if out != nil && len(bytes.TrimSpace(data)) > 0 {
				if err := json.Unmarshal(data, out); err != nil {
					return fmt.Errorf("couldn't read Kiri Cloud's answer to %s %s: %w", method, path, err)
				}
			}
			return nil
		}
		apiErr := &APIError{Status: res.StatusCode, Message: errorMessage(data)}
		if attempt >= c.retries || !retryable(method, res.StatusCode) {
			return apiErr
		}
		wait := c.backoff << attempt
		if ra := retryAfter(res.Header.Get("Retry-After")); ra > 0 {
			wait = ra
		}
		if wait > 30*time.Second {
			wait = 30 * time.Second
		}
		if err := c.sleep(ctx, wait); err != nil {
			return apiErr
		}
	}
}

func errorMessage(data []byte) string {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &e) == nil {
		if e.Error != "" {
			return e.Error
		}
		if e.Message != "" {
			return e.Message
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 200 || strings.HasPrefix(s, "<") {
		return ""
	}
	return s
}

func retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

// reachError says in plain words why Kiri Cloud couldn't be reached.
func reachError(base *url.URL, err error) error {
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	switch {
	case errors.As(err, &unknownAuthority):
		return fmt.Errorf("couldn't check the certificate of %s: it isn't signed by an authority this computer trusts. For a Kiri Cloud with its own certificate authority, set ca_file", base.Host)
	case errors.As(err, &hostname):
		return fmt.Errorf("the certificate of %s is for another name: %v", base.Host, err)
	}
	return fmt.Errorf("couldn't reach Kiri Cloud at %s: %v", base.String(), err)
}

// orgPath is a path under the provider's team: /orgs/{org}/deck + suffix.
func (c *Client) deckPath(suffix string) string {
	return fmt.Sprintf("/orgs/%d/deck%s", c.OrgID, suffix)
}

// Team is one team the token can act in (GET /v1/orgs).
type Team struct {
	ID      int64  `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Current *bool  `json:"current"`
}

// ResolveTeam finds the team the token acts in and checks it is the one asked for (by slug or id). An API token acts
// in one team, the one it was made in; "" takes that team.
func (c *Client) ResolveTeam(ctx context.Context, want string) (Team, error) {
	var list struct {
		Items   []Team `json:"items"`
		Current int64  `json:"current"`
	}
	if err := c.call(ctx, http.MethodGet, "/orgs", nil, &list, false); err != nil {
		return Team{}, err
	}
	want = strings.TrimSpace(want)
	var current *Team
	for i := range list.Items {
		t := &list.Items[i]
		if want != "" && (strings.EqualFold(t.Slug, want) || strconv.FormatInt(t.ID, 10) == want) {
			return *t, nil
		}
		if t.ID == list.Current {
			current = t
		}
	}
	if want == "" {
		if current != nil {
			return *current, nil
		}
		return Team{}, errors.New("the API token isn't acting in any team: make a team API token on the dashboard")
	}
	if current != nil {
		return Team{}, fmt.Errorf("this API token acts in team %q (%s), not %q. An API token works in the team it was made in: make one in %q, or set team to %q", current.Name, current.Slug, want, want, current.Slug)
	}
	return Team{}, fmt.Errorf("the API token can't act in team %q", want)
}
