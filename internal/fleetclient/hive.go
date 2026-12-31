// Package fleetclient implements Kiri Hive wire types and HTTP client methods for kiri-fleetd.
package fleetclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// --- Wire Types matching kiri-hive-proto, kiri-hive-core, kiri-hive-compose, and kiri-fleetd/src/hive.rs ---

type HiveComposeInput struct {
	ComposeYAML string            `json:"compose_yaml,omitempty"`
	HiveName    string            `json:"hive_name,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Profiles    []string          `json:"profiles,omitempty"`
	Spec        json.RawMessage   `json:"spec,omitempty"`
}

type HiveDeployRequest struct {
	ComposeYAML      string            `json:"compose_yaml,omitempty"`
	HiveName         string            `json:"hive_name,omitempty"`
	Env              map[string]string `json:"env,omitempty"`
	Profiles         []string          `json:"profiles,omitempty"`
	Spec             json.RawMessage   `json:"spec,omitempty"`
	ExpectedRevision *int64            `json:"expected_revision,omitempty"`
	IdempotencyKey   string            `json:"idempotency_key,omitempty"`
}

type HiveRecord struct {
	Name                     string                     `json:"name"`
	ActiveRevision           int64                      `json:"active_revision"`
	PreviousRevision         *int64                     `json:"previous_revision"`
	RollingRevision          *int64                     `json:"rolling_revision"`
	Status                   string                     `json:"status"`
	PendingRouteGeneration   *int64                     `json:"pending_route_generation"`
	MonitoringUntilMs        *int64                     `json:"monitoring_until_ms"`
	RolloutStartedAtMs       *int64                     `json:"rollout_started_at_ms"`
	Revisions                map[string]json.RawMessage `json:"revisions"`
	ServiceReplicaOverrides  map[string]int64           `json:"service_replica_overrides"`
	PreviousReplicaOverrides map[string]int64           `json:"previous_replica_overrides"`
	RollingReplicaOverrides  map[string]int64           `json:"rolling_replica_overrides"`
}

// LatestRevision returns the highest revision allocated for this hive, matching Rust HiveRecord::latest_revision.
func (r HiveRecord) LatestRevision() int64 {
	latest := r.ActiveRevision
	if r.RollingRevision != nil && *r.RollingRevision > latest {
		latest = *r.RollingRevision
	}
	for k := range r.Revisions {
		if n, err := strconv.ParseInt(k, 10, 64); err == nil && n > latest {
			latest = n
		}
	}
	return latest
}

type HiveTaskRecord struct {
	TaskID           string   `json:"task_id"`
	AttemptID        string   `json:"attempt_id"`
	Hive             string   `json:"hive"`
	Service          string   `json:"service"`
	Revision         int64    `json:"revision"`
	MachineID        string   `json:"machine_id"`
	Generation       int64    `json:"generation"`
	CPUMillicores    int64    `json:"cpu_millicores"`
	MemoryMiB        int64    `json:"memory_mib"`
	GPUPhysicalIDs   []string `json:"gpu_physical_ids"`
	GPUCDIIDs        []string `json:"gpu_cdi_ids"`
	ReservedPorts    []int64  `json:"reserved_ports"`
	WritableVolumes  []string `json:"writable_volumes"`
	Stateful         bool     `json:"stateful"`
	ScheduledRun     bool     `json:"scheduled_run"`
	CreatedAtMs      int64    `json:"created_at_ms"`
	LastProgressAtMs int64    `json:"last_progress_at_ms"`
	State            string   `json:"state"`
	Health           string   `json:"health"`
	MeshIP           *string  `json:"mesh_ip"`
	StopRequested    bool     `json:"stop_requested"`
	StopPendingDrain bool     `json:"stop_pending_drain"`
	Fenced           bool     `json:"fenced"`
}

type HiveDiagnostic struct {
	Severity string  `json:"severity"`
	Path     string  `json:"path"`
	Code     string  `json:"code"`
	Message  string  `json:"message"`
	Hint     *string `json:"hint"`
}

type HiveSecretCandidate struct {
	Service         string `json:"service"`
	EnvKey          string `json:"env_key"`
	SuggestedSecret string `json:"suggested_secret"`
}

type HiveDeployResponse struct {
	Hive             HiveRecord            `json:"hive"`
	Tasks            []HiveTaskRecord      `json:"tasks"`
	Diagnostics      []HiveDiagnostic      `json:"diagnostics"`
	SecretCandidates []HiveSecretCandidate `json:"secret_candidates"`
	EffectsCount     int64                 `json:"effects_count"`
}

type HivePlan struct {
	Hive            string            `json:"hive"`
	CurrentRevision int64             `json:"current_revision"`
	NextRevision    int64             `json:"next_revision"`
	Services        map[string]string `json:"services"`
}

type HivePlanResponse struct {
	Deployable       bool                  `json:"deployable"`
	Spec             json.RawMessage       `json:"spec"`
	Plan             *HivePlan             `json:"plan"`
	Diagnostics      []HiveDiagnostic      `json:"diagnostics"`
	SecretCandidates []HiveSecretCandidate `json:"secret_candidates"`
}

type HiveMigrateResponse struct {
	Deployable       bool                  `json:"deployable"`
	Spec             json.RawMessage       `json:"spec"`
	RenderedYAML     *string               `json:"rendered_yaml"`
	Diagnostics      []HiveDiagnostic      `json:"diagnostics"`
	SecretCandidates []HiveSecretCandidate `json:"secret_candidates"`
}

type HiveSummary struct {
	Name            string   `json:"name"`
	ActiveRevision  int64    `json:"active_revision"`
	LatestRevision  int64    `json:"latest_revision"`
	RollingRevision *int64   `json:"rolling_revision"`
	Status          string   `json:"status"`
	ServicesCount   int64    `json:"services_count"`
	RunningTasks    int64    `json:"running_tasks"`
	DesiredReplicas int64    `json:"desired_replicas"`
	Domains         []string `json:"domains"`
}

type HiveListResponse struct {
	Hives                []HiveSummary `json:"hives"`
	RouteGeneration      int64         `json:"route_generation"`
	AckedRouteGeneration int64         `json:"acked_route_generation"`
	NodesCount           int64         `json:"nodes_count"`
	Epoch                int64         `json:"epoch"`
}

type HiveDomainSpec struct {
	Host          string `json:"host"`
	Port          int64  `json:"port"`
	TLS           string `json:"tls"`
	ProxyProtocol bool   `json:"proxy_protocol"`
}

type HiveRouteBackend struct {
	TaskID    string `json:"task_id"`
	MachineID string `json:"machine_id"`
	Address   string `json:"address"`
	Port      int64  `json:"port"`
}

type HivePublishedRoute struct {
	Hive     string             `json:"hive"`
	Service  string             `json:"service"`
	Domain   HiveDomainSpec     `json:"domain"`
	Backends []HiveRouteBackend `json:"backends"`
}

type HivePublishedRouteTable struct {
	Generation      int64                `json:"generation"`
	AckedGeneration int64                `json:"acked_generation"`
	Routes          []HivePublishedRoute `json:"routes"`
}

type HiveDeploymentEvent struct {
	TimestampMs int64    `json:"timestamp_ms"`
	Hive        string   `json:"hive"`
	Service     *string  `json:"service"`
	Revision    int64    `json:"revision"`
	Kind        string   `json:"kind"`
	Message     string   `json:"message"`
	ExitCode    *int64   `json:"exit_code"`
	LastLogs    []string `json:"last_logs"`
}

type HiveDetailResponse struct {
	Hive        HiveRecord              `json:"hive"`
	ActiveSpec  json.RawMessage         `json:"active_spec"`
	RollingSpec json.RawMessage         `json:"rolling_spec"`
	Tasks       []HiveTaskRecord        `json:"tasks"`
	Events      []HiveDeploymentEvent   `json:"events"`
	Routes      HivePublishedRouteTable `json:"routes"`
}

// TargetRevisionForScale returns the revision targeted by /scale and effective replica checks:
// when a rollout is paused and an active revision exists, kiri-fleetd targets active_revision.
func (d HiveDetailResponse) TargetRevisionForScale() (int64, bool) {
	if d.Hive.RollingRevision != nil && !(d.Hive.Status == "paused" && d.Hive.ActiveRevision > 0) {
		return *d.Hive.RollingRevision, true
	}
	return d.Hive.ActiveRevision, false
}

// EffectiveReplicas mirrors Rust HiveRecord::effective_replicas for the active or rolling revision.
func (d HiveDetailResponse) EffectiveReplicas(service string) (int64, bool) {
	rev, useRolling := d.TargetRevisionForScale()
	if useRolling {
		if n, ok := d.Hive.RollingReplicaOverrides[service]; ok {
			return n, true
		}
		if n, ok := specServiceReplicas(d.RollingSpec, service); ok {
			return n, true
		}
		if raw, ok := d.Hive.Revisions[strconv.FormatInt(rev, 10)]; ok {
			if n, ok := specServiceReplicas(raw, service); ok {
				return n, true
			}
		}
		return 0, false
	}

	if n, ok := d.Hive.ServiceReplicaOverrides[service]; ok {
		return n, true
	}
	if n, ok := specServiceReplicas(d.ActiveSpec, service); ok {
		return n, true
	}
	if raw, ok := d.Hive.Revisions[strconv.FormatInt(rev, 10)]; ok {
		if n, ok := specServiceReplicas(raw, service); ok {
			return n, true
		}
	}
	return 0, false
}

// ServiceHasHealthcheck reports whether the service declares a healthcheck in the target revision spec.
func (d HiveDetailResponse) ServiceHasHealthcheck(service string) bool {
	rev, useRolling := d.TargetRevisionForScale()
	if useRolling {
		if has, ok := specServiceHasHealthcheck(d.RollingSpec, service); ok {
			return has
		}
	} else {
		if has, ok := specServiceHasHealthcheck(d.ActiveSpec, service); ok {
			return has
		}
	}
	if raw, ok := d.Hive.Revisions[strconv.FormatInt(rev, 10)]; ok {
		if has, ok := specServiceHasHealthcheck(raw, service); ok {
			return has
		}
	}
	return false
}

func specServiceHasHealthcheck(raw json.RawMessage, service string) (bool, bool) {
	if len(raw) == 0 {
		return false, false
	}
	var spec struct {
		Services map[string]struct {
			Healthcheck json.RawMessage `json:"healthcheck"`
		} `json:"services"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return false, false
	}
	svc, ok := spec.Services[service]
	if !ok {
		return false, false
	}
	trimmed := string(svc.Healthcheck)
	return len(trimmed) > 0 && trimmed != "null", true
}

func specServiceReplicas(raw json.RawMessage, service string) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var spec struct {
		Services map[string]struct {
			Replicas *int64 `json:"replicas"`
		} `json:"services"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return 0, false
	}
	svc, ok := spec.Services[service]
	if !ok {
		return 0, false
	}
	if svc.Replicas == nil {
		return 1, true
	}
	return *svc.Replicas, true
}

type HiveScaleRequest struct {
	Service        string `json:"service"`
	Replicas       int64  `json:"replicas"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type HiveRollbackRequest struct {
	TargetRevision *int64 `json:"target_revision,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type HiveActionResponse struct {
	OK           bool        `json:"ok"`
	Hive         *HiveRecord `json:"hive"`
	EffectsCount int64       `json:"effects_count"`
}

type HiveGPUDevice struct {
	PhysicalID string `json:"physical_id"`
	CDIID      string `json:"cdi_id"`
	Vendor     string `json:"vendor"`
	Model      string `json:"model"`
	VRAMMiB    *int64 `json:"vram_mib"`
	HooksFree  bool   `json:"hooks_free"`
	VFIOBound  bool   `json:"vfio_bound"`
}

type HiveNodeInfo struct {
	MachineID          string            `json:"machine_id"`
	Approved           bool              `json:"approved"`
	Cordoned           bool              `json:"cordoned"`
	Healthy            bool              `json:"healthy"`
	LeaseExpiresAtMs   int64             `json:"lease_expires_at_ms"`
	Arch               string            `json:"arch"`
	Labels             map[string]string `json:"labels"`
	CPUMillicoresTotal int64             `json:"cpu_millicores_total"`
	MemoryMiBTotal     int64             `json:"memory_mib_total"`
	GPUs               []HiveGPUDevice   `json:"gpus"`
}

type HiveSecretMetadata struct {
	Name        string `json:"name"`
	Digest      string `json:"digest,omitempty"`
	Version     int64  `json:"version"`
	ByteLen     int64  `json:"byte_len"`
	UpdatedAtMs int64  `json:"updated_at_ms"`
}

type PutHiveSecretRequest struct {
	Value    *string `json:"value,omitempty"`
	ValueB64 *string `json:"value_b64,omitempty"`
}

// --- Kiri Hive API Methods ---

func (c *Client) ListHives(ctx context.Context) (*HiveListResponse, error) {
	var out HiveListResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/hives", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetHive(ctx context.Context, name string) (*HiveDetailResponse, error) {
	var out HiveDetailResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/hives/"+url.PathEscape(name), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeployHive(ctx context.Context, req HiveDeployRequest) (*HiveDeployResponse, error) {
	var out HiveDeployResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hives", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PlanHive(ctx context.Context, req HiveComposeInput) (*HivePlanResponse, error) {
	var out HivePlanResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hives/plan", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) MigrateHive(ctx context.Context, req HiveComposeInput) (*HiveMigrateResponse, error) {
	var out HiveMigrateResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hives/migrate", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ScaleHive(ctx context.Context, name string, req HiveScaleRequest) (*HiveActionResponse, error) {
	var out HiveActionResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hives/"+url.PathEscape(name)+"/scale", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RollbackHive(ctx context.Context, name string, req HiveRollbackRequest) (*HiveActionResponse, error) {
	var out HiveActionResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hives/"+url.PathEscape(name)+"/rollback", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RemoveHive(ctx context.Context, name, idempotencyKey string) (*HiveActionResponse, error) {
	path := "/api/v1/hives/" + url.PathEscape(name)
	if idempotencyKey != "" {
		path += "?idempotency_key=" + url.QueryEscape(idempotencyKey)
	}
	var out HiveActionResponse
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListHiveNodes(ctx context.Context) ([]HiveNodeInfo, error) {
	var out []HiveNodeInfo
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/hive-nodes", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) CordonHiveNode(ctx context.Context, nodeID string) (*HiveActionResponse, error) {
	var out HiveActionResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hive-nodes/"+url.PathEscape(nodeID)+"/cordon", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UncordonHiveNode(ctx context.Context, nodeID string) (*HiveActionResponse, error) {
	var out HiveActionResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hive-nodes/"+url.PathEscape(nodeID)+"/uncordon", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) FenceHiveNode(ctx context.Context, nodeID string) (*HiveActionResponse, error) {
	var out HiveActionResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/hive-nodes/"+url.PathEscape(nodeID)+"/fence", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetHiveRoutes(ctx context.Context) (*HivePublishedRouteTable, error) {
	var out HivePublishedRouteTable
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/hive-routes", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListHiveSecrets(ctx context.Context) ([]HiveSecretMetadata, error) {
	var out []HiveSecretMetadata
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/secrets", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) PutHiveSecret(ctx context.Context, name string, req PutHiveSecretRequest) (*HiveSecretMetadata, error) {
	var out HiveSecretMetadata
	if err := c.doJSON(ctx, http.MethodPut, "/api/v1/secrets/"+url.PathEscape(name), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteHiveSecret(ctx context.Context, name string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/v1/secrets/"+url.PathEscape(name), nil, nil)
}
