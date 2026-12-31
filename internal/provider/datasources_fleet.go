package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

// --- data.kiri_fleet ---

var (
	_ datasource.DataSource              = (*fleetDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*fleetDataSource)(nil)
)

type fleetDataSource struct {
	pd *ProviderData
}

func NewFleetDataSource() datasource.DataSource {
	return &fleetDataSource{}
}

type fleetOverviewModel struct {
	ID              types.String `tfsdk:"id"`
	FleetName       types.String `tfsdk:"fleet_name"`
	ControllerURL   types.String `tfsdk:"controller_url"`
	CAFingerprint   types.String `tfsdk:"ca_fingerprint"`
	MeshCIDR        types.String `tfsdk:"mesh_cidr"`
	LatestImage     types.String `tfsdk:"latest_image"`
	TotalMachines   types.Int64  `tfsdk:"total_machines"`
	PendingMachines types.Int64  `tfsdk:"pending_machines"`
	FreeMachines    types.Int64  `tfsdk:"free_machines"`
	ClusterMachines types.Int64  `tfsdk:"cluster_machines"`
	OfflineMachines types.Int64  `tfsdk:"offline_machines"`
	TotalClusters   types.Int64  `tfsdk:"total_clusters"`
	ActiveRollouts  types.Int64  `tfsdk:"active_rollouts"`
}

func (d *fleetDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet"
}

func (d *fleetDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads overview metadata from `kiri-fleetd` (`GET /api/v1/overview`), including `ca_fingerprint`, `controller_url`, `mesh_cidr`, `latest_image`, and machine/cluster counts.",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true},
			"fleet_name":       schema.StringAttribute{Computed: true},
			"controller_url":   schema.StringAttribute{Computed: true},
			"ca_fingerprint":   schema.StringAttribute{Computed: true},
			"mesh_cidr":        schema.StringAttribute{Computed: true},
			"latest_image":     schema.StringAttribute{Computed: true},
			"total_machines":   schema.Int64Attribute{Computed: true},
			"pending_machines": schema.Int64Attribute{Computed: true},
			"free_machines":    schema.Int64Attribute{Computed: true},
			"cluster_machines": schema.Int64Attribute{Computed: true},
			"offline_machines": schema.Int64Attribute{Computed: true},
			"total_clusters":   schema.Int64Attribute{Computed: true},
			"active_rollouts":  schema.Int64Attribute{Computed: true},
		},
	}
}

func (d *fleetDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *fleetDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	ov, err := client.Overview(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kiri Fleet overview", err.Error())
		return
	}

	state := fleetOverviewModel{
		ID:              types.StringValue(ov.FleetName),
		FleetName:       types.StringValue(ov.FleetName),
		ControllerURL:   types.StringValue(ov.ControllerURL),
		CAFingerprint:   types.StringValue(ov.CAFingerprint),
		MeshCIDR:        types.StringValue(ov.MeshCIDR),
		LatestImage:     types.StringValue(ov.LatestImage),
		TotalMachines:   types.Int64Value(ov.TotalMachines),
		PendingMachines: types.Int64Value(ov.PendingMachines),
		FreeMachines:    types.Int64Value(ov.FreeMachines),
		ClusterMachines: types.Int64Value(ov.ClusterMachines),
		OfflineMachines: types.Int64Value(ov.OfflineMachines),
		TotalClusters:   types.Int64Value(ov.TotalClusters),
		ActiveRollouts:  types.Int64Value(ov.ActiveRollouts),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// --- data.kiri_fleet_machines ---

var (
	_ datasource.DataSource              = (*fleetMachinesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*fleetMachinesDataSource)(nil)
)

type fleetMachinesDataSource struct {
	pd *ProviderData
}

func NewFleetMachinesDataSource() datasource.DataSource {
	return &fleetMachinesDataSource{}
}

type fleetMachineItemModel struct {
	ID          types.String `tfsdk:"id"`
	Hostname    types.String `tfsdk:"hostname"`
	PairingCode types.String `tfsdk:"pairing_code"`
	Arch        types.String `tfsdk:"arch"`
	OSImage     types.String `tfsdk:"os_image"`
	MeshIP      types.String `tfsdk:"mesh_ip"`
	State       types.String `tfsdk:"state"`
	Cluster     types.String `tfsdk:"cluster"`
	Role        types.String `tfsdk:"role"`
	Online      types.Bool   `tfsdk:"online"`
	Labels      types.Map    `tfsdk:"labels"`
}

type fleetMachinesModel struct {
	ID          types.String            `tfsdk:"id"`
	Labels      types.Map               `tfsdk:"labels"`
	State       types.String            `tfsdk:"state"`
	Cluster     types.String            `tfsdk:"cluster"`
	Hostnames   types.Set               `tfsdk:"hostnames"`
	WaitFor     types.Int64             `tfsdk:"wait_for"`
	WaitTimeout types.String            `tfsdk:"wait_timeout"`
	IDs         types.List              `tfsdk:"ids"`
	Machines    []fleetMachineItemModel `tfsdk:"machines"`
}

func (d *fleetMachinesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_machines"
}

func (d *fleetMachinesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists Kiri Machines registered in `kiri-fleetd`, with optional label/state/cluster/hostname filters and `wait_for` polling so Terraform automatically waits for freshly provisioned Hetzner/AWS/GCP/Proxmox VMs to enroll before creating a cluster.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"labels": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Return only machines containing all of these key-value labels.",
			},
			"state": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional state filter (`pending`, `free`, `running`, `upgrading`, `rolled-back`, `revoked`, `offline`).",
			},
			"cluster": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional cluster name filter.",
			},
			"hostnames": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional set of hostnames to match.",
			},
			"wait_for": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "When set to N > 0, poll `kiri-fleetd` until at least N matching machines are registered (useful with `depends_on = [hcloud_server.cp]` or `aws_instance.cp`).",
			},
			"wait_timeout": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Maximum duration to wait when `wait_for` is set. Defaults to `5m`.",
			},
			"ids": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Sorted list of matching Kiri Machine IDs (`km-...`), ready to pass into `kiri_fleet_cluster.control_plane` or `workers`.",
			},
			"machines": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Detailed inventory records for matching machines.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true},
						"hostname":     schema.StringAttribute{Computed: true},
						"pairing_code": schema.StringAttribute{Computed: true},
						"arch":         schema.StringAttribute{Computed: true},
						"os_image":     schema.StringAttribute{Computed: true},
						"mesh_ip":      schema.StringAttribute{Computed: true},
						"state":        schema.StringAttribute{Computed: true},
						"cluster":      schema.StringAttribute{Computed: true},
						"role":         schema.StringAttribute{Computed: true},
						"online":       schema.BoolAttribute{Computed: true},
						"labels":       schema.MapAttribute{Computed: true, ElementType: types.StringType},
					},
				},
			},
		},
	}
}

func (d *fleetMachinesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *fleetMachinesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg fleetMachinesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wantLabels := mapToStringMap(ctx, cfg.Labels, &resp.Diagnostics)
	wantHostsSlice := setToStringSlice(ctx, cfg.Hostnames, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	wantHosts := make(map[string]struct{}, len(wantHostsSlice))
	for _, h := range wantHostsSlice {
		wantHosts[h] = struct{}{}
	}
	wantState := strings.TrimSpace(cfg.State.ValueString())
	wantCluster := strings.TrimSpace(cfg.Cluster.ValueString())
	waitFor := cfg.WaitFor.ValueInt64()

	filter := func(all []fleetclient.KiriMachine) []fleetclient.KiriMachine {
		var out []fleetclient.KiriMachine
		for _, m := range all {
			if wantState != "" && m.State != wantState {
				continue
			}
			if wantCluster != "" && (m.Cluster == nil || *m.Cluster != wantCluster) {
				continue
			}
			if len(wantHosts) > 0 {
				if _, ok := wantHosts[m.Hostname]; !ok {
					continue
				}
			}
			labelsMatch := true
			for k, v := range wantLabels {
				actual, exists := m.Labels[k]
				if !exists || actual != v {
					labelsMatch = false
					break
				}
			}
			if !labelsMatch {
				continue
			}
			out = append(out, m)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Hostname != out[j].Hostname {
				return out[i].Hostname < out[j].Hostname
			}
			return out[i].ID < out[j].ID
		})
		return out
	}

	var matched []fleetclient.KiriMachine
	if waitFor > 0 {
		timeout, err := parseDurationOrDefault(cfg.WaitTimeout, 5*time.Minute)
		if err != nil {
			resp.Diagnostics.AddError("Invalid wait_timeout", err.Error())
			return
		}
		err = waitUntil(ctx, timeout, 2*time.Second, func(ctx context.Context) (bool, error) {
			all, listErr := client.ListMachines(ctx)
			if listErr != nil {
				return false, listErr
			}
			matched = filter(all)
			return int64(len(matched)) >= waitFor, nil
		})
		if err != nil {
			resp.Diagnostics.AddError(
				"Timed out waiting for Kiri Fleet machines",
				fmt.Sprintf("wanted %d matching machine(s), found %d: %s", waitFor, len(matched), err),
			)
			return
		}
	} else {
		all, err := client.ListMachines(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list Kiri Fleet machines", err.Error())
			return
		}
		matched = filter(all)
	}

	ids := make([]string, 0, len(matched))
	items := make([]fleetMachineItemModel, 0, len(matched))
	for _, m := range matched {
		ids = append(ids, m.ID)
		items = append(items, fleetMachineItemModel{
			ID:          types.StringValue(m.ID),
			Hostname:    types.StringValue(m.Hostname),
			PairingCode: types.StringValue(m.PairingCode),
			Arch:        types.StringValue(m.Arch),
			OSImage:     types.StringValue(m.OSImage),
			MeshIP:      types.StringValue(m.MeshIP),
			State:       types.StringValue(m.State),
			Cluster:     stringPtrValue(m.Cluster),
			Role:        stringPtrValue(m.Role),
			Online:      types.BoolValue(m.Online),
			Labels:      stringMapToTF(ctx, m.Labels, &resp.Diagnostics),
		})
	}

	cfg.ID = types.StringValue(strings.Join(ids, ","))
	cfg.IDs = stringSliceToList(ctx, ids, &resp.Diagnostics)
	cfg.Machines = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_fleet_cluster_kubeconfig ---

var (
	_ datasource.DataSource              = (*fleetClusterKubeconfigDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*fleetClusterKubeconfigDataSource)(nil)
)

type fleetClusterKubeconfigDataSource struct {
	pd *ProviderData
}

func NewFleetClusterKubeconfigDataSource() datasource.DataSource {
	return &fleetClusterKubeconfigDataSource{}
}

type fleetClusterKubeconfigModel struct {
	ID                   types.String `tfsdk:"id"`
	Cluster              types.String `tfsdk:"cluster"`
	Wait                 types.Bool   `tfsdk:"wait"`
	WaitTimeout          types.String `tfsdk:"wait_timeout"`
	KubeconfigRaw        types.String `tfsdk:"kubeconfig_raw"`
	Host                 types.String `tfsdk:"host"`
	ClusterCACertificate types.String `tfsdk:"cluster_ca_certificate"`
	ClientCertificate    types.String `tfsdk:"client_certificate"`
	ClientKey            types.String `tfsdk:"client_key"`
}

func (d *fleetClusterKubeconfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_cluster_kubeconfig"
}

func (d *fleetClusterKubeconfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Fetches a Kiri Fleet cluster's kubeconfig (`GET /api/v1/clusters/:name/kubeconfig`), optionally waiting until the control plane finishes bootstrapping, and parses `host` and PEM credentials for `provider \"kubernetes\"` / `provider \"helm\"`.",
		Attributes: map[string]schema.Attribute{
			"id":      schema.StringAttribute{Computed: true},
			"cluster": schema.StringAttribute{Required: true, MarkdownDescription: "Fleet cluster name."},
			"wait": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Poll until the kubeconfig is available (404/409 while control plane bootstraps). Defaults to `true`.",
			},
			"wait_timeout": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Maximum duration to wait for kubeconfig readiness. Defaults to `5m`.",
			},
			"kubeconfig_raw":         schema.StringAttribute{Computed: true, Sensitive: true},
			"host":                   schema.StringAttribute{Computed: true},
			"cluster_ca_certificate": schema.StringAttribute{Computed: true, Sensitive: true},
			"client_certificate":     schema.StringAttribute{Computed: true, Sensitive: true},
			"client_key":             schema.StringAttribute{Computed: true, Sensitive: true},
		},
	}
}

func (d *fleetClusterKubeconfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *fleetClusterKubeconfigDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg fleetClusterKubeconfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	shouldWait := true
	if !cfg.Wait.IsNull() && !cfg.Wait.IsUnknown() {
		shouldWait = cfg.Wait.ValueBool()
	}

	clusterName := cfg.Cluster.ValueString()
	var raw string
	if shouldWait {
		timeout, err := parseDurationOrDefault(cfg.WaitTimeout, 5*time.Minute)
		if err != nil {
			resp.Diagnostics.AddError("Invalid wait_timeout", err.Error())
			return
		}
		err = waitUntil(ctx, timeout, 2*time.Second, func(ctx context.Context) (bool, error) {
			kc, getErr := client.GetClusterKubeconfig(ctx, clusterName)
			if getErr != nil {
				if fleetclient.IsNotFound(getErr) {
					return false, nil
				}
				return false, getErr
			}
			if strings.TrimSpace(kc) == "" {
				return false, nil
			}
			raw = kc
			return true, nil
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to fetch cluster kubeconfig", err.Error())
			return
		}
	} else {
		kc, err := client.GetClusterKubeconfig(ctx, clusterName)
		if err != nil {
			resp.Diagnostics.AddError("Failed to fetch cluster kubeconfig", err.Error())
			return
		}
		raw = kc
	}

	parsed := fleetclient.ParseKubeconfig(raw)
	cfg.ID = types.StringValue(clusterName)
	cfg.KubeconfigRaw = types.StringValue(raw)
	cfg.Host = types.StringValue(parsed.Host)
	cfg.ClusterCACertificate = types.StringValue(parsed.ClusterCACertificate)
	cfg.ClientCertificate = types.StringValue(parsed.ClientCertificate)
	cfg.ClientKey = types.StringValue(parsed.ClientKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_fleet_machine_kiri_config ---

var (
	_ datasource.DataSource              = (*fleetMachineKiriConfigDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*fleetMachineKiriConfigDataSource)(nil)
)

type fleetMachineKiriConfigDataSource struct {
	pd *ProviderData
}

func NewFleetMachineKiriConfigDataSource() datasource.DataSource {
	return &fleetMachineKiriConfigDataSource{}
}

type fleetMachineKiriConfigModel struct {
	ID             types.String `tfsdk:"id"`
	MachineID      types.String `tfsdk:"machine_id"`
	Hostname       types.String `tfsdk:"hostname"`
	Addr           types.String `tfsdk:"addr"`
	MeshIP         types.String `tfsdk:"mesh_ip"`
	CACertPEM      types.String `tfsdk:"ca_cert_pem"`
	ClientCertPEM  types.String `tfsdk:"client_cert_pem"`
	ClientKeyPEM   types.String `tfsdk:"client_key_pem"`
	KiriConfigTOML types.String `tfsdk:"kiri_config_toml"`
}

func (d *fleetMachineKiriConfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_machine_kiri_config"
}

func (d *fleetMachineKiriConfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Exports short-lived mTLS client credentials (`GET /api/v1/machines/:id/kiri-config`) for a Fleet-managed Kiri Machine, ready to pass into `kiri_node_config`, `data.kiri_node_status`, or `kirictl`.",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true},
			"machine_id":       schema.StringAttribute{Required: true, MarkdownDescription: "Kiri Machine ID (`km-...`)."},
			"hostname":         schema.StringAttribute{Computed: true},
			"addr":             schema.StringAttribute{Computed: true, MarkdownDescription: "Node mTLS `:7443` address."},
			"mesh_ip":          schema.StringAttribute{Computed: true},
			"ca_cert_pem":      schema.StringAttribute{Computed: true, Sensitive: true},
			"client_cert_pem":  schema.StringAttribute{Computed: true, Sensitive: true},
			"client_key_pem":   schema.StringAttribute{Computed: true, Sensitive: true},
			"kiri_config_toml": schema.StringAttribute{Computed: true, Sensitive: true},
		},
	}
}

func (d *fleetMachineKiriConfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *fleetMachineKiriConfigDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg fleetMachineKiriConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	exported, err := client.ExportKiriConfig(ctx, cfg.MachineID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to export machine kiri-config", err.Error())
		return
	}

	cfg.ID = types.StringValue(exported.MachineID)
	cfg.Hostname = types.StringValue(exported.Hostname)
	cfg.Addr = types.StringValue(exported.Addr)
	cfg.MeshIP = types.StringValue(exported.MeshIP)
	cfg.CACertPEM = types.StringValue(exported.CACertPEM)
	cfg.ClientCertPEM = types.StringValue(exported.ClientCertPEM)
	cfg.ClientKeyPEM = types.StringValue(exported.ClientKeyPEM)
	cfg.KiriConfigTOML = types.StringValue(exported.KiriConfigTOML)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
