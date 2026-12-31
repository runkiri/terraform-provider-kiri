package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
	"github.com/canestack/terraform-provider-kiri/internal/userdata"
)

// --- data.kiri_node_userdata ---

var _ datasource.DataSource = (*nodeUserdataDataSource)(nil)

type nodeUserdataDataSource struct{}

func NewNodeUserdataDataSource() datasource.DataSource {
	return &nodeUserdataDataSource{}
}

type nodeUserdataModel struct {
	ID               types.String `tfsdk:"id"`
	Version          types.String `tfsdk:"version"`
	Arch             types.String `tfsdk:"arch"`
	FleetURL         types.String `tfsdk:"fleet_url"`
	CAFingerprint    types.String `tfsdk:"ca_fingerprint"`
	JoinToken        types.String `tfsdk:"join_token"`
	Hostname         types.String `tfsdk:"hostname"`
	Endpoint         types.String `tfsdk:"endpoint"`
	MeshPort         types.Int64  `tfsdk:"mesh_port"`
	LanIface         types.String `tfsdk:"lan_iface"`
	LanIP            types.String `tfsdk:"lan_ip"`
	Labels           types.Map    `tfsdk:"labels"`
	UserData         types.String `tfsdk:"user_data"`
	UserDataTOML     types.String `tfsdk:"user_data_toml"`
	UserDataBase64   types.String `tfsdk:"user_data_base64"`
	JoinCommand      types.String `tfsdk:"join_command"`
	CloudInitJoin    types.String `tfsdk:"cloud_init_join"`
	CloudRawGzURL    types.String `tfsdk:"cloud_raw_gz_url"`
	ISOURL           types.String `tfsdk:"iso_url"`
	BundleURL        types.String `tfsdk:"bundle_url"`
	ManifestURL      types.String `tfsdk:"manifest_url"`
	VHDURL           types.String `tfsdk:"vhd_url"`
	ChecksumsURL     types.String `tfsdk:"checksums_url"`
	InstallScriptURL types.String `tfsdk:"install_script_url"`
}

func (d *nodeUserdataDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_userdata"
}

func (d *nodeUserdataDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Pure local generator (requires no Fleet connection) that renders verified Kiri Linux cloud bootstrap `user_data` (for Hetzner, AWS IMDSv2, GCP, DigitalOcean, Azure, and Proxmox NoCloud) and official Kiri Linux release image URLs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Deterministic identifier (`<version>-<arch>`).",
			},
			"version": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Kiri Linux release tag (defaults to `" + userdata.DefaultReleaseVersion + "`).",
			},
			"arch": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Target CPU architecture: `x86_64`, `amd64`, `aarch64`, or `arm64`. Defaults to `x86_64`.",
				Validators:          []validator.String{stringvalidator.OneOf("x86_64", "amd64", "aarch64", "arm64")},
			},
			"fleet_url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Fleet controller URL (`kiri.fleet=`) for nodes that should enroll into `kiri-fleetd` on first boot.",
			},
			"ca_fingerprint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "64-character SHA-256 Fleet CA fingerprint (`kiri.ca_fp=`).",
			},
			"join_token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Fleet join token (`kiri.join=`).",
			},
			"hostname": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional node hostname (`kiri.hostname=`).",
			},
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional WireGuard UDP endpoint (`kiri.endpoint=ip:port`).",
			},
			"mesh_port": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Optional WireGuard UDP listen port (`kiri.mesh_port=`).",
			},
			"lan_iface": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional LAN interface name (`kiri.lan_iface=`).",
			},
			"lan_ip": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional static LAN IP/CIDR (`kiri.lan_ip=`).",
			},
			"labels": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional key-value labels (`kiri.labels=k1=v1,k2=v2`).",
			},
			"user_data": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Key-value Kiri Linux `user_data` ready for Hetzner, AWS EC2, GCP, DigitalOcean, and Proxmox NoCloud.",
			},
			"user_data_toml": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Equivalent `[fleet]` TOML `user_data`.",
			},
			"user_data_base64": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Base64-encoded `user_data` ready for Azure `custom_data`.",
			},
			"join_command": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "In-place Linux host join command (`install.sh join`) when `fleet_url`, `ca_fingerprint`, and `join_token` are set. Uses `hostname`, `mesh_port`, `labels`, and `version` (`endpoint`, `lan_iface`, and `lan_ip` apply only to immutable Kiri OS `user_data`).",
			},
			"cloud_init_join": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Ready-to-pass `#cloud-config` YAML for stock Ubuntu/Debian cloud VMs to join Kiri Fleet and Kiri Hive in place. Uses `hostname`, `mesh_port`, `labels`, and `version`.",
			},
			"cloud_raw_gz_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Official Kiri Linux `cloud.raw.gz` download URL for the requested version and arch (hybrid Legacy BIOS + UEFI on `x86_64`, UEFI on `aarch64`).",
			},
			"iso_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Official Kiri Linux hybrid Legacy BIOS + UEFI ISO download URL.",
			},
			"bundle_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Official Kiri Linux A/B OTA release bundle (`.tar.gz`) download URL.",
			},
			"manifest_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Official Kiri Linux release manifest (`.json`) URL.",
			},
			"vhd_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Kiri Linux Azure Gen2 `.vhd.gz` download URL (only published for releases that include an `-azure.vhd.gz` asset; not published in `v0.4.0-alpha.3`).",
			},
			"checksums_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Official `SHA256SUMS` URL for release verification.",
			},
			"install_script_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Pinned `scripts/install.sh` URL for the requested Kiri Linux release tag.",
			},
		},
	}
}

func (d *nodeUserdataDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg nodeUserdataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	labels := mapToStringMap(ctx, cfg.Labels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	arts := userdata.Artifacts(cfg.Version.ValueString(), cfg.Arch.ValueString())
	rendered := userdata.Render(userdata.Params{
		Version:       arts.Version,
		FleetURL:      cfg.FleetURL.ValueString(),
		CAFingerprint: cfg.CAFingerprint.ValueString(),
		JoinToken:     cfg.JoinToken.ValueString(),
		Hostname:      cfg.Hostname.ValueString(),
		Endpoint:      cfg.Endpoint.ValueString(),
		MeshPort:      cfg.MeshPort.ValueInt64(),
		LanIface:      cfg.LanIface.ValueString(),
		LanIP:         cfg.LanIP.ValueString(),
		Labels:        labels,
	})

	cfg.ID = types.StringValue(arts.Version + "-" + arts.Arch)
	cfg.Version = types.StringValue(arts.Version)
	cfg.Arch = types.StringValue(arts.Arch)
	cfg.UserData = types.StringValue(rendered.KV)
	cfg.UserDataTOML = types.StringValue(rendered.TOML)
	cfg.UserDataBase64 = types.StringValue(rendered.Base64)
	cfg.JoinCommand = types.StringValue(rendered.JoinCommand)
	cfg.CloudInitJoin = types.StringValue(rendered.CloudInitJoin)
	cfg.CloudRawGzURL = types.StringValue(arts.CloudRawGzURL)
	cfg.ISOURL = types.StringValue(arts.ISOURL)
	cfg.BundleURL = types.StringValue(arts.BundleURL)
	cfg.ManifestURL = types.StringValue(arts.ManifestURL)
	cfg.VHDURL = types.StringValue(arts.VHDURL)
	cfg.ChecksumsURL = types.StringValue(arts.ChecksumsURL)
	cfg.InstallScriptURL = types.StringValue(arts.InstallScriptURL)

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_node_status ---

var _ datasource.DataSource = (*nodeStatusDataSource)(nil)

type nodeStatusDataSource struct{}

func NewNodeStatusDataSource() datasource.DataSource {
	return &nodeStatusDataSource{}
}

type nodeStatusModel struct {
	ID             types.String `tfsdk:"id"`
	Endpoint       types.String `tfsdk:"endpoint"`
	CACertPEM      types.String `tfsdk:"ca_cert_pem"`
	ClientCertPEM  types.String `tfsdk:"client_cert_pem"`
	ClientKeyPEM   types.String `tfsdk:"client_key_pem"`
	CAFile         types.String `tfsdk:"ca_file"`
	ClientCertFile types.String `tfsdk:"client_cert_file"`
	ClientKeyFile  types.String `tfsdk:"client_key_file"`
	ServerName     types.String `tfsdk:"server_name"`
	Hostname       types.String `tfsdk:"hostname"`
	Image          types.String `tfsdk:"image"`
	ActiveSlot     types.String `tfsdk:"active_slot"`
	BootState      types.String `tfsdk:"boot_state"`
	ConfigRevision types.Int64  `tfsdk:"config_revision"`
	KernelVersion  types.String `tfsdk:"kernel_version"`
	Arch           types.String `tfsdk:"arch"`
	CPUCores       types.Int64  `tfsdk:"cpu_cores"`
	MemTotalKiB    types.Int64  `tfsdk:"mem_total_kib"`
	StateEncrypted types.Bool   `tfsdk:"state_encrypted"`
	TPM2Present    types.Bool   `tfsdk:"tpm2_present"`
}

func (d *nodeStatusDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_status"
}

func (d *nodeStatusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Queries live `NodeStatus` directly from a Kiri Linux node over mTLS `:7443` (works standalone without `kiri-fleetd`).",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true},
			"endpoint":         schema.StringAttribute{Required: true, MarkdownDescription: "Node mTLS endpoint (`host:port`, defaults to port `7443`)."},
			"ca_cert_pem":      schema.StringAttribute{Optional: true, Sensitive: true},
			"client_cert_pem":  schema.StringAttribute{Optional: true, Sensitive: true},
			"client_key_pem":   schema.StringAttribute{Optional: true, Sensitive: true},
			"ca_file":          schema.StringAttribute{Optional: true},
			"client_cert_file": schema.StringAttribute{Optional: true},
			"client_key_file":  schema.StringAttribute{Optional: true},
			"server_name":      schema.StringAttribute{Optional: true},
			"hostname":         schema.StringAttribute{Computed: true},
			"image":            schema.StringAttribute{Computed: true},
			"active_slot":      schema.StringAttribute{Computed: true},
			"boot_state":       schema.StringAttribute{Computed: true},
			"config_revision":  schema.Int64Attribute{Computed: true},
			"kernel_version":   schema.StringAttribute{Computed: true},
			"arch":             schema.StringAttribute{Computed: true},
			"cpu_cores":        schema.Int64Attribute{Computed: true},
			"mem_total_kib":    schema.Int64Attribute{Computed: true},
			"state_encrypted":  schema.BoolAttribute{Computed: true},
			"tpm2_present":     schema.BoolAttribute{Computed: true},
		},
	}
}

func (d *nodeStatusDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg nodeStatusModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cli, err := buildNodeClient(nodeConnectionAttrs{
		Endpoint:      cfg.Endpoint,
		CACertPEM:     cfg.CACertPEM,
		ClientCertPEM: cfg.ClientCertPEM,
		ClientKeyPEM:  cfg.ClientKeyPEM,
		CAFile:        cfg.CAFile,
		ClientCert:    cfg.ClientCertFile,
		ClientKey:     cfg.ClientKeyFile,
		ServerName:    cfg.ServerName,
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid Kiri node connection", err.Error())
		return
	}

	st, err := cli.GetStatus(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to query Kiri node status", err.Error())
		return
	}

	cfg.ID = types.StringValue(cfg.Endpoint.ValueString())
	cfg.Hostname = types.StringValue(st.Hostname)
	cfg.Image = types.StringValue(st.Image)
	cfg.ActiveSlot = types.StringValue(st.ActiveSlot)
	cfg.BootState = types.StringValue(st.BootState.State)
	cfg.ConfigRevision = types.Int64Value(st.ConfigRevision)
	cfg.KernelVersion = types.StringValue(st.Telemetry.KernelVersion)
	cfg.Arch = types.StringValue(st.Telemetry.Arch)
	cfg.CPUCores = types.Int64Value(st.Telemetry.CPUCores)
	cfg.MemTotalKiB = types.Int64Value(st.Telemetry.MemTotalKiB)
	cfg.StateEncrypted = types.BoolValue(st.Telemetry.StateEncrypted)
	cfg.TPM2Present = types.BoolValue(st.Telemetry.TPM2Present)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_node_kubeconfig ---

var _ datasource.DataSource = (*nodeKubeconfigDataSource)(nil)

type nodeKubeconfigDataSource struct{}

func NewNodeKubeconfigDataSource() datasource.DataSource {
	return &nodeKubeconfigDataSource{}
}

type nodeKubeconfigModel struct {
	ID                   types.String `tfsdk:"id"`
	Endpoint             types.String `tfsdk:"endpoint"`
	CACertPEM            types.String `tfsdk:"ca_cert_pem"`
	ClientCertPEM        types.String `tfsdk:"client_cert_pem"`
	ClientKeyPEM         types.String `tfsdk:"client_key_pem"`
	CAFile               types.String `tfsdk:"ca_file"`
	ClientCertFile       types.String `tfsdk:"client_cert_file"`
	ClientKeyFile        types.String `tfsdk:"client_key_file"`
	ServerName           types.String `tfsdk:"server_name"`
	KubeconfigRaw        types.String `tfsdk:"kubeconfig_raw"`
	Host                 types.String `tfsdk:"host"`
	ClusterCACertificate types.String `tfsdk:"cluster_ca_certificate"`
	ClientCertificate    types.String `tfsdk:"client_certificate"`
	ClientKey            types.String `tfsdk:"client_key"`
}

func (d *nodeKubeconfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_kubeconfig"
}

func (d *nodeKubeconfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Fetches the k3s kubeconfig directly from a Kiri Linux control-plane node over mTLS `:7443` and parses `host` and PEM credentials for `provider \"kubernetes\"` / `provider \"helm\"`.",
		Attributes: map[string]schema.Attribute{
			"id":                     schema.StringAttribute{Computed: true},
			"endpoint":               schema.StringAttribute{Required: true, MarkdownDescription: "Node mTLS endpoint (`host:port`, defaults to port `7443`)."},
			"ca_cert_pem":            schema.StringAttribute{Optional: true, Sensitive: true},
			"client_cert_pem":        schema.StringAttribute{Optional: true, Sensitive: true},
			"client_key_pem":         schema.StringAttribute{Optional: true, Sensitive: true},
			"ca_file":                schema.StringAttribute{Optional: true},
			"client_cert_file":       schema.StringAttribute{Optional: true},
			"client_key_file":        schema.StringAttribute{Optional: true},
			"server_name":            schema.StringAttribute{Optional: true},
			"kubeconfig_raw":         schema.StringAttribute{Computed: true, Sensitive: true},
			"host":                   schema.StringAttribute{Computed: true},
			"cluster_ca_certificate": schema.StringAttribute{Computed: true, Sensitive: true},
			"client_certificate":     schema.StringAttribute{Computed: true, Sensitive: true},
			"client_key":             schema.StringAttribute{Computed: true, Sensitive: true},
		},
	}
}

func (d *nodeKubeconfigDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg nodeKubeconfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cli, err := buildNodeClient(nodeConnectionAttrs{
		Endpoint:      cfg.Endpoint,
		CACertPEM:     cfg.CACertPEM,
		ClientCertPEM: cfg.ClientCertPEM,
		ClientKeyPEM:  cfg.ClientKeyPEM,
		CAFile:        cfg.CAFile,
		ClientCert:    cfg.ClientCertFile,
		ClientKey:     cfg.ClientKeyFile,
		ServerName:    cfg.ServerName,
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid Kiri node connection", err.Error())
		return
	}

	raw, err := cli.GetKubeconfig(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to fetch kubeconfig from Kiri node", err.Error())
		return
	}

	parsed := fleetclient.ParseKubeconfig(raw)
	cfg.ID = types.StringValue(cfg.Endpoint.ValueString())
	cfg.KubeconfigRaw = types.StringValue(raw)
	cfg.Host = types.StringValue(parsed.Host)
	cfg.ClusterCACertificate = types.StringValue(parsed.ClusterCACertificate)
	cfg.ClientCertificate = types.StringValue(parsed.ClientCertificate)
	cfg.ClientKey = types.StringValue(parsed.ClientKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
