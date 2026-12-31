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

// --- data.kiri_hive ---

var (
	_ datasource.DataSource              = (*hiveDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*hiveDataSource)(nil)
)

type hiveDataSource struct {
	pd *ProviderData
}

func NewHiveDataSource() datasource.DataSource {
	return &hiveDataSource{}
}

type hiveReadModel struct {
	ID               types.String            `tfsdk:"id"`
	Name             types.String            `tfsdk:"name"`
	ActiveRevision   types.Int64             `tfsdk:"active_revision"`
	LatestRevision   types.Int64             `tfsdk:"latest_revision"`
	PreviousRevision types.Int64             `tfsdk:"previous_revision"`
	RollingRevision  types.Int64             `tfsdk:"rolling_revision"`
	Status           types.String            `tfsdk:"status"`
	RunningTasks     types.Int64             `tfsdk:"running_tasks"`
	TotalTasks       types.Int64             `tfsdk:"total_tasks"`
	Domains          types.List              `tfsdk:"domains"`
	Tasks            []hiveTaskSummaryModel  `tfsdk:"tasks"`
	Routes           []hiveRouteSummaryModel `tfsdk:"routes"`
}

func (d *hiveDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive"
}

func (d *hiveDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the live status, revisions, tasks, and published `kiri-edge` routes of a deployed Kiri Hive (`GET /api/v1/hives/{name}`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the Kiri Hive to inspect.",
			},
			"active_revision":   schema.Int64Attribute{Computed: true},
			"latest_revision":   schema.Int64Attribute{Computed: true},
			"previous_revision": schema.Int64Attribute{Computed: true},
			"rolling_revision":  schema.Int64Attribute{Computed: true},
			"status":            schema.StringAttribute{Computed: true},
			"running_tasks":     schema.Int64Attribute{Computed: true},
			"total_tasks":       schema.Int64Attribute{Computed: true},
			"domains":           schema.ListAttribute{Computed: true, ElementType: types.StringType},
			"tasks": schema.ListNestedAttribute{
				Computed: true,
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
				Computed: true,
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

func (d *hiveDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *hiveDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg hiveReadModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	detail, err := client.GetHive(ctx, cfg.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kiri Hive", err.Error())
		return
	}

	running, domains, taskModels, routeModels := buildHiveTaskAndRouteModels(ctx, detail, &resp.Diagnostics)
	cfg.ID = types.StringValue(detail.Hive.Name)
	cfg.Name = types.StringValue(detail.Hive.Name)
	cfg.ActiveRevision = types.Int64Value(detail.Hive.ActiveRevision)
	cfg.LatestRevision = types.Int64Value(detail.Hive.LatestRevision())
	cfg.PreviousRevision = int64PtrValue(detail.Hive.PreviousRevision)
	cfg.RollingRevision = int64PtrValue(detail.Hive.RollingRevision)
	cfg.Status = types.StringValue(detail.Hive.Status)
	cfg.RunningTasks = types.Int64Value(running)
	cfg.TotalTasks = types.Int64Value(int64(len(taskModels)))
	cfg.Domains = stringSliceToList(ctx, domains, &resp.Diagnostics)
	cfg.Tasks = taskModels
	cfg.Routes = routeModels

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_hive_nodes ---

var (
	_ datasource.DataSource              = (*hiveNodesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*hiveNodesDataSource)(nil)
)

type hiveNodesDataSource struct {
	pd *ProviderData
}

func NewHiveNodesDataSource() datasource.DataSource {
	return &hiveNodesDataSource{}
}

type hiveGPUModel struct {
	PhysicalID types.String `tfsdk:"physical_id"`
	CDIID      types.String `tfsdk:"cdi_id"`
	Vendor     types.String `tfsdk:"vendor"`
	Model      types.String `tfsdk:"model"`
	VRAMMiB    types.Int64  `tfsdk:"vram_mib"`
	HooksFree  types.Bool   `tfsdk:"hooks_free"`
	VFIOBound  types.Bool   `tfsdk:"vfio_bound"`
}

type hiveNodeItemModel struct {
	MachineID          types.String   `tfsdk:"machine_id"`
	Approved           types.Bool     `tfsdk:"approved"`
	Cordoned           types.Bool     `tfsdk:"cordoned"`
	Healthy            types.Bool     `tfsdk:"healthy"`
	LeaseExpiresAtMs   types.Int64    `tfsdk:"lease_expires_at_ms"`
	Arch               types.String   `tfsdk:"arch"`
	CPUMillicoresTotal types.Int64    `tfsdk:"cpu_millicores_total"`
	MemoryMiBTotal     types.Int64    `tfsdk:"memory_mib_total"`
	Labels             types.Map      `tfsdk:"labels"`
	GPUs               []hiveGPUModel `tfsdk:"gpus"`
}

type hiveNodesModel struct {
	ID              types.String        `tfsdk:"id"`
	Labels          types.Map           `tfsdk:"labels"`
	Arch            types.String        `tfsdk:"arch"`
	HealthyOnly     types.Bool          `tfsdk:"healthy_only"`
	ApprovedOnly    types.Bool          `tfsdk:"approved_only"`
	ExcludeCordoned types.Bool          `tfsdk:"exclude_cordoned"`
	WaitFor         types.Int64         `tfsdk:"wait_for"`
	WaitTimeout     types.String        `tfsdk:"wait_timeout"`
	IDs             types.List          `tfsdk:"ids"`
	Nodes           []hiveNodeItemModel `tfsdk:"nodes"`
}

func (d *hiveNodesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive_nodes"
}

func (d *hiveNodesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists Kiri Hive worker nodes currently registered via `/v1/hive/worker/sync` (`GET /api/v1/hive-nodes`), with optional label/arch/health filters and `wait_for` polling so Terraform waits for freshly provisioned Hetzner/AWS/GCP workers to become schedulable before deploying a `kiri_hive` (and exposes `ids[0]` for stateful `x-kiri.node` pinning).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"labels": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Return only worker nodes containing all of these key-value labels.",
			},
			"arch": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional CPU architecture filter (for example `amd64` or `arm64`).",
			},
			"healthy_only": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "When `true`, return only healthy worker nodes.",
			},
			"approved_only": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "When `true`, return only approved worker nodes.",
			},
			"exclude_cordoned": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "When `true`, exclude cordoned worker nodes.",
			},
			"wait_for": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "When set to N > 0, poll `kiri-fleetd` until at least N matching Hive worker nodes are registered and pass the filters.",
			},
			"wait_timeout": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Maximum duration to wait when `wait_for` is set. Defaults to `5m`.",
			},
			"ids": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Sorted list of matching worker machine IDs (`km-...`), ready to reference in Compose `x-kiri.node` for stateful volumes.",
			},
			"nodes": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Detailed capacity, health, label, and GPU inventory for matching Hive worker nodes.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"machine_id":           schema.StringAttribute{Computed: true},
						"approved":             schema.BoolAttribute{Computed: true},
						"cordoned":             schema.BoolAttribute{Computed: true},
						"healthy":              schema.BoolAttribute{Computed: true},
						"lease_expires_at_ms":  schema.Int64Attribute{Computed: true},
						"arch":                 schema.StringAttribute{Computed: true},
						"cpu_millicores_total": schema.Int64Attribute{Computed: true},
						"memory_mib_total":     schema.Int64Attribute{Computed: true},
						"labels":               schema.MapAttribute{Computed: true, ElementType: types.StringType},
						"gpus": schema.ListNestedAttribute{
							Computed: true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"physical_id": schema.StringAttribute{Computed: true},
									"cdi_id":      schema.StringAttribute{Computed: true},
									"vendor":      schema.StringAttribute{Computed: true},
									"model":       schema.StringAttribute{Computed: true},
									"vram_mib":    schema.Int64Attribute{Computed: true},
									"hooks_free":  schema.BoolAttribute{Computed: true},
									"vfio_bound":  schema.BoolAttribute{Computed: true},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *hiveNodesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *hiveNodesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg hiveNodesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wantLabels := mapToStringMap(ctx, cfg.Labels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	wantArch := strings.ToLower(strings.TrimSpace(cfg.Arch.ValueString()))
	healthyOnly := cfg.HealthyOnly.ValueBool()
	approvedOnly := cfg.ApprovedOnly.ValueBool()
	excludeCordoned := cfg.ExcludeCordoned.ValueBool()
	waitFor := cfg.WaitFor.ValueInt64()

	filter := func(all []fleetclient.HiveNodeInfo) []fleetclient.HiveNodeInfo {
		var out []fleetclient.HiveNodeInfo
		for _, n := range all {
			if healthyOnly && !n.Healthy {
				continue
			}
			if approvedOnly && !n.Approved {
				continue
			}
			if excludeCordoned && n.Cordoned {
				continue
			}
			if wantArch != "" && strings.ToLower(n.Arch) != wantArch {
				continue
			}
			ok := true
			for k, v := range wantLabels {
				actual, exists := n.Labels[k]
				if !exists || actual != v {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			out = append(out, n)
		}
		sort.Slice(out, func(i, j int) bool {
			return out[i].MachineID < out[j].MachineID
		})
		return out
	}

	var matched []fleetclient.HiveNodeInfo
	if waitFor > 0 {
		timeout, err := parseDurationOrDefault(cfg.WaitTimeout, 5*time.Minute)
		if err != nil {
			resp.Diagnostics.AddError("Invalid wait_timeout", err.Error())
			return
		}
		var lastTransient error
		err = waitUntil(ctx, timeout, 2*time.Second, func(ctx context.Context) (bool, error) {
			all, listErr := client.ListHiveNodes(ctx)
			if listErr != nil {
				if fleetclient.IsTransient(listErr) {
					lastTransient = listErr
					return false, nil
				}
				return false, listErr
			}
			lastTransient = nil
			matched = filter(all)
			return int64(len(matched)) >= waitFor, nil
		})
		if err != nil {
			detail := err.Error()
			if lastTransient != nil {
				detail = fmt.Sprintf("%s (last poll error: %v)", detail, lastTransient)
			}
			resp.Diagnostics.AddError(
				"Timed out waiting for Kiri Hive worker nodes",
				fmt.Sprintf("wanted %d matching worker node(s), found %d: %s", waitFor, len(matched), detail),
			)
			return
		}
	} else {
		all, err := client.ListHiveNodes(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list Kiri Hive worker nodes", err.Error())
			return
		}
		matched = filter(all)
	}

	ids := make([]string, 0, len(matched))
	items := make([]hiveNodeItemModel, 0, len(matched))
	for _, n := range matched {
		ids = append(ids, n.MachineID)
		gpus := make([]hiveGPUModel, 0, len(n.GPUs))
		for _, g := range n.GPUs {
			gpus = append(gpus, hiveGPUModel{
				PhysicalID: types.StringValue(g.PhysicalID),
				CDIID:      types.StringValue(g.CDIID),
				Vendor:     types.StringValue(g.Vendor),
				Model:      types.StringValue(g.Model),
				VRAMMiB:    int64PtrValue(g.VRAMMiB),
				HooksFree:  types.BoolValue(g.HooksFree),
				VFIOBound:  types.BoolValue(g.VFIOBound),
			})
		}
		items = append(items, hiveNodeItemModel{
			MachineID:          types.StringValue(n.MachineID),
			Approved:           types.BoolValue(n.Approved),
			Cordoned:           types.BoolValue(n.Cordoned),
			Healthy:            types.BoolValue(n.Healthy),
			LeaseExpiresAtMs:   types.Int64Value(n.LeaseExpiresAtMs),
			Arch:               types.StringValue(n.Arch),
			CPUMillicoresTotal: types.Int64Value(n.CPUMillicoresTotal),
			MemoryMiBTotal:     types.Int64Value(n.MemoryMiBTotal),
			Labels:             stringMapToTF(ctx, n.Labels, &resp.Diagnostics),
			GPUs:               gpus,
		})
	}

	cfg.ID = types.StringValue(strings.Join(ids, ","))
	cfg.IDs = stringSliceToList(ctx, ids, &resp.Diagnostics)
	cfg.Nodes = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_hive_routes ---

var (
	_ datasource.DataSource              = (*hiveRoutesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*hiveRoutesDataSource)(nil)
)

type hiveRoutesDataSource struct {
	pd *ProviderData
}

func NewHiveRoutesDataSource() datasource.DataSource {
	return &hiveRoutesDataSource{}
}

type hiveRouteBackendModel struct {
	TaskID    types.String `tfsdk:"task_id"`
	MachineID types.String `tfsdk:"machine_id"`
	Address   types.String `tfsdk:"address"`
	Port      types.Int64  `tfsdk:"port"`
}

type hivePublishedRouteModel struct {
	Hive          types.String            `tfsdk:"hive"`
	Service       types.String            `tfsdk:"service"`
	Host          types.String            `tfsdk:"host"`
	Port          types.Int64             `tfsdk:"port"`
	TLS           types.String            `tfsdk:"tls"`
	ProxyProtocol types.Bool              `tfsdk:"proxy_protocol"`
	Backends      []hiveRouteBackendModel `tfsdk:"backends"`
}

type hiveRoutesModel struct {
	ID              types.String              `tfsdk:"id"`
	Hive            types.String              `tfsdk:"hive"`
	Service         types.String              `tfsdk:"service"`
	Generation      types.Int64               `tfsdk:"generation"`
	AckedGeneration types.Int64               `tfsdk:"acked_generation"`
	Routes          []hivePublishedRouteModel `tfsdk:"routes"`
}

func (d *hiveRoutesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive_routes"
}

func (d *hiveRoutesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the authoritative `kiri-edge` published ingress route table (`GET /api/v1/hive-routes`), optionally filtered by `hive` or `service`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"hive": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Hive name filter.",
			},
			"service": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional service name filter.",
			},
			"generation": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Monotonically increasing route table generation published by `kiri-fleetd`.",
			},
			"acked_generation": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Lowest route generation acknowledged by all live `kiri-edge` nodes.",
			},
			"routes": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Published HTTP/HTTPS routes and their healthy WireGuard mesh backends.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"hive":           schema.StringAttribute{Computed: true},
						"service":        schema.StringAttribute{Computed: true},
						"host":           schema.StringAttribute{Computed: true},
						"port":           schema.Int64Attribute{Computed: true},
						"tls":            schema.StringAttribute{Computed: true},
						"proxy_protocol": schema.BoolAttribute{Computed: true},
						"backends": schema.ListNestedAttribute{
							Computed: true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"task_id":    schema.StringAttribute{Computed: true},
									"machine_id": schema.StringAttribute{Computed: true},
									"address":    schema.StringAttribute{Computed: true},
									"port":       schema.Int64Attribute{Computed: true},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *hiveRoutesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *hiveRoutesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg hiveRoutesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tbl, err := client.GetHiveRoutes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kiri Hive routes", err.Error())
		return
	}

	wantHive := strings.TrimSpace(cfg.Hive.ValueString())
	wantService := strings.TrimSpace(cfg.Service.ValueString())

	filtered := make([]fleetclient.HivePublishedRoute, 0, len(tbl.Routes))
	for _, rt := range tbl.Routes {
		if wantHive != "" && rt.Hive != wantHive {
			continue
		}
		if wantService != "" && rt.Service != wantService {
			continue
		}
		filtered = append(filtered, rt)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Domain.Host != filtered[j].Domain.Host {
			return filtered[i].Domain.Host < filtered[j].Domain.Host
		}
		if filtered[i].Hive != filtered[j].Hive {
			return filtered[i].Hive < filtered[j].Hive
		}
		return filtered[i].Service < filtered[j].Service
	})

	routes := make([]hivePublishedRouteModel, 0, len(filtered))
	for _, rt := range filtered {
		backends := make([]hiveRouteBackendModel, 0, len(rt.Backends))
		for _, b := range rt.Backends {
			backends = append(backends, hiveRouteBackendModel{
				TaskID:    types.StringValue(b.TaskID),
				MachineID: types.StringValue(b.MachineID),
				Address:   types.StringValue(b.Address),
				Port:      types.Int64Value(b.Port),
			})
		}
		routes = append(routes, hivePublishedRouteModel{
			Hive:          types.StringValue(rt.Hive),
			Service:       types.StringValue(rt.Service),
			Host:          types.StringValue(rt.Domain.Host),
			Port:          types.Int64Value(rt.Domain.Port),
			TLS:           types.StringValue(rt.Domain.TLS),
			ProxyProtocol: types.BoolValue(rt.Domain.ProxyProtocol),
			Backends:      backends,
		})
	}

	cfg.ID = types.StringValue(fmt.Sprintf("gen-%d", tbl.Generation))
	cfg.Generation = types.Int64Value(tbl.Generation)
	cfg.AckedGeneration = types.Int64Value(tbl.AckedGeneration)
	cfg.Routes = routes
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// --- data.kiri_hive_secrets ---

var (
	_ datasource.DataSource              = (*hiveSecretsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*hiveSecretsDataSource)(nil)
)

type hiveSecretsDataSource struct {
	pd *ProviderData
}

func NewHiveSecretsDataSource() datasource.DataSource {
	return &hiveSecretsDataSource{}
}

type hiveSecretItemModel struct {
	Name        types.String `tfsdk:"name"`
	Version     types.Int64  `tfsdk:"version"`
	Digest      types.String `tfsdk:"digest"`
	ByteLen     types.Int64  `tfsdk:"byte_len"`
	UpdatedAtMs types.Int64  `tfsdk:"updated_at_ms"`
}

type hiveSecretsModel struct {
	ID      types.String          `tfsdk:"id"`
	Names   types.List            `tfsdk:"names"`
	Secrets []hiveSecretItemModel `tfsdk:"secrets"`
}

func (d *hiveSecretsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive_secrets"
}

func (d *hiveSecretsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists Kiri Hive secret metadata from `kiri-fleetd` (`GET /api/v1/secrets`). Never returns secret plaintext or ciphertext.",
		Attributes: map[string]schema.Attribute{
			"id":    schema.StringAttribute{Computed: true},
			"names": schema.ListAttribute{Computed: true, ElementType: types.StringType},
			"secrets": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":          schema.StringAttribute{Computed: true},
						"version":       schema.Int64Attribute{Computed: true},
						"digest":        schema.StringAttribute{Computed: true, Sensitive: true},
						"byte_len":      schema.Int64Attribute{Computed: true},
						"updated_at_ms": schema.Int64Attribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *hiveSecretsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *hiveSecretsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	list, err := client.ListHiveSecrets(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list Kiri Hive secrets", err.Error())
		return
	}

	sort.Slice(list, func(i, j int) bool {
		return list[i].Name < list[j].Name
	})

	names := make([]string, 0, len(list))
	items := make([]hiveSecretItemModel, 0, len(list))
	for _, s := range list {
		names = append(names, s.Name)
		digestVal := types.StringNull()
		if s.Digest != "" {
			digestVal = types.StringValue(s.Digest)
		}
		items = append(items, hiveSecretItemModel{
			Name:        types.StringValue(s.Name),
			Version:     types.Int64Value(s.Version),
			Digest:      digestVal,
			ByteLen:     types.Int64Value(s.ByteLen),
			UpdatedAtMs: types.Int64Value(s.UpdatedAtMs),
		})
	}

	state := hiveSecretsModel{
		ID:      types.StringValue(strings.Join(names, ",")),
		Names:   stringSliceToList(ctx, names, &resp.Diagnostics),
		Secrets: items,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// --- data.kiri_hive_plan ---

var (
	_ datasource.DataSource              = (*hivePlanDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*hivePlanDataSource)(nil)
)

type hivePlanDataSource struct {
	pd *ProviderData
}

func NewHivePlanDataSource() datasource.DataSource {
	return &hivePlanDataSource{}
}

type hiveDiagnosticModel struct {
	Severity types.String `tfsdk:"severity"`
	Path     types.String `tfsdk:"path"`
	Code     types.String `tfsdk:"code"`
	Message  types.String `tfsdk:"message"`
	Hint     types.String `tfsdk:"hint"`
}

type hivePlanModel struct {
	ID              types.String          `tfsdk:"id"`
	Name            types.String          `tfsdk:"name"`
	ComposeYAML     types.String          `tfsdk:"compose_yaml"`
	Env             types.Map             `tfsdk:"env"`
	Profiles        types.Set             `tfsdk:"profiles"`
	Deployable      types.Bool            `tfsdk:"deployable"`
	Hive            types.String          `tfsdk:"hive"`
	CurrentRevision types.Int64           `tfsdk:"current_revision"`
	NextRevision    types.Int64           `tfsdk:"next_revision"`
	Services        types.Map             `tfsdk:"services"`
	Diagnostics     []hiveDiagnosticModel `tfsdk:"diagnostics"`
}

func (d *hivePlanDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive_plan"
}

func (d *hivePlanDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Dry-runs a Docker Compose / Swarm YAML file against live Kiri Hive cluster state (`POST /api/v1/hives/plan`), validating Compose translation, external secrets, domain ownership, and worker node capacity without mutating state.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Hive name override (equivalent to `kirictl hive plan --name`).",
			},
			"compose_yaml": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Docker Compose / Swarm YAML document to dry-run validate.",
			},
			"env": schema.MapAttribute{
				Optional:            true,
				Sensitive:           true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional environment variable map for `${VAR}` interpolation. Marked sensitive because interpolation values may contain credentials.",
			},
			"profiles": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional Compose profiles to activate.",
			},
			"deployable": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the Compose document passes all translation, secret, domain, and capacity checks.",
			},
			"hive": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Resolved Hive name from the plan.",
			},
			"current_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Current active revision (`0` if new).",
			},
			"next_revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Next revision number that `kiri_hive` would allocate.",
			},
			"services": schema.MapAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Planned per-service action (`create`, `update`, `scale`, `noop`, or `remove`).",
			},
			"diagnostics": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Structured Compose translation and cluster pre-check diagnostics.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"severity": schema.StringAttribute{Computed: true},
						"path":     schema.StringAttribute{Computed: true},
						"code":     schema.StringAttribute{Computed: true},
						"message":  schema.StringAttribute{Computed: true},
						"hint":     schema.StringAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *hivePlanDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *hivePlanDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	client, err := d.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var cfg hivePlanModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	env := mapToStringMap(ctx, cfg.Env, &resp.Diagnostics)
	profiles := setToStringSlice(ctx, cfg.Profiles, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	planResp, err := client.PlanHive(ctx, fleetclient.HiveComposeInput{
		ComposeYAML: cfg.ComposeYAML.ValueString(),
		HiveName:    strings.TrimSpace(cfg.Name.ValueString()),
		Env:         env,
		Profiles:    profiles,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to dry-run Kiri Hive plan", err.Error())
		return
	}

	cfg.Deployable = types.BoolValue(planResp.Deployable)
	if planResp.Plan != nil {
		cfg.ID = types.StringValue(fmt.Sprintf("%s:%d", planResp.Plan.Hive, planResp.Plan.NextRevision))
		cfg.Hive = types.StringValue(planResp.Plan.Hive)
		cfg.CurrentRevision = types.Int64Value(planResp.Plan.CurrentRevision)
		cfg.NextRevision = types.Int64Value(planResp.Plan.NextRevision)
		cfg.Services = stringMapToTF(ctx, planResp.Plan.Services, &resp.Diagnostics)
	} else {
		cfg.ID = types.StringValue(strings.TrimSpace(cfg.Name.ValueString()))
		cfg.Hive = types.StringNull()
		cfg.CurrentRevision = types.Int64Value(0)
		cfg.NextRevision = types.Int64Value(0)
		cfg.Services = stringMapToTF(ctx, map[string]string{}, &resp.Diagnostics)
	}

	diags := make([]hiveDiagnosticModel, 0, len(planResp.Diagnostics))
	for _, item := range planResp.Diagnostics {
		diags = append(diags, hiveDiagnosticModel{
			Severity: types.StringValue(item.Severity),
			Path:     types.StringValue(item.Path),
			Code:     types.StringValue(item.Code),
			Message:  types.StringValue(item.Message),
			Hint:     stringPtrValue(item.Hint),
		})
	}
	cfg.Diagnostics = diags

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
