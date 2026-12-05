package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---------------------------------------------------------------- kiri_team

type teamDataSource struct{ data *providerData }

func newTeamDataSource() datasource.DataSource { return &teamDataSource{} }

type teamModel struct {
	ID            types.String `tfsdk:"id"`
	Slug          types.String `tfsdk:"slug"`
	Name          types.String `tfsdk:"name"`
	Role          types.String `tfsdk:"role"`
	AgentURL      types.String `tfsdk:"agent_url"`
	AgentChart    types.String `tfsdk:"agent_chart"`
	JoinCodeHours types.Int64  `tfsdk:"join_code_hours"`
	AgentCAPEM    types.String `tfsdk:"agent_ca_pem"`
	AgentHostIP   types.String `tfsdk:"agent_host_ip"`
}

func (d *teamDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (d *teamDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The team the provider acts in (the API token's team), and what the Kiri agent chart needs to reach Kiri Cloud.",
		Attributes: map[string]schema.Attribute{
			"id":              schema.StringAttribute{Computed: true, MarkdownDescription: "The team's id."},
			"slug":            schema.StringAttribute{Computed: true, MarkdownDescription: "The team's slug, as in its dashboard address."},
			"name":            schema.StringAttribute{Computed: true, MarkdownDescription: "The team's name."},
			"role":            schema.StringAttribute{Computed: true, MarkdownDescription: "The API token's owner's role in the team: `owner`, `admin` or `member`. Making clusters, projects, roles and bindings needs `owner` or `admin`."},
			"agent_url":       schema.StringAttribute{Computed: true, MarkdownDescription: "The Kiri Cloud address the Kiri agent calls: the agent chart's `apiURL`."},
			"agent_chart":     schema.StringAttribute{Computed: true, MarkdownDescription: "Where the Kiri agent's Helm chart is published (an `oci://` reference)."},
			"join_code_hours": schema.Int64Attribute{Computed: true, MarkdownDescription: "How many hours a join code works for."},
			"agent_ca_pem":    schema.StringAttribute{Computed: true, MarkdownDescription: "Only from a private copy of Kiri Cloud with its own certificate authority: the CA certificate the agent must trust (the chart's `caPEM`). Empty for Kiri Cloud itself."},
			"agent_host_ip":   schema.StringAttribute{Computed: true, MarkdownDescription: "Only from a private copy of Kiri Cloud: the address its agent URL's name points to, for clusters that can't resolve that name. Empty for Kiri Cloud itself."},
		},
	}
}

func (d *teamDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *providerData, got %T.", req.ProviderData))
		return
	}
	d.data = pd
}

func (d *teamDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	t := d.data.team
	conn, err := d.data.client.Connect(ctx)
	if err != nil {
		apiFailed(&resp.Diagnostics, "read how the Kiri agent connects", err)
		return
	}
	m := teamModel{
		ID: idString(t.ID), Slug: types.StringValue(t.Slug), Name: types.StringValue(t.Name), Role: types.StringValue(t.Role),
		AgentURL: types.StringValue(conn.AgentURL), AgentChart: types.StringValue(conn.Chart), JoinCodeHours: types.Int64Value(conn.CodeHours),
		AgentCAPEM: types.StringValue(conn.CAPEM), AgentHostIP: types.StringValue(conn.HostIP),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---------------------------------------------------------------- kiri_cluster

type clusterDataSource struct{ client *Client }

func newClusterDataSource() datasource.DataSource { return &clusterDataSource{} }

type clusterDataModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	WaitForConnection types.String `tfsdk:"wait_for_connection"`
	Labels            types.Map    `tfsdk:"labels"`
	Note              types.String `tfsdk:"note"`
	Status            types.String `tfsdk:"status"`
	NamePending       types.Bool   `tfsdk:"name_pending"`
	APIHost           types.String `tfsdk:"api_host"`
	Distribution      types.String `tfsdk:"distribution"`
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	ConnectedAt       types.String `tfsdk:"connected_at"`
	ManagedBy         types.String `tfsdk:"managed_by"`
}

func (d *clusterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster"
}

func (d *clusterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One of the team's clusters in Kiri, by id or name. With `wait_for_connection` it waits for the cluster's Kiri agent to join, " +
			"which lets a configuration go on only once the cluster is connected (for example after the `helm_release` that installs the agent).",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The cluster's id. Give `id` or `name`."},
			"name": schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The cluster's name. Give `id` or `name`."},
			"wait_for_connection": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Wait up to this long (such as `5m`) for the cluster's agent to join, and fail if it hasn't. Leave it out to read the cluster as it is.",
			},
			"labels":             schema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Every label on the cluster."},
			"note":               schema.StringAttribute{Computed: true, MarkdownDescription: "The cluster's note."},
			"status":             schema.StringAttribute{Computed: true, MarkdownDescription: "`waiting`, `expired` or `connected`."},
			"name_pending":       schema.BoolAttribute{Computed: true, MarkdownDescription: "True while the name is a placeholder the agent replaces when it joins."},
			"api_host":           schema.StringAttribute{Computed: true, MarkdownDescription: "The cluster's public API address, as its agent reports it."},
			"distribution":       schema.StringAttribute{Computed: true, MarkdownDescription: "Where the cluster runs, as its agent reports it (`eks`, `gke`, `aks`, `k3s`, ...)."},
			"kubernetes_version": schema.StringAttribute{Computed: true, MarkdownDescription: "The cluster's Kubernetes version, as its agent reports it."},
			"connected_at":       schema.StringAttribute{Computed: true, MarkdownDescription: "When the agent joined (RFC 3339)."},
			"managed_by":         schema.StringAttribute{Computed: true, MarkdownDescription: "`terraform` when a Terraform configuration keeps the cluster."},
		},
	}
}

func (d *clusterDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *clusterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *clusterDataSource) find(ctx context.Context, m clusterDataModel) (apiCluster, error) {
	if !m.ID.IsNull() {
		id, err := parseID(m.ID.ValueString(), "cluster")
		if err != nil {
			return apiCluster{}, err
		}
		return d.client.GetCluster(ctx, id)
	}
	all, err := d.client.ListClusters(ctx)
	if err != nil {
		return apiCluster{}, err
	}
	for _, c := range all {
		if c.Name == m.Name.ValueString() {
			return c, nil
		}
	}
	return apiCluster{}, fmt.Errorf("the team has no cluster named %q", m.Name.ValueString())
}

func (d *clusterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m clusterDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var wait time.Duration
	if !m.WaitForConnection.IsNull() {
		var err error
		if wait, err = time.ParseDuration(m.WaitForConnection.ValueString()); err != nil || wait < 0 {
			resp.Diagnostics.AddAttributeError(path.Root("wait_for_connection"), "Bad duration", "wait_for_connection is a duration such as 90s or 5m.")
			return
		}
	}
	deadline := time.Now().Add(wait)
	var c apiCluster
	for {
		var err error
		c, err = d.find(ctx, m)
		if err != nil {
			apiFailed(&resp.Diagnostics, "read the cluster", err)
			return
		}
		if wait == 0 || c.Status == statusConnected {
			break
		}
		if time.Now().After(deadline) {
			resp.Diagnostics.AddError("The cluster didn't connect",
				fmt.Sprintf("Cluster %s is still %s after %s: its Kiri agent hasn't joined. Check the agent's pod logs in the cluster (it needs to reach Kiri Cloud over HTTPS) and that its join code hasn't run out or been used.", c.Name, c.Status, wait))
			return
		}
		select {
		case <-ctx.Done():
			resp.Diagnostics.AddError("Stopped waiting for the cluster", ctx.Err().Error())
			return
		case <-time.After(5 * time.Second):
		}
	}
	m.ID = idString(c.ID)
	m.Name = types.StringValue(c.Name)
	m.Labels = labelsValue(ctx, c.Labels, &resp.Diagnostics)
	m.Note = types.StringValue(c.Note)
	m.Status = types.StringValue(c.Status)
	m.NamePending = types.BoolValue(c.NamePending)
	m.APIHost = types.StringValue(c.APIHost)
	m.Distribution = strOrNull(c.Provider)
	m.KubernetesVersion = strOrNull(c.KubernetesVersion)
	m.ConnectedAt = strOrNull(c.ConnectedAt)
	m.ManagedBy = types.StringValue(c.ManagedBy)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---------------------------------------------------------------- kiri_roles

type rolesDataSource struct{ client *Client }

func newRolesDataSource() datasource.DataSource { return &rolesDataSource{} }

var roleItemTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"builtin":      types.BoolType,
	"about":        types.StringType,
	"allows":       types.ListType{ElemType: types.StringType},
	"cluster_role": types.StringType,
	"bindings":     types.Int64Type,
	"managed_by":   types.StringType,
}

func (d *rolesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_roles"
}

func (d *rolesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every role in the team: the built-in `viewer`, `operator` and `admin`, then the team's own.",
		Attributes: map[string]schema.Attribute{
			"roles": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The roles, built-in first.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, MarkdownDescription: "What `kiri_access_binding.role` takes."},
						"name":         schema.StringAttribute{Computed: true, MarkdownDescription: "The role's name."},
						"builtin":      schema.BoolAttribute{Computed: true, MarkdownDescription: "True for Kiri's built-in roles."},
						"about":        schema.StringAttribute{Computed: true, MarkdownDescription: "What it is for."},
						"allows":       schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "What it allows."},
						"cluster_role": schema.StringAttribute{Computed: true, MarkdownDescription: "The ClusterRole the agent writes for it, `kiri:<id>`."},
						"bindings":     schema.Int64Attribute{Computed: true, MarkdownDescription: "How many live bindings give it."},
						"managed_by":   schema.StringAttribute{Computed: true, MarkdownDescription: "`terraform` for a role a Terraform configuration keeps."},
					},
				},
			},
		},
	}
}

func (d *rolesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *rolesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	roles, err := d.client.ListRoles(ctx)
	if err != nil {
		apiFailed(&resp.Diagnostics, "list the team's roles", err)
		return
	}
	items := make([]attr.Value, 0, len(roles))
	for _, r := range roles {
		allows, diags := types.ListValueFrom(ctx, types.StringType, r.Allows)
		resp.Diagnostics.Append(diags...)
		obj, diags := types.ObjectValue(roleItemTypes, map[string]attr.Value{
			"id": types.StringValue(r.ID), "name": types.StringValue(r.Name), "builtin": types.BoolValue(r.Builtin),
			"about": types.StringValue(r.About), "allows": allows, "cluster_role": types.StringValue(r.ClusterRole),
			"bindings": types.Int64Value(r.Bindings), "managed_by": types.StringValue(r.ManagedBy),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: roleItemTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("roles"), list)...)
}
