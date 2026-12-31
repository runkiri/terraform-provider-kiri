package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource                = (*hiveNodeCordonResource)(nil)
	_ resource.ResourceWithConfigure   = (*hiveNodeCordonResource)(nil)
	_ resource.ResourceWithImportState = (*hiveNodeCordonResource)(nil)
)

type hiveNodeCordonResource struct {
	pd *ProviderData
}

func NewHiveNodeCordonResource() resource.Resource {
	return &hiveNodeCordonResource{}
}

type hiveNodeCordonModel struct {
	ID                 types.String `tfsdk:"id"`
	MachineID          types.String `tfsdk:"machine_id"`
	Cordoned           types.Bool   `tfsdk:"cordoned"`
	UncordonOnDestroy  types.Bool   `tfsdk:"uncordon_on_destroy"`
	Approved           types.Bool   `tfsdk:"approved"`
	Healthy            types.Bool   `tfsdk:"healthy"`
	Arch               types.String `tfsdk:"arch"`
	CPUMillicoresTotal types.Int64  `tfsdk:"cpu_millicores_total"`
	MemoryMiBTotal     types.Int64  `tfsdk:"memory_mib_total"`
	GPUCount           types.Int64  `tfsdk:"gpu_count"`
	Labels             types.Map    `tfsdk:"labels"`
}

func (r *hiveNodeCordonResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive_node_cordon"
}

func (r *hiveNodeCordonResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Declaratively cordons or uncordons a Kiri Hive worker node (`POST /api/v1/hive-nodes/{id}/cordon` and `/uncordon`). Cordoned nodes stop accepting newly scheduled Hive tasks while existing tasks continue running.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Machine ID (`km-...`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"machine_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Fleet machine ID (`km-...`) of the Hive worker node.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"cordoned": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether new Hive task scheduling is paused on this node. Defaults to `true`.",
			},
			"uncordon_on_destroy": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Automatically uncordon the node when this resource is destroyed. Defaults to `true`.",
			},
			"approved": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the node is approved in Kiri Fleet.",
			},
			"healthy": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the worker node health probes are currently passing.",
			},
			"arch": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Worker CPU architecture (for example `amd64` or `arm64`).",
			},
			"cpu_millicores_total": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Total allocatable CPU in millicores reported by the worker.",
			},
			"memory_mib_total": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Total allocatable memory in MiB reported by the worker.",
			},
			"gpu_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of physical GPUs advertised by the worker.",
			},
			"labels": schema.MapAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Operator-assigned Fleet labels active on this worker node.",
			},
		},
	}
}

func (r *hiveNodeCordonResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func findHiveNode(ctx context.Context, client *fleetclient.Client, machineID string) (*fleetclient.HiveNodeInfo, error) {
	nodes, err := client.ListHiveNodes(ctx)
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		if nodes[i].MachineID == machineID {
			return &nodes[i], nil
		}
	}
	return nil, nil
}

func fillHiveNodeCordonModel(ctx context.Context, m *hiveNodeCordonModel, node *fleetclient.HiveNodeInfo, diags *diag.Diagnostics) {
	m.ID = types.StringValue(node.MachineID)
	m.MachineID = types.StringValue(node.MachineID)
	m.Cordoned = types.BoolValue(node.Cordoned)
	m.Approved = types.BoolValue(node.Approved)
	m.Healthy = types.BoolValue(node.Healthy)
	m.Arch = types.StringValue(node.Arch)
	m.CPUMillicoresTotal = types.Int64Value(node.CPUMillicoresTotal)
	m.MemoryMiBTotal = types.Int64Value(node.MemoryMiBTotal)
	m.GPUCount = types.Int64Value(int64(len(node.GPUs)))
	m.Labels = stringMapToTF(ctx, node.Labels, diags)
}

func applyHiveNodeCordon(ctx context.Context, client *fleetclient.Client, machineID string, cordoned bool) error {
	if cordoned {
		_, err := client.CordonHiveNode(ctx, machineID)
		return err
	}
	_, err := client.UncordonHiveNode(ctx, machineID)
	return err
}

func (r *hiveNodeCordonResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan hiveNodeCordonModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := plan.MachineID.ValueString()
	if err := applyHiveNodeCordon(ctx, client, id, plan.Cordoned.ValueBool()); err != nil {
		resp.Diagnostics.AddError("Failed to update Hive node cordon state", err.Error())
		return
	}

	node, err := findHiveNode(ctx, client, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Hive nodes", err.Error())
		return
	}
	if node == nil {
		resp.Diagnostics.AddError("Hive node not found", fmt.Sprintf("node %q was not found in /api/v1/hive-nodes", id))
		return
	}

	fillHiveNodeCordonModel(ctx, &plan, node, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hiveNodeCordonResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state hiveNodeCordonModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node, err := findHiveNode(ctx, client, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Hive nodes", err.Error())
		return
	}
	if node == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	fillHiveNodeCordonModel(ctx, &state, node, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *hiveNodeCordonResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan hiveNodeCordonModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := plan.MachineID.ValueString()
	if err := applyHiveNodeCordon(ctx, client, id, plan.Cordoned.ValueBool()); err != nil {
		resp.Diagnostics.AddError("Failed to update Hive node cordon state", err.Error())
		return
	}

	node, err := findHiveNode(ctx, client, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Hive nodes", err.Error())
		return
	}
	if node == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	fillHiveNodeCordonModel(ctx, &plan, node, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hiveNodeCordonResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state hiveNodeCordonModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.UncordonOnDestroy.ValueBool() {
		if _, err := client.UncordonHiveNode(ctx, state.ID.ValueString()); err != nil && !fleetclient.IsNotFound(err) {
			resp.Diagnostics.AddError("Failed to uncordon Hive node on destroy", err.Error())
		}
	}
}

func (r *hiveNodeCordonResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("machine_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uncordon_on_destroy"), true)...)
}
