package fleetclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHiveRecordLatestRevision(t *testing.T) {
	rolling := int64(3)
	rec := HiveRecord{
		Name:            "demo",
		ActiveRevision:  2,
		RollingRevision: &rolling,
		Revisions: map[string]json.RawMessage{
			"1": json.RawMessage(`{}`),
			"2": json.RawMessage(`{}`),
			"4": json.RawMessage(`{}`),
		},
	}
	if got := rec.LatestRevision(); got != 4 {
		t.Fatalf("LatestRevision() = %d, want 4", got)
	}
}

func TestHiveDetailEffectiveReplicas(t *testing.T) {
	det := HiveDetailResponse{
		Hive: HiveRecord{
			Name:                    "demo",
			ActiveRevision:          1,
			ServiceReplicaOverrides: map[string]int64{"api": 5},
		},
		ActiveSpec: json.RawMessage(`{"services":{"api":{"replicas":2},"worker":{"replicas":3}}}`),
	}
	if got, ok := det.EffectiveReplicas("api"); !ok || got != 5 {
		t.Fatalf("EffectiveReplicas(api) = %d, %v; want 5, true", got, ok)
	}
	if got, ok := det.EffectiveReplicas("worker"); !ok || got != 3 {
		t.Fatalf("EffectiveReplicas(worker) = %d, %v; want 3, true", got, ok)
	}

	rolling := int64(2)
	det.Hive.RollingRevision = &rolling
	det.RollingSpec = json.RawMessage(`{"services":{"api":{"replicas":4}}}`)
	// During rollout with no rolling override, must read rolling spec (4), NOT fall back to active override (5).
	if got, ok := det.EffectiveReplicas("api"); !ok || got != 4 {
		t.Fatalf("EffectiveReplicas(api rolling) = %d, %v; want 4, true", got, ok)
	}
	det.Hive.RollingReplicaOverrides = map[string]int64{"api": 6}
	if got, ok := det.EffectiveReplicas("api"); !ok || got != 6 {
		t.Fatalf("EffectiveReplicas(api rolling override) = %d, %v; want 6, true", got, ok)
	}

	// When a rollout is paused and an active revision exists, target active_revision (5), not rolling (6).
	det.Hive.Status = "paused"
	if rev, useRolling := det.TargetRevisionForScale(); rev != 1 || useRolling {
		t.Fatalf("TargetRevisionForScale(paused) = %d, %v; want 1, false", rev, useRolling)
	}
	if got, ok := det.EffectiveReplicas("api"); !ok || got != 5 {
		t.Fatalf("EffectiveReplicas(api paused) = %d, %v; want 5, true", got, ok)
	}

	det.ActiveSpec = json.RawMessage(`{"services":{"api":{"replicas":2,"healthcheck":{"probe":{"kind":"http","path":"/","port":80}}},"worker":{"replicas":3}}}`)
	if !det.ServiceHasHealthcheck("api") {
		t.Fatalf("expected api to have healthcheck")
	}
	if det.ServiceHasHealthcheck("worker") {
		t.Fatalf("expected worker to have no healthcheck")
	}
}

func TestHiveSecretCandidateJSON(t *testing.T) {
	raw := `{"service":"pg","env_key":"POSTGRES_PASSWORD","suggested_secret":"postgres_password"}`
	var sc HiveSecretCandidate
	if err := json.Unmarshal([]byte(raw), &sc); err != nil {
		t.Fatal(err)
	}
	if sc.Service != "pg" || sc.EnvKey != "POSTGRES_PASSWORD" || sc.SuggestedSecret != "postgres_password" {
		t.Fatalf("unexpected SecretCandidate: %+v", sc)
	}
}

func TestHiveClientRoundTrip(t *testing.T) {
	var lastMethod, lastPath, lastQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod = r.Method
		lastPath = r.URL.Path
		lastQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/hives":
			_ = json.NewEncoder(w).Encode(HiveListResponse{
				Hives:           []HiveSummary{{Name: "demo", ActiveRevision: 1, LatestRevision: 1, Status: "steady"}},
				RouteGeneration: 2,
				NodesCount:      3,
				Epoch:           1,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/hives/plan":
			_ = json.NewEncoder(w).Encode(HivePlanResponse{
				Deployable: true,
				Plan:       &HivePlan{Hive: "demo", CurrentRevision: 0, NextRevision: 1, Services: map[string]string{"api": "create"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/hives/migrate":
			yaml := "services:\n  api:\n    image: nginx:1.27\n"
			_ = json.NewEncoder(w).Encode(HiveMigrateResponse{Deployable: true, RenderedYAML: &yaml})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/hives":
			_ = json.NewEncoder(w).Encode(HiveDeployResponse{
				Hive:         HiveRecord{Name: "demo", ActiveRevision: 1, Status: "steady"},
				EffectsCount: 1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/hives/demo":
			_ = json.NewEncoder(w).Encode(HiveDetailResponse{
				Hive: HiveRecord{Name: "demo", ActiveRevision: 1, Status: "steady"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/hives/demo/scale":
			_ = json.NewEncoder(w).Encode(HiveActionResponse{OK: true, EffectsCount: 2})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/hives/demo/rollback":
			_ = json.NewEncoder(w).Encode(HiveActionResponse{OK: true, EffectsCount: 1})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/hives/demo":
			_ = json.NewEncoder(w).Encode(HiveActionResponse{OK: true, EffectsCount: 1})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/hive-nodes":
			_ = json.NewEncoder(w).Encode([]HiveNodeInfo{{MachineID: "km-1", Approved: true, Healthy: true, Arch: "amd64"}})
		case r.Method == http.MethodPost && (r.URL.Path == "/api/v1/hive-nodes/km-1/cordon" || r.URL.Path == "/api/v1/hive-nodes/km-1/uncordon" || r.URL.Path == "/api/v1/hive-nodes/km-1/fence"):
			_ = json.NewEncoder(w).Encode(HiveActionResponse{OK: true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/hive-routes":
			_ = json.NewEncoder(w).Encode(HivePublishedRouteTable{Generation: 3, AckedGeneration: 3})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/secrets/db_pass":
			_ = json.NewEncoder(w).Encode(HiveSecretMetadata{Name: "db_pass", Version: 1, Digest: "sha256:abc", ByteLen: 6})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/secrets":
			_ = json.NewEncoder(w).Encode([]HiveSecretMetadata{{Name: "db_pass", Version: 1, Digest: "sha256:abc", ByteLen: 6}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/secrets/db_pass":
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli, err := New(Config{Endpoint: srv.URL, Token: "tok", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if list, err := cli.ListHives(ctx); err != nil || len(list.Hives) != 1 {
		t.Fatalf("ListHives: %v %+v", err, list)
	}
	if plan, err := cli.PlanHive(ctx, HiveComposeInput{HiveName: "demo", ComposeYAML: "services: {}"}); err != nil || !plan.Deployable {
		t.Fatalf("PlanHive: %v %+v", err, plan)
	}
	if mig, err := cli.MigrateHive(ctx, HiveComposeInput{ComposeYAML: "services: {}"}); err != nil || mig.RenderedYAML == nil {
		t.Fatalf("MigrateHive: %v %+v", err, mig)
	}
	if dep, err := cli.DeployHive(ctx, HiveDeployRequest{HiveName: "demo", ComposeYAML: "services: {}"}); err != nil || dep.Hive.Name != "demo" {
		t.Fatalf("DeployHive: %v %+v", err, dep)
	}
	if det, err := cli.GetHive(ctx, "demo"); err != nil || det.Hive.Status != "steady" {
		t.Fatalf("GetHive: %v %+v", err, det)
	}
	if act, err := cli.ScaleHive(ctx, "demo", HiveScaleRequest{Service: "api", Replicas: 4}); err != nil || !act.OK {
		t.Fatalf("ScaleHive: %v %+v", err, act)
	}
	if act, err := cli.RollbackHive(ctx, "demo", HiveRollbackRequest{}); err != nil || !act.OK {
		t.Fatalf("RollbackHive: %v %+v", err, act)
	}
	if act, err := cli.RemoveHive(ctx, "demo", "rm-123"); err != nil || !act.OK || lastQuery != "idempotency_key=rm-123" {
		t.Fatalf("RemoveHive: %v %+v query=%q", err, act, lastQuery)
	}
	if nodes, err := cli.ListHiveNodes(ctx); err != nil || len(nodes) != 1 {
		t.Fatalf("ListHiveNodes: %v %+v", err, nodes)
	}
	if _, err := cli.CordonHiveNode(ctx, "km-1"); err != nil || lastPath != "/api/v1/hive-nodes/km-1/cordon" {
		t.Fatalf("CordonHiveNode: %v %s", err, lastPath)
	}
	if _, err := cli.UncordonHiveNode(ctx, "km-1"); err != nil || lastPath != "/api/v1/hive-nodes/km-1/uncordon" {
		t.Fatalf("UncordonHiveNode: %v %s", err, lastPath)
	}
	if _, err := cli.FenceHiveNode(ctx, "km-1"); err != nil || lastPath != "/api/v1/hive-nodes/km-1/fence" {
		t.Fatalf("FenceHiveNode: %v %s", err, lastPath)
	}
	if routes, err := cli.GetHiveRoutes(ctx); err != nil || routes.Generation != 3 {
		t.Fatalf("GetHiveRoutes: %v %+v", err, routes)
	}
	val := "secret"
	if meta, err := cli.PutHiveSecret(ctx, "db_pass", PutHiveSecretRequest{Value: &val}); err != nil || meta.Version != 1 {
		t.Fatalf("PutHiveSecret: %v %+v", err, meta)
	}
	if secs, err := cli.ListHiveSecrets(ctx); err != nil || len(secs) != 1 {
		t.Fatalf("ListHiveSecrets: %v %+v", err, secs)
	}
	if err := cli.DeleteHiveSecret(ctx, "db_pass"); err != nil || lastMethod != http.MethodDelete {
		t.Fatalf("DeleteHiveSecret: %v %s", err, lastMethod)
	}
}
