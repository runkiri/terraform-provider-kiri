package provider

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

// Address is the canonical Terraform Registry address of the provider.
const Address = "registry.terraform.io/canestack/kiri"

var _ provider.Provider = (*KiriProvider)(nil)

type KiriProvider struct {
	version string
}

type providerModel struct {
	FleetURL                types.String `tfsdk:"fleet_url"`
	FleetToken              types.String `tfsdk:"fleet_token"`
	FleetCAFingerprint      types.String `tfsdk:"fleet_ca_fingerprint"`
	FleetCAFile             types.String `tfsdk:"fleet_ca_file"`
	FleetCAPEM              types.String `tfsdk:"fleet_ca_pem"`
	FleetInsecureSkipVerify types.Bool   `tfsdk:"fleet_insecure_skip_verify"`
	KirictlPath             types.String `tfsdk:"kirictl_path"`
}

// ProviderData is handed to every resource and data source.
type ProviderData struct {
	Fleet       *fleetclient.Client
	FleetErr    error
	KirictlPath string
	UserAgent   string
}

func (d *ProviderData) RequireFleet() (*fleetclient.Client, error) {
	if d == nil {
		return nil, fmt.Errorf("provider was not configured")
	}
	if d.Fleet != nil {
		return d.Fleet, nil
	}
	if d.FleetErr != nil {
		return nil, d.FleetErr
	}
	return nil, fmt.Errorf("fleet_url (or KIRI_FLEET_URL) and fleet_token (or KIRI_FLEET_TOKEN) must be configured to use Kiri Fleet and Kiri Hive resources")
}

// New returns a provider constructor bound to the build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &KiriProvider{version: version}
	}
}

func (p *KiriProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "kiri"
	resp.Version = p.version
}

func (p *KiriProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Deploy and manage Kiri Linux local clusters, standalone nodes over mTLS `:7443`, cloud bootstrap user-data (Hetzner, AWS, GCP, DigitalOcean, Azure, Proxmox), Kiri Fleet (`kiri-fleetd`) multi-cloud HA Kubernetes clusters, and **Kiri Hive** multi-node Docker Compose stacks, encrypted secrets, worker nodes, and `kiri-edge` ingress routes.",
		Attributes: map[string]schema.Attribute{
			"fleet_url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Base URL of the `kiri-fleetd` controller (for example `https://fleet.example.com:8443`). Can also be set via `KIRI_FLEET_URL`. Required for `kiri_fleet_*` and `kiri_hive_*` resources and data sources.",
			},
			"fleet_token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Bearer API token (admin or operator) for `kiri-fleetd`. Can also be set via `KIRI_FLEET_TOKEN`.",
			},
			"fleet_ca_fingerprint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "64-character lowercase SHA-256 hex fingerprint pinning the `kiri-fleetd` TLS certificate (recommended for self-signed Fleet CAs). Can also be set via `KIRI_FLEET_CA_FP`.",
			},
			"fleet_ca_file": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path to a PEM-encoded CA certificate bundle used to verify `kiri-fleetd`. Can also be set via `KIRI_FLEET_CA_FILE`.",
			},
			"fleet_ca_pem": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Inline PEM-encoded CA certificate used to verify `kiri-fleetd`. Can also be set via `KIRI_FLEET_CA_PEM`.",
			},
			"fleet_insecure_skip_verify": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Skip TLS verification for `kiri-fleetd` (only for local development; prefer `fleet_ca_fingerprint` or `fleet_ca_file`). Can also be set via `KIRI_FLEET_INSECURE=1`.",
			},
			"kirictl_path": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path to the `kirictl` binary used by `kiri_local_cluster`. Defaults to `kirictl` on `PATH` or `KIRI_CTL_PATH`.",
			},
		},
	}
}

func (p *KiriProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	fleetURL := stringOrEnv(cfg.FleetURL, "KIRI_FLEET_URL")
	fleetToken := stringOrEnv(cfg.FleetToken, "KIRI_FLEET_TOKEN")
	fleetCAFP := stringOrEnv(cfg.FleetCAFingerprint, "KIRI_FLEET_CA_FP")
	fleetCAFile := stringOrEnv(cfg.FleetCAFile, "KIRI_FLEET_CA_FILE")
	fleetCAPEM := stringOrEnv(cfg.FleetCAPEM, "KIRI_FLEET_CA_PEM")
	kirictlPath := stringOrEnv(cfg.KirictlPath, "KIRI_CTL_PATH")
	if kirictlPath == "" {
		kirictlPath = "kirictl"
	}

	insecure := false
	if !cfg.FleetInsecureSkipVerify.IsNull() && !cfg.FleetInsecureSkipVerify.IsUnknown() {
		insecure = cfg.FleetInsecureSkipVerify.ValueBool()
	} else if v := strings.ToLower(strings.TrimSpace(os.Getenv("KIRI_FLEET_INSECURE"))); v == "1" || v == "true" {
		insecure = true
	}

	ua := fmt.Sprintf("terraform-provider-kiri/%s", p.version)
	data := &ProviderData{
		KirictlPath: kirictlPath,
		UserAgent:   ua,
	}

	if fleetURL != "" || fleetToken != "" {
		client, err := fleetclient.New(fleetclient.Config{
			Endpoint:           fleetURL,
			Token:              fleetToken,
			CAFingerprint:      fleetCAFP,
			CAFile:             fleetCAFile,
			CAPEM:              fleetCAPEM,
			InsecureSkipVerify: insecure,
			UserAgent:          ua,
		})
		if err != nil {
			// If the user explicitly set fleet_url or fleet_token in config, surface the error right away.
			if (!cfg.FleetURL.IsNull() && !cfg.FleetURL.IsUnknown()) || (!cfg.FleetToken.IsNull() && !cfg.FleetToken.IsUnknown()) {
				resp.Diagnostics.AddError("Invalid Kiri Fleet configuration", err.Error())
				return
			}
			data.FleetErr = err
		} else {
			data.Fleet = client
		}
	}

	resp.DataSourceData = data
	resp.ResourceData = data
}

func (p *KiriProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewLocalClusterResource,
		NewNodeConfigResource,
		NewFleetTokenResource,
		NewFleetMachineApprovalResource,
		NewFleetMachineConfigResource,
		NewFleetClusterResource,
		NewFleetUserResource,
		NewHiveResource,
		NewHiveSecretResource,
		NewHiveNodeCordonResource,
	}
}

func (p *KiriProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewNodeUserdataDataSource,
		NewNodeStatusDataSource,
		NewNodeKubeconfigDataSource,
		NewFleetDataSource,
		NewFleetMachinesDataSource,
		NewFleetClusterKubeconfigDataSource,
		NewFleetMachineKiriConfigDataSource,
		NewHiveDataSource,
		NewHiveNodesDataSource,
		NewHiveRoutesDataSource,
		NewHiveSecretsDataSource,
		NewHivePlanDataSource,
	}
}

func stringOrEnv(v types.String, envKey string) string {
	if !v.IsNull() && !v.IsUnknown() {
		if s := strings.TrimSpace(v.ValueString()); s != "" {
			return s
		}
	}
	return strings.TrimSpace(os.Getenv(envKey))
}
