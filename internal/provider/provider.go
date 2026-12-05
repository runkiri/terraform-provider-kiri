// Package provider is the Kiri Terraform provider: it adds clusters to Kiri Cloud and sets who can open them, from
// a Terraform file instead of the dashboard. It doesn't build clusters, write Kubernetes RBAC itself or touch access
// Kiri doesn't own: a cluster joins Kiri when its agent connects with the join code kiri_cluster returns.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Address is the provider's source address on the Terraform Registry. The GitHub organisation that publishes it is
// named here and nowhere else in the Go code (scripts/set-org.sh changes it everywhere, docs and examples included).
const Address = "registry.terraform.io/runkiri/kiri"

var _ provider.Provider = (*kiriProvider)(nil)

type kiriProvider struct {
	version string
}

// New returns the provider factory for providerserver.Serve and the tests.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &kiriProvider{version: version} }
}

type providerModel struct {
	Token    types.String `tfsdk:"token"`
	Team     types.String `tfsdk:"team"`
	Endpoint types.String `tfsdk:"endpoint"`
	CAFile   types.String `tfsdk:"ca_file"`
}

// providerData is what Configure hands every resource and data source.
type providerData struct {
	client *Client
	team   Team
}

func (p *kiriProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "kiri"
	resp.Version = p.version
}

func (p *kiriProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Add clusters to Kiri Cloud and set who can open them from a Terraform file instead of the dashboard. " +
			"A cluster joins Kiri when its Kiri agent connects: `kiri_cluster` makes a waiting cluster and returns a one-time join code, " +
			"which HashiCorp's `helm_release` passes to the agent chart. The provider doesn't build clusters, write Kubernetes RBAC itself, " +
			"or touch access Kiri doesn't own.\n\n" +
			"Everything the provider makes is marked as managed by Terraform, and the Kiri dashboard shows it read-only, " +
			"so nobody makes a change by hand that the next apply would undo.",
		Attributes: map[string]schema.Attribute{
			"token": schema.StringAttribute{
				MarkdownDescription: "A team API token (`ks_...`), made on the Kiri dashboard by a team admin or owner. Defaults to the `KIRI_TOKEN` environment variable. Kiri CLI sign-in tokens don't work here.",
				Optional:            true,
				Sensitive:           true,
			},
			"team": schema.StringAttribute{
				MarkdownDescription: "The team's slug (or numeric id). An API token acts in the team it was made in; when this is set the provider checks it is that team. Defaults to the `KIRI_TEAM` environment variable, else the token's team.",
				Optional:            true,
			},
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Kiri Cloud's API address. Defaults to the `KIRI_ENDPOINT` environment variable, else `" + DefaultEndpoint + "`. Plain `http://` is accepted only for this computer.",
				Optional:            true,
			},
			"ca_file": schema.StringAttribute{
				MarkdownDescription: "A PEM file of extra certificate authorities to trust, for a Kiri Cloud with its own certificate authority (a private or development copy). The system's authorities are always trusted too. Defaults to the `KIRI_CA_FILE` environment variable.",
				Optional:            true,
			},
		},
	}
}

func (p *kiriProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, v := range map[string]types.String{"token": cfg.Token, "team": cfg.Team, "endpoint": cfg.Endpoint, "ca_file": cfg.CAFile} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unknown "+name,
				"The provider's "+name+" isn't known until apply, but the provider needs it to plan. Set it from a value known at plan time, or with its environment variable.")
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	pick := func(v types.String, env string) string {
		if !v.IsNull() && v.ValueString() != "" {
			return v.ValueString()
		}
		return os.Getenv(env)
	}
	token := pick(cfg.Token, "KIRI_TOKEN")
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "No Kiri API token",
			"Set token in the provider block or the KIRI_TOKEN environment variable to a team API token made on the Kiri dashboard.")
		return
	}
	client, err := NewClient(ClientConfig{
		Endpoint: pick(cfg.Endpoint, "KIRI_ENDPOINT"),
		Token:    token,
		CAFile:   pick(cfg.CAFile, "KIRI_CA_FILE"),
		Version:  p.version,
	})
	if err != nil {
		resp.Diagnostics.AddError("Can't set up the Kiri provider", err.Error())
		return
	}
	team, err := client.ResolveTeam(ctx, pick(cfg.Team, "KIRI_TEAM"))
	if err != nil {
		resp.Diagnostics.AddError("Can't find the Kiri team", err.Error())
		return
	}
	client.OrgID = team.ID
	data := &providerData{client: client, team: team}
	resp.DataSourceData = data
	resp.ResourceData = data
}

func (p *kiriProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newClusterResource,
		newAccessBindingResource,
		newProjectResource,
		newRoleResource,
	}
}

func (p *kiriProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newTeamDataSource,
		newClusterDataSource,
		newRolesDataSource,
	}
}
