package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource                = (*fleetClusterResource)(nil)
	_ resource.ResourceWithConfigure   = (*fleetClusterResource)(nil)
	_ resource.ResourceWithImportState = (*fleetClusterResource)(nil)
)

type fleetClusterResource struct {
	pd *ProviderData
}

func NewFleetClusterResource() resource.Resource {
	return &fleetClusterResource{}
}

type fleetClusterModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	ControlPlane        types.Set    `tfsdk:"control_plane"`
	Workers             types.Set    `tfsdk:"workers"`
	ContainersEnabled   types.Bool   `tfsdk:"containers_enabled"`
	K3sEnabled          types.Bool   `tfsdk:"k3s_enabled"`
	K3sVersion          types.String `tfsdk:"k3s_version"`
	RuntimeEngine       types.String `tfsdk:"runtime_engine"`
	HAEnabled           types.Bool   `tfsdk:"ha_enabled"`
	RollbackTimeoutSecs types.Int64  `tfsdk:"rollback_timeout_secs"`
	DesiredImage        types.String `tfsdk:"desired_image"`
	HasKubeconfig       types.Bool   `tfsdk:"has_kubeconfig"`
	RolloutStatus       types.String `tfsdk:"rollout_status"`
	CreatedEpochSecs    types.Int64  `tfsdk:"created_epoch_secs"`
}

func (r *fleetClusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_cluster"
}

func (r *fleetClusterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Deploys, scales, upgrades, and deletes a WireGuard-meshed Kiri Linux + Kubernetes (k3s + embedded etcd) cluster in `kiri-fleetd`. Adding or removing machine IDs scales the cluster in place via `/join` and `DELETE /machines/:id`; changing `desired_image` triggers a canary A/B OS rollout via `/upgrade`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Cluster name.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique cluster name (for example `prod-eu`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"control_plane": schema.SetAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Set of Kiri Machine IDs (`km-...`) forming the control plane. Use 1 or 3 machines (or set `ha_enabled = true` on a 1-node control plane to scale to 3 later).",
				Validators:          []validator.Set{setvalidator.SizeAtLeast(1)},
			},
			"workers": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Set of Kiri Machine IDs (`km-...`) assigned as worker nodes. Can be scaled up or down in place.",
			},
			"containers_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Enable standalone Kiri CRI / Docker Engine API on cluster nodes. Defaults to `true`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"k3s_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Bootstrap Kubernetes (k3s + embedded etcd over WireGuard `wg0`). Defaults to `true`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"k3s_version": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("v1.31.4+k3s1"),
				MarkdownDescription: "Kubernetes (k3s) release version. Defaults to `v1.31.4+k3s1`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"runtime_engine": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Container runtime engine (`kiri` or `containerd`). Uses `kiri-fleetd`'s default when omitted.",
				Validators:          []validator.String{stringvalidator.OneOf("kiri", "containerd")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"ha_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Initialize embedded etcd (`--cluster-init`) even on a single control-plane node so additional control planes can join later.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"rollback_timeout_secs": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(90),
				MarkdownDescription: "Automatic A/B boot rollback watchdog window in seconds. Defaults to `90`.",
				Validators:          []validator.Int64{int64validator.AtLeast(30)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"desired_image": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Desired Kiri Linux OS image tag or OCI ref. Changing this triggers a canary rolling A/B upgrade via `POST /api/v1/clusters/:name/upgrade`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"has_kubeconfig": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the control plane has reported a ready kubeconfig to `kiri-fleetd`.",
			},
			"rollout_status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Active A/B OS rollout status (`running`, `paused`, `completed`, `aborted`), or null when idle.",
			},
			"created_epoch_secs": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Unix timestamp (seconds) when the cluster was created.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *fleetClusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func fillClusterModel(ctx context.Context, m *fleetClusterModel, c *fleetclient.KiriCluster, preserveHA bool) {
	var unusedDiags = respDiagsCollector{}
	m.ID = types.StringValue(c.Name)
	m.Name = types.StringValue(c.Name)
	cpVal, _ := types.SetValueFrom(ctx, types.StringType, nonNilSlice(c.ControlPlane))
	wkVal, _ := types.SetValueFrom(ctx, types.StringType, nonNilSlice(c.Workers))
	m.ControlPlane = cpVal
	m.Workers = wkVal
	m.ContainersEnabled = types.BoolValue(c.ContainersEnabled)
	m.K3sEnabled = types.BoolValue(c.K3sEnabled)
	m.K3sVersion = types.StringValue(c.K3sVersion)
	m.RuntimeEngine = stringPtrValue(c.RuntimeEngine)
	if !preserveHA {
		m.HAEnabled = types.BoolValue(len(c.ControlPlane) > 1)
	}
	m.RollbackTimeoutSecs = types.Int64Value(c.RollbackTimeoutSecs)
	m.DesiredImage = types.StringValue(c.DesiredImage)
	m.HasKubeconfig = types.BoolValue(c.HasKubeconfig)
	m.CreatedEpochSecs = types.Int64Value(c.CreatedEpochSecs)
	if c.Rollout != nil && c.Rollout.Status != "" {
		m.RolloutStatus = types.StringValue(c.Rollout.Status)
	} else {
		m.RolloutStatus = types.StringNull()
	}
	_ = unusedDiags
}

type respDiagsCollector struct{}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (r *fleetClusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan fleetClusterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cp := setToStringSlice(ctx, plan.ControlPlane, &resp.Diagnostics)
	workers := setToStringSlice(ctx, plan.Workers, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var runtimeEngine *string
	if !plan.RuntimeEngine.IsNull() && !plan.RuntimeEngine.IsUnknown() && plan.RuntimeEngine.ValueString() != "" {
		v := plan.RuntimeEngine.ValueString()
		runtimeEngine = &v
	}

	created, err := client.CreateCluster(ctx, fleetclient.CreateClusterRequest{
		Name:                plan.Name.ValueString(),
		ControlPlane:        cp,
		Workers:             workers,
		ContainersEnabled:   plan.ContainersEnabled.ValueBool(),
		K3sEnabled:          plan.K3sEnabled.ValueBool(),
		K3sVersion:          plan.K3sVersion.ValueString(),
		RollbackTimeoutSecs: plan.RollbackTimeoutSecs.ValueInt64(),
		RuntimeEngine:       runtimeEngine,
		HAEnabled:           plan.HAEnabled.ValueBool(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Kiri Fleet cluster", err.Error())
		return
	}

	// If the caller specified an explicit desired_image different from the initial default, trigger upgrade immediately.
	wantImage := strings.TrimSpace(plan.DesiredImage.ValueString())
	if !plan.DesiredImage.IsNull() && !plan.DesiredImage.IsUnknown() && wantImage != "" && wantImage != created.DesiredImage {
		upgraded, err := client.UpgradeCluster(ctx, created.Name, fleetclient.UpgradeClusterRequest{
			TargetImage: wantImage,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to start OS upgrade on newly created cluster", err.Error())
			return
		}
		created = upgraded
	}

	fillClusterModel(ctx, &plan, created, true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetClusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetClusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.GetCluster(ctx, state.ID.ValueString())
	if err != nil {
		if fleetclient.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Kiri Fleet cluster", err.Error())
		return
	}

	preserveHA := !state.HAEnabled.IsNull() && !state.HAEnabled.IsUnknown()
	fillClusterModel(ctx, &state, c, preserveHA)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *fleetClusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan, state fleetClusterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	oldCP := setToStringSlice(ctx, state.ControlPlane, &resp.Diagnostics)
	newCP := setToStringSlice(ctx, plan.ControlPlane, &resp.Diagnostics)
	oldWk := setToStringSlice(ctx, state.Workers, &resp.Diagnostics)
	newWk := setToStringSlice(ctx, plan.Workers, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Join new control planes before removing old ones to keep etcd quorum healthy.
	var latest *fleetclient.KiriCluster
	for _, id := range diffAdded(oldCP, newCP) {
		c, err := client.JoinCluster(ctx, name, fleetclient.JoinClusterRequest{
			MachineID: id,
			Role:      "control-plane",
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to join control-plane machine", fmt.Sprintf("cluster %s, machine %s: %s", name, id, err))
			return
		}
		latest = c
	}
	for _, id := range diffRemoved(oldCP, newCP) {
		c, err := client.RemoveFromCluster(ctx, name, id)
		if err != nil {
			resp.Diagnostics.AddError("Failed to remove control-plane machine", fmt.Sprintf("cluster %s, machine %s: %s", name, id, err))
			return
		}
		latest = c
	}

	// Join and remove workers.
	for _, id := range diffAdded(oldWk, newWk) {
		c, err := client.JoinCluster(ctx, name, fleetclient.JoinClusterRequest{
			MachineID: id,
			Role:      "worker",
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to join worker machine", fmt.Sprintf("cluster %s, machine %s: %s", name, id, err))
			return
		}
		latest = c
	}
	for _, id := range diffRemoved(oldWk, newWk) {
		c, err := client.RemoveFromCluster(ctx, name, id)
		if err != nil {
			resp.Diagnostics.AddError("Failed to remove worker machine", fmt.Sprintf("cluster %s, machine %s: %s", name, id, err))
			return
		}
		latest = c
	}

	// Trigger canary rolling OS upgrade when desired_image changes.
	wantImg := strings.TrimSpace(plan.DesiredImage.ValueString())
	oldImg := strings.TrimSpace(state.DesiredImage.ValueString())
	if !plan.DesiredImage.IsNull() && !plan.DesiredImage.IsUnknown() && wantImg != "" && wantImg != oldImg {
		c, err := client.UpgradeCluster(ctx, name, fleetclient.UpgradeClusterRequest{
			TargetImage: wantImg,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to upgrade Kiri Fleet cluster", err.Error())
			return
		}
		latest = c
	}

	if latest == nil {
		c, err := client.GetCluster(ctx, name)
		if err != nil {
			resp.Diagnostics.AddError("Failed to refresh Kiri Fleet cluster", err.Error())
			return
		}
		latest = c
	}

	fillClusterModel(ctx, &plan, latest, true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetClusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetClusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := client.DeleteCluster(ctx, state.ID.ValueString()); err != nil && !fleetclient.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete Kiri Fleet cluster", err.Error())
	}
}

func (r *fleetClusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}

func diffAdded(oldSlice, newSlice []string) []string {
	oldSet := make(map[string]struct{}, len(oldSlice))
	for _, v := range oldSlice {
		oldSet[v] = struct{}{}
	}
	var added []string
	for _, v := range newSlice {
		if _, ok := oldSet[v]; !ok {
			added = append(added, v)
		}
	}
	return added
}

func diffRemoved(oldSlice, newSlice []string) []string {
	newSet := make(map[string]struct{}, len(newSlice))
	for _, v := range newSlice {
		newSet[v] = struct{}{}
	}
	var removed []string
	for _, v := range oldSlice {
		if _, ok := newSet[v]; !ok {
			removed = append(removed, v)
		}
	}
	return removed
}
