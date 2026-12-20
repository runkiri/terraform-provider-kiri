package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = (*nodeConfigResource)(nil)

type nodeConfigResource struct{}

func NewNodeConfigResource() resource.Resource {
	return &nodeConfigResource{}
}

type nodeConfigModel struct {
	ID                 types.String `tfsdk:"id"`
	Endpoint           types.String `tfsdk:"endpoint"`
	CACertPEM          types.String `tfsdk:"ca_cert_pem"`
	ClientCertPEM      types.String `tfsdk:"client_cert_pem"`
	ClientKeyPEM       types.String `tfsdk:"client_key_pem"`
	CAFile             types.String `tfsdk:"ca_file"`
	ClientCertFile     types.String `tfsdk:"client_cert_file"`
	ClientKeyFile      types.String `tfsdk:"client_key_file"`
	ServerName         types.String `tfsdk:"server_name"`
	ConfigJSON         types.String `tfsdk:"config_json"`
	ConfirmTransaction types.Bool   `tfsdk:"confirm_transaction"`
	StageUpgradeImage  types.String `tfsdk:"stage_upgrade_image"`
	ConfigRevision     types.Int64  `tfsdk:"config_revision"`
	ActiveSlot         types.String `tfsdk:"active_slot"`
	ActiveImage        types.String `tfsdk:"active_image"`
	Hostname           types.String `tfsdk:"hostname"`
}

func (r *nodeConfigResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_config"
}

func (r *nodeConfigResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Applies declarative `kiri.node/v1` JSON configuration and optional A/B OS upgrades directly to a Kiri Linux node over mTLS `:7443` (works standalone without `kiri-fleetd`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Node endpoint identifier.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"endpoint": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Node mTLS endpoint (`host:port`, defaults to port `7443` if omitted).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"ca_cert_pem": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM-encoded node CA certificate. Provide either `ca_cert_pem` or `ca_file`.",
			},
			"client_cert_pem": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM-encoded admin client certificate for mTLS `:7443`. Provide either `client_cert_pem` or `client_cert_file`.",
			},
			"client_key_pem": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM-encoded admin client private key for mTLS `:7443`. Provide either `client_key_pem` or `client_key_file`.",
			},
			"ca_file": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path to the node CA certificate PEM file.",
			},
			"client_cert_file": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path to the admin client certificate PEM file.",
			},
			"client_key_file": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path to the admin client private key PEM file.",
			},
			"server_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional TLS SNI server name override when connecting by IP.",
			},
			"config_json": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Desired `kiri.node/v1` NodeConfig encoded as JSON (for example `jsonencode({ schema = \"kiri.node/v1\", hostname = \"node-1\", ... })`).",
			},
			"confirm_transaction": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Automatically confirm the configuration transaction after apply so the 90-second rollback watchdog commits it. Defaults to `true`.",
			},
			"stage_upgrade_image": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional OCI OS image reference to stage into the standby A/B slot via `StageUpgrade` when set or changed.",
			},
			"config_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Active configuration revision reported by `kiri-initd`.",
			},
			"active_slot": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Active A/B boot slot (`A` or `B`).",
			},
			"active_image": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Running OS image reported by `kiri-initd`.",
			},
			"hostname": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Hostname reported by `kiri-initd`.",
			},
		},
	}
}

func (m *nodeConfigModel) connAttrs() nodeConnectionAttrs {
	return nodeConnectionAttrs{
		Endpoint:      m.Endpoint,
		CACertPEM:     m.CACertPEM,
		ClientCertPEM: m.ClientCertPEM,
		ClientKeyPEM:  m.ClientKeyPEM,
		CAFile:        m.CAFile,
		ClientCert:    m.ClientCertFile,
		ClientKey:     m.ClientKeyFile,
		ServerName:    m.ServerName,
	}
}

func (r *nodeConfigResource) applyAndRefresh(ctx context.Context, plan *nodeConfigModel, prevUpgrade string) error {
	rawCfg := strings.TrimSpace(plan.ConfigJSON.ValueString())
	if !json.Valid([]byte(rawCfg)) {
		return fmt.Errorf("config_json must be valid JSON")
	}

	cli, err := buildNodeClient(plan.connAttrs())
	if err != nil {
		return err
	}

	applied, err := cli.ApplyConfigJSON(ctx, json.RawMessage(rawCfg), false)
	if err != nil {
		return err
	}

	if plan.ConfirmTransaction.ValueBool() {
		if _, err := cli.ConfirmTransaction(ctx); err != nil {
			return fmt.Errorf("confirm transaction: %w", err)
		}
	}

	wantUpgrade := strings.TrimSpace(plan.StageUpgradeImage.ValueString())
	if wantUpgrade != "" && wantUpgrade != prevUpgrade {
		if _, err := cli.StageUpgrade(ctx, wantUpgrade); err != nil {
			return fmt.Errorf("stage upgrade %q: %w", wantUpgrade, err)
		}
	}

	status, err := cli.GetStatus(ctx)
	if err != nil {
		return err
	}
	plan.ID = types.StringValue(plan.Endpoint.ValueString())
	if applied.Revision > status.ConfigRevision {
		plan.ConfigRevision = types.Int64Value(applied.Revision)
	} else {
		plan.ConfigRevision = types.Int64Value(status.ConfigRevision)
	}
	plan.ActiveSlot = types.StringValue(status.ActiveSlot)
	plan.ActiveImage = types.StringValue(status.Image)
	plan.Hostname = types.StringValue(status.Hostname)
	return nil
}

func (r *nodeConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodeConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyAndRefresh(ctx, &plan, ""); err != nil {
		resp.Diagnostics.AddError("Failed to apply Kiri node configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nodeConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cli, err := buildNodeClient(state.connAttrs())
	if err != nil {
		resp.Diagnostics.AddError("Invalid Kiri node connection", err.Error())
		return
	}

	status, err := cli.GetStatus(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kiri node status", err.Error())
		return
	}
	state.ConfigRevision = types.Int64Value(status.ConfigRevision)
	state.ActiveSlot = types.StringValue(status.ActiveSlot)
	state.ActiveImage = types.StringValue(status.Image)
	state.Hostname = types.StringValue(status.Hostname)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *nodeConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state nodeConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyAndRefresh(ctx, &plan, strings.TrimSpace(state.StageUpgradeImage.ValueString())); err != nil {
		resp.Diagnostics.AddError("Failed to update Kiri node configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeConfigResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	// Removing the Terraform resource stops managing the node's configuration without bricking the running OS.
}
