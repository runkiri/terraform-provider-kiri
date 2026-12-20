// Package nodeclient implements the direct mTLS :7443 length-prefixed JSON protocol
// spoken by kiri-initd (PID 1) as defined in kiri-node-proto.
package nodeclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

// MaxFrameBytes matches kiri-node-proto's 4 MiB frame ceiling.
const MaxFrameBytes = 4 * 1024 * 1024

// Config holds connection parameters for a direct kiri-initd mTLS :7443 node endpoint.
type Config struct {
	Endpoint      string
	CACertPEM     string
	ClientCertPEM string
	ClientKeyPEM  string
	CAFile        string
	ClientCert    string
	ClientKey     string
	ServerName    string
	Timeout       time.Duration
}

// Client sends framed mTLS RPC requests to a single Kiri Linux node.
type Client struct {
	endpoint string
	tlsCfg   *tls.Config
	timeout  time.Duration
}

// WorkloadStatus matches kiri-node-proto WorkloadStatus.
type WorkloadStatus struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// HostTelemetry matches kiri-node-proto HostTelemetry.
type HostTelemetry struct {
	KernelVersion    string    `json:"kernel_version"`
	Arch             string    `json:"arch"`
	UptimeSecs       int64     `json:"uptime_secs"`
	LoadAvg          []float64 `json:"load_avg"`
	CPUCores         int64     `json:"cpu_cores"`
	MemTotalKiB      int64     `json:"mem_total_kib"`
	MemAvailableKiB  int64     `json:"mem_available_kib"`
	StateDiskMounted bool      `json:"state_disk_mounted"`
	StateEncrypted   bool      `json:"state_encrypted"`
	TPM2Present      bool      `json:"tpm2_present"`
}

// BootState matches kiri-node-proto BootState.
type BootState struct {
	State             string `json:"state"`
	StagedImage       string `json:"staged_image,omitempty"`
	DeadlineEpochSecs int64  `json:"deadline_epoch_secs,omitempty"`
}

// NodeStatus matches kiri-node-proto NodeStatus.
type NodeStatus struct {
	Hostname            string           `json:"hostname"`
	Image               string           `json:"image"`
	ActiveSlot          string           `json:"active_slot"`
	BootState           BootState        `json:"boot_state"`
	ConfigRevision      int64            `json:"config_revision"`
	SSHEnabled          bool             `json:"ssh_enabled"`
	BreakGlassAvailable bool             `json:"break_glass_available"`
	Telemetry           HostTelemetry    `json:"telemetry"`
	Workloads           []WorkloadStatus `json:"workloads"`
}

// AppliedResult is returned by ApplyConfig.
type AppliedResult struct {
	Revision int64
	DryRun   bool
}

// UpgradeResult is returned by StageUpgrade.
type UpgradeResult struct {
	TargetSlot string
	OCIRef     string
}

// New constructs a direct mTLS node client.
func New(cfg Config) (*Client, error) {
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		return nil, errors.New("node endpoint (host:port, e.g. 10.100.0.10:7443) is required")
	}
	if !strings.Contains(endpoint, ":") {
		endpoint += ":7443"
	}

	caBytes, err := loadPEMOrFile(cfg.CACertPEM, cfg.CAFile, "ca_cert_pem / ca_file")
	if err != nil {
		return nil, err
	}
	certBytes, err := loadPEMOrFile(cfg.ClientCertPEM, cfg.ClientCert, "client_cert_pem / client_cert_file")
	if err != nil {
		return nil, err
	}
	keyBytes, err := loadPEMOrFile(cfg.ClientKeyPEM, cfg.ClientKey, "client_key_pem / client_key_file")
	if err != nil {
		return nil, err
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caBytes) {
		return nil, errors.New("failed to parse node CA certificate PEM")
	}
	cert, err := tls.X509KeyPair(certBytes, keyBytes)
	if err != nil {
		return nil, fmt.Errorf("parse node client certificate/key: %w", err)
	}

	serverName := strings.TrimSpace(cfg.ServerName)
	if serverName == "" {
		if host, _, err := net.SplitHostPort(endpoint); err == nil {
			serverName = host
		}
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	return &Client{
		endpoint: endpoint,
		tlsCfg: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			RootCAs:      pool,
			Certificates: []tls.Certificate{cert},
			ServerName:   serverName,
		},
		timeout: timeout,
	}, nil
}

func loadPEMOrFile(pemStr, filePath, label string) ([]byte, error) {
	if s := strings.TrimSpace(pemStr); s != "" {
		return []byte(s), nil
	}
	if p := strings.TrimSpace(filePath); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read %s (%q): %w", label, p, err)
		}
		return b, nil
	}
	return nil, fmt.Errorf("%s must be provided", label)
}

func (c *Client) roundTrip(ctx context.Context, req any) (json.RawMessage, error) {
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: c.timeout},
		Config:    c.tlsCfg,
	}
	conn, err := dialer.DialContext(ctx, "tcp", c.endpoint)
	if err != nil {
		return nil, fmt.Errorf("dial kiri-initd %s: %w", c.endpoint, err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(c.timeout))
	}

	if err := WriteFrame(conn, req); err != nil {
		return nil, fmt.Errorf("write frame to %s: %w", c.endpoint, err)
	}
	raw, err := ReadFrameRaw(conn)
	if err != nil {
		return nil, fmt.Errorf("read frame from %s: %w", c.endpoint, err)
	}

	var envelope struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decode response envelope from %s: %w", c.endpoint, err)
	}
	if envelope.Kind == "error" {
		return nil, fmt.Errorf("kiri-initd error: %s", envelope.Message)
	}
	return raw, nil
}

// WriteFrame writes a 4-byte big-endian length prefix followed by UTF-8 JSON.
func WriteFrame(w io.Writer, msg any) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if len(payload) > MaxFrameBytes {
		return fmt.Errorf("frame size %d exceeds max %d", len(payload), MaxFrameBytes)
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err = w.Write(payload)
	return err
}

// ReadFrameRaw reads a 4-byte big-endian length-prefixed JSON frame.
func ReadFrameRaw(r io.Reader) (json.RawMessage, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxFrameBytes {
		return nil, fmt.Errorf("frame size %d exceeds max %d", n, MaxFrameBytes)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return json.RawMessage(buf), nil
}

// GetStatus queries live NodeStatus over mTLS :7443.
func (c *Client) GetStatus(ctx context.Context) (*NodeStatus, error) {
	raw, err := c.roundTrip(ctx, map[string]any{"op": "get-status"})
	if err != nil {
		return nil, err
	}
	var out struct {
		Kind string `json:"kind"`
		NodeStatus
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode status response: %w", err)
	}
	if out.Kind != "status" {
		return nil, fmt.Errorf("unexpected response kind %q (expected status)", out.Kind)
	}
	return &out.NodeStatus, nil
}

// GetConfig returns the node's active NodeConfig JSON payload.
func (c *Client) GetConfig(ctx context.Context) (json.RawMessage, error) {
	raw, err := c.roundTrip(ctx, map[string]any{"op": "get-config"})
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	delete(m, "kind")
	return json.Marshal(m)
}

// ApplyConfigJSON sends an ApplyConfig RPC with a JSON-encoded NodeConfig object.
func (c *Client) ApplyConfigJSON(ctx context.Context, desiredJSON json.RawMessage, dryRun bool) (*AppliedResult, error) {
	raw, err := c.roundTrip(ctx, map[string]any{
		"op":      "apply-config",
		"desired": desiredJSON,
		"dry_run": dryRun,
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Kind     string `json:"kind"`
		Revision int64  `json:"revision"`
		DryRun   bool   `json:"dry_run"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode apply-config response: %w", err)
	}
	if out.Kind != "applied" {
		return nil, fmt.Errorf("unexpected response kind %q (expected applied)", out.Kind)
	}
	return &AppliedResult{Revision: out.Revision, DryRun: out.DryRun}, nil
}

// ConfirmTransaction commits an active trial configuration or A/B upgrade.
func (c *Client) ConfirmTransaction(ctx context.Context) (string, error) {
	raw, err := c.roundTrip(ctx, map[string]any{"op": "confirm-transaction"})
	if err != nil {
		return "", err
	}
	var out struct {
		Kind       string `json:"kind"`
		ActiveSlot string `json:"active_slot"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.Kind != "confirmed" {
		return "", fmt.Errorf("unexpected response kind %q (expected confirmed)", out.Kind)
	}
	return out.ActiveSlot, nil
}

// StageUpgrade stages an OCI OS image into the standby A/B slot.
func (c *Client) StageUpgrade(ctx context.Context, ociRef string) (*UpgradeResult, error) {
	raw, err := c.roundTrip(ctx, map[string]any{
		"op":      "stage-upgrade",
		"oci_ref": ociRef,
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Kind       string `json:"kind"`
		TargetSlot string `json:"target_slot"`
		OCIRef     string `json:"oci_ref"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out.Kind != "upgrade-staged" {
		return nil, fmt.Errorf("unexpected response kind %q (expected upgrade-staged)", out.Kind)
	}
	return &UpgradeResult{TargetSlot: out.TargetSlot, OCIRef: out.OCIRef}, nil
}

// GetKubeconfig fetches the node's k3s kubeconfig YAML over mTLS :7443.
func (c *Client) GetKubeconfig(ctx context.Context) (string, error) {
	raw, err := c.roundTrip(ctx, map[string]any{"op": "get-kubeconfig"})
	if err != nil {
		return "", err
	}
	var out struct {
		Kind       string `json:"kind"`
		Kubeconfig string `json:"kubeconfig"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.Kind != "kubeconfig" {
		return "", fmt.Errorf("unexpected response kind %q (expected kubeconfig)", out.Kind)
	}
	return out.Kubeconfig, nil
}
