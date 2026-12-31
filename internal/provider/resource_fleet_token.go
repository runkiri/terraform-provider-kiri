package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
	"github.com/canestack/terraform-provider-kiri/internal/userdata"
)

var (
	_ resource.Resource               = (*fleetTokenResource)(nil)
	_ resource.ResourceWithConfigure  = (*fleetTokenResource)(nil)
	_ resource.ResourceWithModifyPlan = (*fleetTokenResource)(nil)
)

type fleetTokenResource struct {
	pd *ProviderData
}

func NewFleetTokenResource() resource.Resource {
	return &fleetTokenResource{}
}

type fleetTokenModel struct {
	ID             types.String `tfsdk:"id"`
	Label          types.String `tfsdk:"label"`
	Labels         types.Map    `tfsdk:"labels"`
	TTLSecs        types.Int64  `tfsdk:"ttl_secs"`
	MaxUses        types.Int64  `tfsdk:"max_uses"`
	AutoApprove    types.Bool   `tfsdk:"auto_approve"`
	Hostname       types.String `tfsdk:"hostname"`
	Endpoint       types.String `tfsdk:"endpoint"`
	MeshPort       types.Int64  `tfsdk:"mesh_port"`
	LanIface       types.String `tfsdk:"lan_iface"`
	LanIP          types.String `tfsdk:"lan_ip"`
	InstallVersion types.String `tfsdk:"install_version"`
	Token          types.String `tfsdk:"token"`
	Prefix         types.String `tfsdk:"prefix"`
	CAFingerprint  types.String `tfsdk:"ca_fingerprint"`
	ControllerURL  types.String `tfsdk:"controller_url"`
	KernelCmdline  types.String `tfsdk:"kernel_cmdline"`
	UserData       types.String `tfsdk:"user_data"`
	UserDataTOML   types.String `tfsdk:"user_data_toml"`
	UserDataB64    types.String `tfsdk:"user_data_base64"`
	JoinCommand    types.String `tfsdk:"join_command"`
	CloudInitJoin  types.String `tfsdk:"cloud_init_join"`
	UsedCount      types.Int64  `tfsdk:"used_count"`
	Revoked        types.Bool   `tfsdk:"revoked"`
	ExpiresEpoch   types.Int64  `tfsdk:"expires_epoch_secs"`
}

func (r *fleetTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_token"
}

func (r *fleetTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Mints a CA-pinned Kiri Fleet join token (`POST /api/v1/tokens`) and renders ready-to-use cloud `user_data` for Hetzner, AWS, GCP, DigitalOcean, Azure, and Proxmox VMs. Revokes the token on destroy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Join token ID (`tok_...`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"label": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "Human-readable label describing what uses this token (for example `hetzner-prod`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"labels": schema.MapAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Key-value labels automatically attached to machines joining with this token (and embedded into rendered `user_data`).",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.UseStateForUnknown(), mapplanmodifier.RequiresReplace()},
			},
			"ttl_secs": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(3600),
				MarkdownDescription: "Token lifetime in seconds. Defaults to `3600` (1 hour).",
				Validators:          []validator.Int64{int64validator.AtLeast(60)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"max_uses": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(10),
				MarkdownDescription: "Maximum number of machines that may enroll with this token. Defaults to `10`.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"auto_approve": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Automatically approve machines joining with this token so cloud autoscaling / Terraform works without manual pairing approval. Defaults to `true`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"hostname": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional static `kiri.hostname` embedded into rendered `user_data`.",
			},
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional WireGuard `kiri.endpoint` (`ip:port`) embedded into rendered `user_data`.",
			},
			"mesh_port": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Optional WireGuard UDP listen port (`kiri.mesh_port`) embedded into rendered `user_data`.",
			},
			"lan_iface": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional `kiri.lan_iface` embedded into rendered `user_data`.",
			},
			"lan_ip": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional `kiri.lan_ip` CIDR embedded into rendered `user_data`.",
			},
			"install_version": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Kiri Linux release tag pinned by `join_command` and `cloud_init_join`. Defaults to `" + userdata.DefaultReleaseVersion + "` when omitted without modifying existing state on provider upgrades.",
			},
			"token": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Plaintext join token (`kjt_...`). Returned once by `kiri-fleetd` on creation and stored in Terraform state.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"prefix": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Non-secret token prefix for audit logs.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"ca_fingerprint": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "SHA-256 fingerprint of the Fleet CA certificate.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"controller_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Fleet controller URL advertised to joining machines.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"kernel_cmdline": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Kernel command line fragment (`kiri.fleet=... kiri.ca_fp=... kiri.join=...`) for PXE / bare metal.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user_data": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Ready-to-pass Kiri Linux key-value `user_data` for Hetzner (`hcloud_server`), AWS (`aws_instance`), GCP (`metadata.user-data`), DigitalOcean (`digitalocean_droplet`), and Proxmox NoCloud.",
			},
			"user_data_toml": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Equivalent `[fleet]` TOML `user_data` representation.",
			},
			"user_data_base64": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Base64-encoded `user_data` ready for Azure (`azurerm_linux_virtual_machine.custom_data`).",
			},
			"join_command": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Ready-to-run shell command (`install.sh join`) to enroll an existing Ubuntu/Debian/Rocky Linux server in place without wiping the disk. Uses `hostname`, `mesh_port`, `labels`, and `install_version` (`endpoint`, `lan_iface`, and `lan_ip` apply only to immutable Kiri OS `user_data`).",
			},
			"cloud_init_join": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Ready-to-pass `#cloud-config` YAML (`runcmd`) for stock Ubuntu/Debian cloud VMs (Hetzner, AWS, GCP, DigitalOcean, Proxmox) to join Kiri Fleet and Kiri Hive in place with zero custom OS snapshot. Uses `hostname`, `mesh_port`, `labels`, and `install_version`.",
			},
			"used_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of machines that have enrolled using this token.",
			},
			"revoked": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the token has been revoked in `kiri-fleetd`.",
			},
			"expires_epoch_secs": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Unix timestamp (seconds) when the token expires.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *fleetTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func shouldPreserveJoinOutputs(state, plan fleetTokenModel) bool {
	return plan.InstallVersion.IsNull() && state.InstallVersion.IsNull() &&
		plan.Hostname.Equal(state.Hostname) &&
		plan.MeshPort.Equal(state.MeshPort) &&
		plan.Labels.Equal(state.Labels) &&
		!state.JoinCommand.IsNull() && !state.JoinCommand.IsUnknown() && state.JoinCommand.ValueString() != "" &&
		!state.CloudInitJoin.IsNull() && !state.CloudInitJoin.IsUnknown() && state.CloudInitJoin.ValueString() != ""
}

func (r *fleetTokenResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Only preserve/compute rendered outputs on in-place plans for existing tokens.
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	var state, plan fleetTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// If token credentials are known in state, compute all rendered outputs deterministically
	// so provider upgrades or install_version edits never mark user_data unknown and force VM replacement.
	if state.Token.IsNull() || state.Token.IsUnknown() ||
		state.ControllerURL.IsNull() || state.ControllerURL.IsUnknown() ||
		state.CAFingerprint.IsNull() || state.CAFingerprint.IsUnknown() {
		return
	}

	// Preserve immutable server attributes from state unless replacement is already planned.
	plan.UsedCount = state.UsedCount
	plan.Revoked = state.Revoked

	if plan.Hostname.IsUnknown() || plan.Endpoint.IsUnknown() || plan.MeshPort.IsUnknown() ||
		plan.LanIface.IsUnknown() || plan.LanIP.IsUnknown() || plan.Labels.IsUnknown() {
		return
	}

	labels := mapToStringMap(ctx, plan.Labels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.Token = state.Token
	plan.ControllerURL = state.ControllerURL
	plan.CAFingerprint = state.CAFingerprint

	// Always compute immutable Kiri OS user_data outputs independently of install_version so an
	// unknown install_version never marks user_data unknown or plans VM replacements.
	rendered := userdata.Render(userdata.Params{
		Version:       plan.InstallVersion.ValueString(),
		FleetURL:      plan.ControllerURL.ValueString(),
		CAFingerprint: plan.CAFingerprint.ValueString(),
		JoinToken:     plan.Token.ValueString(),
		Hostname:      plan.Hostname.ValueString(),
		Endpoint:      plan.Endpoint.ValueString(),
		MeshPort:      plan.MeshPort.ValueInt64(),
		LanIface:      plan.LanIface.ValueString(),
		LanIP:         plan.LanIP.ValueString(),
		Labels:        labels,
	})
	plan.UserData = types.StringValue(rendered.KV)
	plan.UserDataTOML = types.StringValue(rendered.TOML)
	plan.UserDataB64 = types.StringValue(rendered.Base64)

	if !plan.InstallVersion.IsUnknown() {
		// When install_version is unpinned (null) and no join inputs changed, preserve stored
		// join_command/cloud_init_join so future DefaultReleaseVersion bumps never replace joined VMs.
		if shouldPreserveJoinOutputs(state, plan) {
			plan.JoinCommand = state.JoinCommand
			plan.CloudInitJoin = state.CloudInitJoin
		} else {
			plan.JoinCommand = types.StringValue(rendered.JoinCommand)
			plan.CloudInitJoin = types.StringValue(rendered.CloudInitJoin)
		}
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func renderTokenUserData(ctx context.Context, m *fleetTokenModel, labels map[string]string) {
	rendered := userdata.Render(userdata.Params{
		Version:       m.InstallVersion.ValueString(),
		FleetURL:      m.ControllerURL.ValueString(),
		CAFingerprint: m.CAFingerprint.ValueString(),
		JoinToken:     m.Token.ValueString(),
		Hostname:      m.Hostname.ValueString(),
		Endpoint:      m.Endpoint.ValueString(),
		MeshPort:      m.MeshPort.ValueInt64(),
		LanIface:      m.LanIface.ValueString(),
		LanIP:         m.LanIP.ValueString(),
		Labels:        labels,
	})
	m.UserData = types.StringValue(rendered.KV)
	m.UserDataTOML = types.StringValue(rendered.TOML)
	m.UserDataB64 = types.StringValue(rendered.Base64)
	m.JoinCommand = types.StringValue(rendered.JoinCommand)
	m.CloudInitJoin = types.StringValue(rendered.CloudInitJoin)
}

func (r *fleetTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan fleetTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	labels := mapToStringMap(ctx, plan.Labels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := client.CreateToken(ctx, fleetclient.CreateTokenRequest{
		Label:       plan.Label.ValueString(),
		Labels:      labels,
		TTLSecs:     plan.TTLSecs.ValueInt64(),
		MaxUses:     plan.MaxUses.ValueInt64(),
		AutoApprove: plan.AutoApprove.ValueBool(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Kiri Fleet join token", err.Error())
		return
	}

	plan.ID = types.StringValue(created.Summary.ID)
	plan.Label = types.StringValue(created.Summary.Label)
	plan.Labels = stringMapToTF(ctx, created.Summary.Labels, &resp.Diagnostics)
	plan.AutoApprove = types.BoolValue(created.Summary.AutoApprove)
	plan.MaxUses = types.Int64Value(created.Summary.MaxUses)
	plan.Token = types.StringValue(created.Token)
	plan.Prefix = types.StringValue(created.Summary.Prefix)
	plan.CAFingerprint = types.StringValue(created.CAFingerprint)
	plan.ControllerURL = types.StringValue(created.ControllerURL)
	plan.KernelCmdline = types.StringValue(created.KernelCmdline)
	plan.UsedCount = types.Int64Value(created.Summary.UsedCount)
	plan.Revoked = types.BoolValue(created.Summary.Revoked)
	plan.ExpiresEpoch = types.Int64Value(created.Summary.ExpiresEpochSecs)
	renderTokenUserData(ctx, &plan, created.Summary.Labels)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tokens, err := client.ListTokens(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kiri Fleet join tokens", err.Error())
		return
	}

	var found *fleetclient.JoinTokenSummary
	for i := range tokens {
		if tokens[i].ID == state.ID.ValueString() {
			found = &tokens[i]
			break
		}
	}
	if found == nil || found.Revoked {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Label = types.StringValue(found.Label)
	state.Labels = stringMapToTF(ctx, found.Labels, &resp.Diagnostics)
	state.AutoApprove = types.BoolValue(found.AutoApprove)
	state.MaxUses = types.Int64Value(found.MaxUses)
	state.Prefix = types.StringValue(found.Prefix)
	state.UsedCount = types.Int64Value(found.UsedCount)
	state.Revoked = types.BoolValue(found.Revoked)
	state.ExpiresEpoch = types.Int64Value(found.ExpiresEpochSecs)

	prevJoinCmd := state.JoinCommand
	prevCloudInit := state.CloudInitJoin
	renderTokenUserData(ctx, &state, found.Labels)
	// Preserve existing join_command / cloud_init_join when install_version is unpinned so
	// future provider DefaultReleaseVersion bumps do not force replacement of existing joined VMs.
	if state.InstallVersion.IsNull() {
		if !prevJoinCmd.IsNull() && !prevJoinCmd.IsUnknown() && prevJoinCmd.ValueString() != "" {
			state.JoinCommand = prevJoinCmd
		}
		if !prevCloudInit.IsNull() && !prevCloudInit.IsUnknown() && prevCloudInit.ValueString() != "" {
			state.CloudInitJoin = prevCloudInit
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *fleetTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Only local user_data rendering hints (hostname, endpoint, mesh_port, lan_iface, lan_ip) can change in place.
	var plan, state fleetTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	plan.Token = state.Token
	plan.Prefix = state.Prefix
	plan.CAFingerprint = state.CAFingerprint
	plan.ControllerURL = state.ControllerURL
	plan.KernelCmdline = state.KernelCmdline
	plan.UsedCount = state.UsedCount
	plan.Revoked = state.Revoked
	plan.ExpiresEpoch = state.ExpiresEpoch

	labels := mapToStringMap(ctx, state.Labels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Labels = state.Labels
	preserveJoin := shouldPreserveJoinOutputs(state, plan)
	renderTokenUserData(ctx, &plan, labels)
	if preserveJoin {
		plan.JoinCommand = state.JoinCommand
		plan.CloudInitJoin = state.CloudInitJoin
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := client.RevokeToken(ctx, state.ID.ValueString()); err != nil && !fleetclient.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to revoke Kiri Fleet join token", err.Error())
	}
}
