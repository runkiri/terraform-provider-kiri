package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource                = (*fleetMachineApprovalResource)(nil)
	_ resource.ResourceWithConfigure   = (*fleetMachineApprovalResource)(nil)
	_ resource.ResourceWithImportState = (*fleetMachineApprovalResource)(nil)
)

type fleetMachineApprovalResource struct {
	pd *ProviderData
}

func NewFleetMachineApprovalResource() resource.Resource {
	return &fleetMachineApprovalResource{}
}

type fleetMachineApprovalModel struct {
	ID              types.String `tfsdk:"id"`
	MachineID       types.String `tfsdk:"machine_id"`
	RevokeOnDestroy types.Bool   `tfsdk:"revoke_on_destroy"`
	WaitTimeout     types.String `tfsdk:"wait_timeout"`
	Hostname        types.String `tfsdk:"hostname"`
	PairingCode     types.String `tfsdk:"pairing_code"`
	MeshIP          types.String `tfsdk:"mesh_ip"`
	State           types.String `tfsdk:"state"`
	Arch            types.String `tfsdk:"arch"`
	OSImage         types.String `tfsdk:"os_image"`
}

func (r *fleetMachineApprovalResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_machine_approval"
}

func (r *fleetMachineApprovalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Declaratively approves a Kiri Linux machine into Kiri Fleet (`POST /api/v1/machines/:id/approve`) and optionally revokes it (`POST /api/v1/machines/:id/revoke`) on destroy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Machine ID (`km-...`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"machine_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Kiri Machine ID (`km-...`) to approve.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"revoke_on_destroy": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Revoke the machine's Fleet credentials when this resource is destroyed. Defaults to `true`.",
			},
			"wait_timeout": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("2m"),
				MarkdownDescription: "How long to wait for the machine ID to appear in Fleet before approving (for example `2m`).",
			},
			"hostname": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Machine hostname.",
			},
			"pairing_code": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Deterministic 6-character pairing code (`XXX-XXX`).",
			},
			"mesh_ip": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Allocated WireGuard Kiri Mesh IPv4 address.",
			},
			"state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Current machine state (`free`, `running`, `upgrading`, `offline`, etc.).",
			},
			"arch": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "CPU architecture (`x86_64` or `aarch64`).",
			},
			"os_image": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Running Kiri Linux OS image.",
			},
		},
	}
}

func (r *fleetMachineApprovalResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func fillApprovalFromMachine(m *fleetMachineApprovalModel, km *fleetclient.KiriMachine) {
	m.ID = types.StringValue(km.ID)
	m.MachineID = types.StringValue(km.ID)
	m.Hostname = types.StringValue(km.Hostname)
	m.PairingCode = types.StringValue(km.PairingCode)
	m.MeshIP = types.StringValue(km.MeshIP)
	m.State = types.StringValue(km.State)
	m.Arch = types.StringValue(km.Arch)
	m.OSImage = types.StringValue(km.OSImage)
}

func (r *fleetMachineApprovalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan fleetMachineApprovalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, err := parseDurationOrDefault(plan.WaitTimeout, 2*time.Minute)
	if err != nil {
		resp.Diagnostics.AddError("Invalid wait_timeout", err.Error())
		return
	}

	id := plan.MachineID.ValueString()
	var machine *fleetclient.KiriMachine
	err = waitUntil(ctx, timeout, time.Second, func(ctx context.Context) (bool, error) {
		km, getErr := client.GetMachine(ctx, id)
		if getErr != nil {
			if fleetclient.IsNotFound(getErr) {
				return false, nil
			}
			return false, getErr
		}
		machine = km
		return true, nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Machine did not appear in Kiri Fleet", fmt.Sprintf("waiting for %s: %s", id, err))
		return
	}

	if machine.State == "pending" {
		approved, err := client.ApproveMachine(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Failed to approve Kiri machine", err.Error())
			return
		}
		machine = approved
	}

	fillApprovalFromMachine(&plan, machine)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetMachineApprovalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetMachineApprovalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	km, err := client.GetMachine(ctx, state.ID.ValueString())
	if err != nil {
		if fleetclient.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Kiri machine", err.Error())
		return
	}
	if km.State == "revoked" || km.State == "pending" {
		resp.State.RemoveResource(ctx)
		return
	}

	fillApprovalFromMachine(&state, km)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *fleetMachineApprovalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state fleetMachineApprovalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	plan.Hostname = state.Hostname
	plan.PairingCode = state.PairingCode
	plan.MeshIP = state.MeshIP
	plan.State = state.State
	plan.Arch = state.Arch
	plan.OSImage = state.OSImage
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetMachineApprovalResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state fleetMachineApprovalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.RevokeOnDestroy.ValueBool() {
		return
	}

	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}
	if _, err := client.RevokeMachine(ctx, state.ID.ValueString()); err != nil && !fleetclient.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to revoke Kiri machine", err.Error())
	}
}

func (r *fleetMachineApprovalResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("machine_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("revoke_on_destroy"), true)...)
}
