package provider

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/runkiri/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource                = (*hiveResource)(nil)
	_ resource.ResourceWithConfigure   = (*hiveResource)(nil)
	_ resource.ResourceWithImportState = (*hiveResource)(nil)
)

type hiveResource struct {
	pd *ProviderData
}

func NewHiveResource() resource.Resource {
	return &hiveResource{}
}

type hiveTaskSummaryModel struct {
	TaskID    types.String `tfsdk:"task_id"`
	Service   types.String `tfsdk:"service"`
	Revision  types.Int64  `tfsdk:"revision"`
	MachineID types.String `tfsdk:"machine_id"`
	State     types.String `tfsdk:"state"`
	Health    types.String `tfsdk:"health"`
	MeshIP    types.String `tfsdk:"mesh_ip"`
	Stateful  types.Bool   `tfsdk:"stateful"`
}

type hiveRouteSummaryModel struct {
	Service       types.String `tfsdk:"service"`
	Host          types.String `tfsdk:"host"`
	Port          types.Int64  `tfsdk:"port"`
	TLS           types.String `tfsdk:"tls"`
	BackendsCount types.Int64  `tfsdk:"backends_count"`
}

type hiveModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	ComposeYAML      types.String `tfsdk:"compose_yaml"`
	Env              types.Map    `tfsdk:"env"`
	Profiles         types.Set    `tfsdk:"profiles"`
	ServiceReplicas  types.Map    `tfsdk:"service_replicas"`
	Triggers         types.Map    `tfsdk:"triggers"`
	WaitForSteady    types.Bool   `tfsdk:"wait_for_steady"`
	WaitTimeout      types.String `tfsdk:"wait_timeout"`
	ActiveRevision   types.Int64  `tfsdk:"active_revision"`
	LatestRevision   types.Int64  `tfsdk:"latest_revision"`
	PreviousRevision types.Int64  `tfsdk:"previous_revision"`
	RollingRevision  types.Int64  `tfsdk:"rolling_revision"`
	Status           types.String `tfsdk:"status"`
	RunningTasks     types.Int64  `tfsdk:"running_tasks"`
	TotalTasks       types.Int64  `tfsdk:"total_tasks"`
	Domains          types.List   `tfsdk:"domains"`
	Tasks            types.List   `tfsdk:"tasks"`
	Routes           types.List   `tfsdk:"routes"`
}

func hiveTaskObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"task_id":    types.StringType,
			"service":    types.StringType,
			"revision":   types.Int64Type,
			"machine_id": types.StringType,
			"state":      types.StringType,
			"health":     types.StringType,
			"mesh_ip":    types.StringType,
			"stateful":   types.BoolType,
		},
	}
}

func hiveRouteObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"service":        types.StringType,
			"host":           types.StringType,
			"port":           types.Int64Type,
			"tls":            types.StringType,
			"backends_count": types.Int64Type,
		},
	}
}

func (r *hiveResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive"
}

func (r *hiveResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Deploys, updates, scales, and removes a declarative multi-node Docker Compose stack (**Kiri Hive**) on `kiri-fleetd` (`POST /api/v1/hives`, `POST /api/v1/hives/{name}/scale`, `DELETE /api/v1/hives/{name}`). Supports `x-kiri` placement/spread/domain/healthcheck extensions, zero-downtime rolling updates, encrypted external secrets (`kiri_hive_secret`), and optional in-place service replica overrides.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Hive name.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique DNS-label-safe Hive name (for example `demo` or `payments`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"compose_yaml": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Docker Compose / Swarm YAML document (including optional `x-kiri` extensions) deployed to Kiri Hive.",
			},
			"env": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional environment variable map used for `${VAR}` interpolation in `compose_yaml`.",
			},
			"profiles": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional Compose profiles (`--profile`) to activate when translating `compose_yaml`.",
			},
			"service_replicas": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.Int64Type,
				MarkdownDescription: "Optional per-service replica overrides applied via `POST /api/v1/hives/{name}/scale`. Changing only values in this map scales services in place without rolling out a new revision.",
			},
			"triggers": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional map of arbitrary strings that, when changed, force a re-deploy of the Hive (for example `{ db_pass = kiri_hive_secret.db_pass.digest }` to roll containers when an external secret rotates).",
			},
			"wait_for_steady": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "When `true`, wait after deploy/scale until the Hive reaches `status = \"steady\"` (failing early on `failed`, `rolled-back`, or `paused`). Defaults to `false`.",
			},
			"wait_timeout": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("5m"),
				MarkdownDescription: "Maximum duration to wait when `wait_for_steady = true`. Defaults to `5m`.",
			},
			"active_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Latest committed stable revision number (`0` until the initial rollout converges).",
			},
			"latest_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Highest revision number allocated for this Hive.",
			},
			"previous_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Previous stable revision available for rollback, or null.",
			},
			"rolling_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Revision currently rolling out, or null when steady.",
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Current rollout status (`steady`, `rolling-out`, `paused`, `rolled-back`, `failed`).",
			},
			"running_tasks": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of tasks currently in `running` state.",
			},
			"total_tasks": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Total number of tracked tasks in the Hive.",
			},
			"domains": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Sorted list of public domain hostnames currently published to `kiri-edge` for this Hive.",
			},
			"tasks": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Scheduled and active task instances belonging to this Hive.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"task_id":    schema.StringAttribute{Computed: true},
						"service":    schema.StringAttribute{Computed: true},
						"revision":   schema.Int64Attribute{Computed: true},
						"machine_id": schema.StringAttribute{Computed: true},
						"state":      schema.StringAttribute{Computed: true},
						"health":     schema.StringAttribute{Computed: true},
						"mesh_ip":    schema.StringAttribute{Computed: true},
						"stateful":   schema.BoolAttribute{Computed: true},
					},
				},
			},
			"routes": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Public ingress routes published to `kiri-edge` for this Hive.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"service":        schema.StringAttribute{Computed: true},
						"host":           schema.StringAttribute{Computed: true},
						"port":           schema.Int64Attribute{Computed: true},
						"tls":            schema.StringAttribute{Computed: true},
						"backends_count": schema.Int64Attribute{Computed: true},
					},
				},
			},
		},
	}
}

func (r *hiveResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func mapToInt64Map(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]int64 {
	if m.IsNull() || m.IsUnknown() {
		return map[string]int64{}
	}
	out := make(map[string]int64)
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

func int64PtrValue(p *int64) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*p)
}

func buildHiveTaskAndRouteModels(ctx context.Context, detail *fleetclient.HiveDetailResponse, diags *diag.Diagnostics) (int64, []string, []hiveTaskSummaryModel, []hiveRouteSummaryModel) {
	tasks := make([]fleetclient.HiveTaskRecord, len(detail.Tasks))
	copy(tasks, detail.Tasks)
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Service != tasks[j].Service {
			return tasks[i].Service < tasks[j].Service
		}
		return tasks[i].TaskID < tasks[j].TaskID
	})

	var running int64
	taskModels := make([]hiveTaskSummaryModel, 0, len(tasks))
	for _, t := range tasks {
		if t.State == "running" {
			running++
		}
		taskModels = append(taskModels, hiveTaskSummaryModel{
			TaskID:    types.StringValue(t.TaskID),
			Service:   types.StringValue(t.Service),
			Revision:  types.Int64Value(t.Revision),
			MachineID: types.StringValue(t.MachineID),
			State:     types.StringValue(t.State),
			Health:    types.StringValue(t.Health),
			MeshIP:    stringPtrValue(t.MeshIP),
			Stateful:  types.BoolValue(t.Stateful),
		})
	}

	routes := make([]fleetclient.HivePublishedRoute, len(detail.Routes.Routes))
	copy(routes, detail.Routes.Routes)
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Domain.Host != routes[j].Domain.Host {
			return routes[i].Domain.Host < routes[j].Domain.Host
		}
		return routes[i].Service < routes[j].Service
	})

	domainSet := make(map[string]struct{}, len(routes))
	routeModels := make([]hiveRouteSummaryModel, 0, len(routes))
	for _, rt := range routes {
		if rt.Domain.Host != "" {
			domainSet[rt.Domain.Host] = struct{}{}
		}
		routeModels = append(routeModels, hiveRouteSummaryModel{
			Service:       types.StringValue(rt.Service),
			Host:          types.StringValue(rt.Domain.Host),
			Port:          types.Int64Value(rt.Domain.Port),
			TLS:           types.StringValue(rt.Domain.TLS),
			BackendsCount: types.Int64Value(int64(len(rt.Backends))),
		})
	}

	domains := make([]string, 0, len(domainSet))
	for d := range domainSet {
		domains = append(domains, d)
	}
	sort.Strings(domains)
	_ = ctx
	_ = diags
	return running, domains, taskModels, routeModels
}

func fillHiveModelFromDetail(ctx context.Context, m *hiveModel, detail *fleetclient.HiveDetailResponse, diags *diag.Diagnostics) {
	running, domains, taskModels, routeModels := buildHiveTaskAndRouteModels(ctx, detail, diags)

	m.ID = types.StringValue(detail.Hive.Name)
	m.Name = types.StringValue(detail.Hive.Name)
	m.ActiveRevision = types.Int64Value(detail.Hive.ActiveRevision)
	m.LatestRevision = types.Int64Value(detail.Hive.LatestRevision())
	m.PreviousRevision = int64PtrValue(detail.Hive.PreviousRevision)
	m.RollingRevision = int64PtrValue(detail.Hive.RollingRevision)
	m.Status = types.StringValue(detail.Hive.Status)
	m.RunningTasks = types.Int64Value(running)
	m.TotalTasks = types.Int64Value(int64(len(taskModels)))
	m.Domains = stringSliceToList(ctx, domains, diags)
	tasksVal, d := types.ListValueFrom(ctx, hiveTaskObjectType(), taskModels)
	diags.Append(d...)
	m.Tasks = tasksVal
	routesVal, d := types.ListValueFrom(ctx, hiveRouteObjectType(), routeModels)
	diags.Append(d...)
	m.Routes = routesVal
}

func applyHiveScaleOverrides(ctx context.Context, client *fleetclient.Client, hiveName string, overrides map[string]int64) error {
	if len(overrides) == 0 {
		return nil
	}
	services := make([]string, 0, len(overrides))
	for svc := range overrides {
		services = append(services, svc)
	}
	sort.Strings(services)
	for _, svc := range services {
		replicas := overrides[svc]
		if replicas < 0 {
			return fmt.Errorf("service_replicas[%q] must be >= 0, got %d", svc, replicas)
		}
		if _, err := client.ScaleHive(ctx, hiveName, fleetclient.HiveScaleRequest{
			Service:  svc,
			Replicas: replicas,
		}); err != nil {
			return fmt.Errorf("scale service %q to %d: %w", svc, replicas, err)
		}
	}
	return nil
}

func waitForHiveSteady(ctx context.Context, client *fleetclient.Client, name string, timeout time.Duration) (*fleetclient.HiveDetailResponse, error) {
	var latest *fleetclient.HiveDetailResponse
	err := waitUntil(ctx, timeout, 2*time.Second, func(ctx context.Context) (bool, error) {
		detail, err := client.GetHive(ctx, name)
		if err != nil {
			return false, err
		}
		latest = detail
		switch detail.Hive.Status {
		case "steady":
			return true, nil
		case "failed", "rolled-back", "paused":
			reason := detail.Hive.Status
			if len(detail.Events) > 0 {
				last := detail.Events[len(detail.Events)-1]
				if last.Message != "" {
					reason = fmt.Sprintf("%s: %s", detail.Hive.Status, last.Message)
				}
			}
			return false, fmt.Errorf("hive %q did not converge (%s)", name, reason)
		default:
			return false, nil
		}
	})
	return latest, err
}

func (r *hiveResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan hiveModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	env := mapToStringMap(ctx, plan.Env, &resp.Diagnostics)
	profiles := setToStringSlice(ctx, plan.Profiles, &resp.Diagnostics)
	replicas := mapToInt64Map(ctx, plan.ServiceReplicas, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	_, err = client.DeployHive(ctx, fleetclient.HiveDeployRequest{
		ComposeYAML: plan.ComposeYAML.ValueString(),
		HiveName:    name,
		Env:         env,
		Profiles:    profiles,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to deploy Kiri Hive", err.Error())
		return
	}

	if err := applyHiveScaleOverrides(ctx, client, name, replicas); err != nil {
		resp.Diagnostics.AddError("Failed to apply service_replicas overrides", err.Error())
		return
	}

	var detail *fleetclient.HiveDetailResponse
	if plan.WaitForSteady.ValueBool() {
		timeout, err := parseDurationOrDefault(plan.WaitTimeout, 5*time.Minute)
		if err != nil {
			resp.Diagnostics.AddError("Invalid wait_timeout", err.Error())
			return
		}
		detail, err = waitForHiveSteady(ctx, client, name, timeout)
		if err != nil {
			resp.Diagnostics.AddError("Kiri Hive rollout did not become steady", err.Error())
			return
		}
	} else {
		detail, err = client.GetHive(ctx, name)
		if err != nil {
			resp.Diagnostics.AddError("Failed to read deployed Kiri Hive", err.Error())
			return
		}
	}

	fillHiveModelFromDetail(ctx, &plan, detail, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hiveResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state hiveModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	detail, err := client.GetHive(ctx, state.ID.ValueString())
	if err != nil {
		if fleetclient.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Kiri Hive", err.Error())
		return
	}

	// Reflect out-of-band scale overrides for services explicitly tracked in service_replicas.
	if !state.ServiceReplicas.IsNull() && !state.ServiceReplicas.IsUnknown() {
		tracked := mapToInt64Map(ctx, state.ServiceReplicas, &resp.Diagnostics)
		if !resp.Diagnostics.HasError() {
			changed := false
			activeOverrides := detail.Hive.ServiceReplicaOverrides
			if detail.Hive.RollingRevision != nil && len(detail.Hive.RollingReplicaOverrides) > 0 {
				activeOverrides = detail.Hive.RollingReplicaOverrides
			}
			for svc, prev := range tracked {
				if cur, ok := activeOverrides[svc]; ok && cur != prev {
					tracked[svc] = cur
					changed = true
				}
			}
			if changed {
				val, d := types.MapValueFrom(ctx, types.Int64Type, tracked)
				resp.Diagnostics.Append(d...)
				state.ServiceReplicas = val
			}
		}
	}

	fillHiveModelFromDetail(ctx, &state, detail, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *hiveResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state, plan hiveModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	oldReplicas := mapToInt64Map(ctx, state.ServiceReplicas, &resp.Diagnostics)
	newReplicas := mapToInt64Map(ctx, plan.ServiceReplicas, &resp.Diagnostics)
	env := mapToStringMap(ctx, plan.Env, &resp.Diagnostics)
	profiles := setToStringSlice(ctx, plan.Profiles, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Determine whether a full re-deploy is needed or an in-place /scale suffices.
	needsDeploy := !plan.ComposeYAML.Equal(state.ComposeYAML) ||
		!plan.Env.Equal(state.Env) ||
		!plan.Profiles.Equal(state.Profiles) ||
		!plan.Triggers.Equal(state.Triggers)

	if !needsDeploy {
		for svc := range oldReplicas {
			if _, stillPresent := newReplicas[svc]; !stillPresent {
				// Removing a service_replicas override requires re-deploying compose_yaml to restore spec defaults.
				needsDeploy = true
				break
			}
		}
	}

	name := plan.Name.ValueString()
	if needsDeploy {
		if _, err := client.DeployHive(ctx, fleetclient.HiveDeployRequest{
			ComposeYAML: plan.ComposeYAML.ValueString(),
			HiveName:    name,
			Env:         env,
			Profiles:    profiles,
		}); err != nil {
			resp.Diagnostics.AddError("Failed to update Kiri Hive", err.Error())
			return
		}
		if err := applyHiveScaleOverrides(ctx, client, name, newReplicas); err != nil {
			resp.Diagnostics.AddError("Failed to apply service_replicas overrides", err.Error())
			return
		}
	} else {
		changed := make(map[string]int64)
		for svc, want := range newReplicas {
			if prev, ok := oldReplicas[svc]; !ok || prev != want {
				changed[svc] = want
			}
		}
		if err := applyHiveScaleOverrides(ctx, client, name, changed); err != nil {
			resp.Diagnostics.AddError("Failed to scale Kiri Hive service", err.Error())
			return
		}
	}

	var detail *fleetclient.HiveDetailResponse
	if plan.WaitForSteady.ValueBool() {
		timeout, err := parseDurationOrDefault(plan.WaitTimeout, 5*time.Minute)
		if err != nil {
			resp.Diagnostics.AddError("Invalid wait_timeout", err.Error())
			return
		}
		detail, err = waitForHiveSteady(ctx, client, name, timeout)
		if err != nil {
			resp.Diagnostics.AddError("Kiri Hive rollout did not become steady", err.Error())
			return
		}
	} else {
		detail, err = client.GetHive(ctx, name)
		if err != nil {
			resp.Diagnostics.AddError("Failed to read updated Kiri Hive", err.Error())
			return
		}
	}

	fillHiveModelFromDetail(ctx, &plan, detail, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hiveResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state hiveModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := client.RemoveHive(ctx, state.ID.ValueString(), ""); err != nil && !fleetclient.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to remove Kiri Hive", err.Error())
	}
}

func (r *hiveResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wait_for_steady"), false)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wait_timeout"), "5m")...)
}
