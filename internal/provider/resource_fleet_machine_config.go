package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource              = (*fleetMachineConfigResource)(nil)
	_ resource.ResourceWithConfigure = (*fleetMachineConfigResource)(nil)
)

type fleetMachineConfigResource struct {
	pd *ProviderData
}

func NewFleetMachineConfigResource() resource.Resource {
	return &fleetMachineConfigResource{}
}

type fleetMachineConfigModel struct {
	ID              types.String `tfsdk:"id"`
	MachineID       types.String `tfsdk:"machine_id"`
	ConfigTOML      types.String `tfsdk:"config_toml"`
	DesiredFleetRev types.Int64  `tfsdk:"desired_fleet_rev"`
	AppliedFleetRev types.Int64  `tfsdk:"applied_fleet_rev"`
	Hostname        types.String `tfsdk:"hostname"`
}

func (r *fleetMachineConfigResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_machine_config"
}

func (r *fleetMachineConfigResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Pushes declarative `kiri.node/v1` TOML configuration (host firewall, extra disks, security keys, registries, container settings) to a Kiri Machine via `kiri-fleetd` (`POST /api/v1/machines/:id/config`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Machine ID (`km-...`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"machine_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Target Kiri Machine ID (`km-...`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"config_toml": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Full `kiri.node/v1` TOML document validated and pushed by `kiri-fleetd`.",
			},
			"desired_fleet_rev": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Desired Fleet configuration revision queued for the machine.",
			},
			"applied_fleet_rev": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Latest Fleet configuration revision confirmed applied by the machine.",
			},
			"hostname": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Hostname of the target machine.",
			},
		},
	}
}

func (r *fleetMachineConfigResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *fleetMachineConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan fleetMachineConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	km, err := client.PushMachineConfig(ctx, plan.MachineID.ValueString(), plan.ConfigTOML.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to push machine configuration", err.Error())
		return
	}

	plan.ID = types.StringValue(km.ID)
	plan.DesiredFleetRev = types.Int64Value(km.DesiredFleetRev)
	plan.AppliedFleetRev = types.Int64Value(km.AppliedFleetRev)
	plan.Hostname = types.StringValue(km.Hostname)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetMachineConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetMachineConfigModel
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
		resp.Diagnostics.AddError("Failed to read machine status", err.Error())
		return
	}

	state.DesiredFleetRev = types.Int64Value(km.DesiredFleetRev)
	state.AppliedFleetRev = types.Int64Value(km.AppliedFleetRev)
	state.Hostname = types.StringValue(km.Hostname)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *fleetMachineConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan fleetMachineConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	km, err := client.PushMachineConfig(ctx, plan.MachineID.ValueString(), plan.ConfigTOML.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to update machine configuration", err.Error())
		return
	}

	plan.ID = types.StringValue(km.ID)
	plan.DesiredFleetRev = types.Int64Value(km.DesiredFleetRev)
	plan.AppliedFleetRev = types.Int64Value(km.AppliedFleetRev)
	plan.Hostname = types.StringValue(km.Hostname)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetMachineConfigResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	// Stop managing the machine's configuration in Terraform without resetting the running OS.
}
