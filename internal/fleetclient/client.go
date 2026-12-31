// Package fleetclient implements the HTTP/TLS client for the kiri-fleetd /api/v1/* control plane.
package fleetclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config configures a kiri-fleetd API client.
type Config struct {
	Endpoint           string
	Token              string
	CAFingerprint      string
	CAFile             string
	CAPEM              string
	InsecureSkipVerify bool
	UserAgent          string
	HTTPClient         *http.Client
}

// Client talks to a kiri-fleetd server over HTTPS (or local HTTP preview).
type Client struct {
	baseURL   string
	token     string
	userAgent string
	http      *http.Client
}

// APIError is returned when kiri-fleetd responds with a non-2xx status code.
type APIError struct {
	Status  int
	Message string
	Body    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("kiri-fleetd HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("kiri-fleetd HTTP %d: %s", e.Status, e.Body)
}

// IsNotFound reports whether err is a 404 Not Found from kiri-fleetd.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// IsConflict reports whether err is a 409 Conflict from kiri-fleetd.
func IsConflict(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusConflict
}

// IsTransient reports whether err is a retryable transport error or 5xx/429 server error.
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status == http.StatusTooManyRequests || ae.Status >= 500
	}
	return true
}

// New constructs a kiri-fleetd API client with optional SHA-256 CA fingerprint pinning or custom CA.
func New(cfg Config) (*Client, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		return nil, errors.New("fleet_url (or KIRI_FLEET_URL) must be set to use Kiri Fleet resources")
	}
	if _, err := url.ParseRequestURI(endpoint); err != nil {
		return nil, fmt.Errorf("invalid fleet_url %q: %w", endpoint, err)
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, errors.New("fleet_token (or KIRI_FLEET_TOKEN) must be set to use Kiri Fleet resources")
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		tlsCfg, err := buildTLSConfig(cfg)
		if err != nil {
			return nil, err
		}
		httpClient = &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: tlsCfg,
			},
		}
	}

	ua := cfg.UserAgent
	if ua == "" {
		ua = "terraform-provider-kiri"
	}

	return &Client{
		baseURL:   endpoint,
		token:     token,
		userAgent: ua,
		http:      httpClient,
	}, nil
}

func buildTLSConfig(cfg Config) (*tls.Config, error) {
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
	}

	var caPEM []byte
	if strings.TrimSpace(cfg.CAPEM) != "" {
		caPEM = []byte(cfg.CAPEM)
	} else if strings.TrimSpace(cfg.CAFile) != "" {
		b, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read fleet_ca_file %q: %w", cfg.CAFile, err)
		}
		caPEM = b
	}

	if len(caPEM) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("failed to parse fleet CA PEM certificate")
		}
		tlsCfg.RootCAs = pool
	}

	pin := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(cfg.CAFingerprint), ":", ""))
	if pin != "" {
		if len(pin) != 64 {
			return nil, fmt.Errorf("fleet_ca_fingerprint must be 64 hex characters (SHA-256), got %d", len(pin))
		}
		// Self-signed kiri-fleetd CAs are pinned directly by SHA-256 fingerprint of a certificate in the peer chain.
		tlsCfg.InsecureSkipVerify = true
		tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("kiri-fleetd presented no TLS certificates")
			}
			for _, raw := range rawCerts {
				sum := sha256.Sum256(raw)
				if hex.EncodeToString(sum[:]) == pin {
					return nil
				}
			}
			got := sha256.Sum256(rawCerts[0])
			return fmt.Errorf("kiri-fleetd TLS certificate fingerprint mismatch: expected %s, peer leaf is %s", pin, hex.EncodeToString(got[:]))
		}
	} else if cfg.InsecureSkipVerify {
		tlsCfg.InsecureSkipVerify = true
	}

	return tlsCfg, nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, reqBody any) ([]byte, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", c.userAgent)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{
			Status: resp.StatusCode,
			Body:   strings.TrimSpace(string(data)),
		}
		var errPayload struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &errPayload) == nil {
			if errPayload.Error != "" {
				apiErr.Message = errPayload.Error
			} else if errPayload.Message != "" {
				apiErr.Message = errPayload.Message
			}
		}
		return nil, apiErr
	}
	return data, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody, out any) error {
	data, err := c.doRaw(ctx, method, path, reqBody)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s %s response (%d bytes): %w", method, path, len(data), err)
	}
	return nil
}

// --- Wire Types matching kiri-node-proto/src/fleet.rs ---

type FleetOverview struct {
	FleetName          string `json:"fleet_name"`
	ControllerURL      string `json:"controller_url"`
	CAFingerprint      string `json:"ca_fingerprint"`
	MeshCIDR           string `json:"mesh_cidr"`
	TotalMachines      int64  `json:"total_machines"`
	PendingMachines    int64  `json:"pending_machines"`
	FreeMachines       int64  `json:"free_machines"`
	ClusterMachines    int64  `json:"cluster_machines"`
	RolledBackMachines int64  `json:"rolled_back_machines"`
	OfflineMachines    int64  `json:"offline_machines"`
	TotalClusters      int64  `json:"total_clusters"`
	ActiveRollouts     int64  `json:"active_rollouts"`
	PausedRollouts     int64  `json:"paused_rollouts"`
	LatestImage        string `json:"latest_image"`
}

type JoinTokenSummary struct {
	ID               string            `json:"id"`
	Prefix           string            `json:"prefix"`
	Label            string            `json:"label"`
	Labels           map[string]string `json:"labels"`
	AutoApprove      bool              `json:"auto_approve"`
	MaxUses          int64             `json:"max_uses"`
	UsedCount        int64             `json:"used_count"`
	CreatedEpochSecs int64             `json:"created_epoch_secs"`
	ExpiresEpochSecs int64             `json:"expires_epoch_secs"`
	Revoked          bool              `json:"revoked"`
}

type CreateTokenRequest struct {
	Label       string            `json:"label"`
	Labels      map[string]string `json:"labels,omitempty"`
	TTLSecs     int64             `json:"ttl_secs,omitempty"`
	MaxUses     int64             `json:"max_uses,omitempty"`
	AutoApprove bool              `json:"auto_approve"`
}

type CreateTokenResponse struct {
	Token         string           `json:"token"`
	Summary       JoinTokenSummary `json:"summary"`
	CAFingerprint string           `json:"ca_fingerprint"`
	ControllerURL string           `json:"controller_url"`
	KernelCmdline string           `json:"kernel_cmdline"`
}

type KiriMachine struct {
	ID                string            `json:"id"`
	Hostname          string            `json:"hostname"`
	PairingCode       string            `json:"pairing_code"`
	Arch              string            `json:"arch"`
	KernelVersion     string            `json:"kernel_version"`
	OSImage           string            `json:"os_image"`
	ActiveSlot        string            `json:"active_slot"`
	StandbyImage      *string           `json:"standby_image"`
	CPUCores          int64             `json:"cpu_cores"`
	MemTotalKiB       int64             `json:"mem_total_kib"`
	MemAvailableKiB   int64             `json:"mem_available_kib"`
	LanIP             *string           `json:"lan_ip"`
	MeshIP            string            `json:"mesh_ip"`
	Endpoint          *string           `json:"endpoint"`
	WGPublicKey       string            `json:"wg_public_key"`
	WGListenPort      int64             `json:"wg_listen_port"`
	Labels            map[string]string `json:"labels"`
	State             string            `json:"state"`
	Cluster           *string           `json:"cluster"`
	Role              *string           `json:"role"`
	ConfigRevision    int64             `json:"config_revision"`
	AppliedFleetRev   int64             `json:"applied_fleet_rev"`
	DesiredFleetRev   int64             `json:"desired_fleet_rev"`
	LastSeenEpochSecs int64             `json:"last_seen_epoch_secs"`
	Online            bool              `json:"online"`
}

type PushMachineConfigRequest struct {
	ConfigTOML string `json:"config_toml"`
}

type ExportKiriConfigResponse struct {
	MachineID      string `json:"machine_id"`
	Hostname       string `json:"hostname"`
	Addr           string `json:"addr"`
	MeshIP         string `json:"mesh_ip"`
	CACertPEM      string `json:"ca_cert_pem"`
	ClientCertPEM  string `json:"client_cert_pem"`
	ClientKeyPEM   string `json:"client_key_pem"`
	KiriConfigTOML string `json:"kiri_config_toml"`
}

type RolloutNodeProgress struct {
	MachineID string `json:"machine_id"`
	Hostname  string `json:"hostname"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
}

type ClusterRollout struct {
	FromImage        string                `json:"from_image"`
	TargetImage      string                `json:"target_image"`
	StartedBy        string                `json:"started_by"`
	StartedEpochSecs int64                 `json:"started_epoch_secs"`
	Status           string                `json:"status"`
	PauseReason      *string               `json:"pause_reason"`
	Nodes            []RolloutNodeProgress `json:"nodes"`
}

type KiriCluster struct {
	Name                string          `json:"name"`
	ControlPlane        []string        `json:"control_plane"`
	Workers             []string        `json:"workers"`
	ContainersEnabled   bool            `json:"containers_enabled"`
	K3sEnabled          bool            `json:"k3s_enabled"`
	K3sVersion          string          `json:"k3s_version"`
	RuntimeEngine       *string         `json:"runtime_engine"`
	DesiredImage        string          `json:"desired_image"`
	RollbackTimeoutSecs int64           `json:"rollback_timeout_secs"`
	CreatedEpochSecs    int64           `json:"created_epoch_secs"`
	HasKubeconfig       bool            `json:"has_kubeconfig"`
	Rollout             *ClusterRollout `json:"rollout"`
}

type CreateClusterRequest struct {
	Name                string   `json:"name"`
	ControlPlane        []string `json:"control_plane"`
	Workers             []string `json:"workers"`
	ContainersEnabled   bool     `json:"containers_enabled"`
	K3sEnabled          bool     `json:"k3s_enabled"`
	K3sVersion          string   `json:"k3s_version,omitempty"`
	RollbackTimeoutSecs int64    `json:"rollback_timeout_secs,omitempty"`
	RuntimeEngine       *string  `json:"runtime_engine,omitempty"`
	HAEnabled           bool     `json:"ha_enabled"`
}

type JoinClusterRequest struct {
	MachineID string `json:"machine_id"`
	Role      string `json:"role"`
}

type UpgradeClusterRequest struct {
	TargetImage string  `json:"target_image"`
	StartedBy   *string `json:"started_by,omitempty"`
}

type TeamUserSummary struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Email            string `json:"email"`
	Role             string `json:"role"`
	TokenPrefix      string `json:"token_prefix"`
	CreatedEpochSecs int64  `json:"created_epoch_secs"`
	Revoked          bool   `json:"revoked"`
}

type CreateUserRequest struct {
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	Role  string `json:"role"`
}

type CreateUserResponse struct {
	Token string          `json:"token"`
	User  TeamUserSummary `json:"user"`
}

// --- API Methods ---

func (c *Client) Overview(ctx context.Context) (*FleetOverview, error) {
	var out FleetOverview
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/overview", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListTokens(ctx context.Context) ([]JoinTokenSummary, error) {
	var out []JoinTokenSummary
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/tokens", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) CreateToken(ctx context.Context, req CreateTokenRequest) (*CreateTokenResponse, error) {
	var out CreateTokenResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/tokens", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RevokeToken(ctx context.Context, id string) (*JoinTokenSummary, error) {
	var out JoinTokenSummary
	if err := c.doJSON(ctx, http.MethodDelete, "/api/v1/tokens/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListMachines(ctx context.Context) ([]KiriMachine, error) {
	var out []KiriMachine
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/machines", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetMachine(ctx context.Context, id string) (*KiriMachine, error) {
	var out KiriMachine
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/machines/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApproveMachine(ctx context.Context, id string) (*KiriMachine, error) {
	var out KiriMachine
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/machines/"+url.PathEscape(id)+"/approve", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RevokeMachine(ctx context.Context, id string) (*KiriMachine, error) {
	var out KiriMachine
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/machines/"+url.PathEscape(id)+"/revoke", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PushMachineConfig(ctx context.Context, id, configTOML string) (*KiriMachine, error) {
	var out KiriMachine
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/machines/"+url.PathEscape(id)+"/config", PushMachineConfigRequest{
		ConfigTOML: configTOML,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ExportKiriConfig(ctx context.Context, id string) (*ExportKiriConfigResponse, error) {
	var out ExportKiriConfigResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/machines/"+url.PathEscape(id)+"/kiri-config", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListClusters(ctx context.Context) ([]KiriCluster, error) {
	var out []KiriCluster
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/clusters", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetCluster(ctx context.Context, name string) (*KiriCluster, error) {
	clusters, err := c.ListClusters(ctx)
	if err != nil {
		return nil, err
	}
	for i := range clusters {
		if clusters[i].Name == name {
			return &clusters[i], nil
		}
	}
	return nil, &APIError{Status: http.StatusNotFound, Message: fmt.Sprintf("cluster %q not found", name)}
}

func (c *Client) CreateCluster(ctx context.Context, req CreateClusterRequest) (*KiriCluster, error) {
	var out KiriCluster
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/clusters", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteCluster(ctx context.Context, name string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/v1/clusters/"+url.PathEscape(name), nil, nil)
}

func (c *Client) JoinCluster(ctx context.Context, name string, req JoinClusterRequest) (*KiriCluster, error) {
	var out KiriCluster
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/clusters/"+url.PathEscape(name)+"/join", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RemoveFromCluster(ctx context.Context, name, machineID string) (*KiriCluster, error) {
	var out KiriCluster
	path := "/api/v1/clusters/" + url.PathEscape(name) + "/machines/" + url.PathEscape(machineID)
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpgradeCluster(ctx context.Context, name string, req UpgradeClusterRequest) (*KiriCluster, error) {
	var out KiriCluster
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/clusters/"+url.PathEscape(name)+"/upgrade", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetClusterKubeconfig(ctx context.Context, name string) (string, error) {
	raw, err := c.doRaw(ctx, http.MethodGet, "/api/v1/clusters/"+url.PathEscape(name)+"/kubeconfig", nil)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (c *Client) ListUsers(ctx context.Context) ([]TeamUserSummary, error) {
	var out []TeamUserSummary
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/users", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) (*CreateUserResponse, error) {
	var out CreateUserResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/users", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RevokeUser(ctx context.Context, id string) (*TeamUserSummary, error) {
	var out TeamUserSummary
	if err := c.doJSON(ctx, http.MethodDelete, "/api/v1/users/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ParsedKubeconfig holds connection fields extracted from a standard k3s/Kubernetes YAML kubeconfig.
type ParsedKubeconfig struct {
	Host                 string
	ClusterCACertificate string
	ClientCertificate    string
	ClientKey            string
}

// ParseKubeconfig extracts server URL and base64-decoded PEM credentials from a kubeconfig YAML document.
func ParseKubeconfig(raw string) ParsedKubeconfig {
	var out ParsedKubeconfig
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "server:") && out.Host == "":
			out.Host = trimYAMLValue(strings.TrimPrefix(trimmed, "server:"))
		case strings.HasPrefix(trimmed, "certificate-authority-data:") && out.ClusterCACertificate == "":
			out.ClusterCACertificate = decodeBase64Field(strings.TrimPrefix(trimmed, "certificate-authority-data:"))
		case strings.HasPrefix(trimmed, "client-certificate-data:") && out.ClientCertificate == "":
			out.ClientCertificate = decodeBase64Field(strings.TrimPrefix(trimmed, "client-certificate-data:"))
		case strings.HasPrefix(trimmed, "client-key-data:") && out.ClientKey == "":
			out.ClientKey = decodeBase64Field(strings.TrimPrefix(trimmed, "client-key-data:"))
		}
	}
	return out
}

func trimYAMLValue(s string) string {
	v := strings.TrimSpace(s)
	v = strings.Trim(v, `"'`)
	return v
}

func decodeBase64Field(s string) string {
	v := trimYAMLValue(s)
	if v == "" {
		return ""
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return ""
	}
	return string(b)
}
