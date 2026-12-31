package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource                = (*localClusterResource)(nil)
	_ resource.ResourceWithConfigure   = (*localClusterResource)(nil)
	_ resource.ResourceWithImportState = (*localClusterResource)(nil)
)

type localClusterResource struct {
	pd *ProviderData
}

func NewLocalClusterResource() resource.Resource {
	return &localClusterResource{}
}

type localClusterModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	ControlPlanes        types.Int64  `tfsdk:"control_planes"`
	Workers              types.Int64  `tfsdk:"workers"`
	HA                   types.Bool   `tfsdk:"ha"`
	Runtime              types.String `tfsdk:"runtime"`
	Engine               types.String `tfsdk:"engine"`
	Image                types.String `tfsdk:"image"`
	KubeconfigPath       types.String `tfsdk:"kubeconfig_path"`
	KubeconfigRaw        types.String `tfsdk:"kubeconfig_raw"`
	Host                 types.String `tfsdk:"host"`
	ClusterCACertificate types.String `tfsdk:"cluster_ca_certificate"`
	ClientCertificate    types.String `tfsdk:"client_certificate"`
	ClientKey            types.String `tfsdk:"client_key"`
	APIPort              types.Int64  `tfsdk:"api_port"`
	MTLSPort             types.Int64  `tfsdk:"mtls_port"`
	MTLSEndpoint         types.String `tfsdk:"mtls_endpoint"`
	ControlPlaneNodes    types.List   `tfsdk:"control_plane_nodes"`
	WorkerNodes          types.List   `tfsdk:"worker_nodes"`
}

type localClusterMeta struct {
	Name          string   `json:"name"`
	EngineCLI     string   `json:"engine_cli"`
	EngineName    string   `json:"engine_name"`
	Arch          string   `json:"arch"`
	Image         string   `json:"image"`
	Runtime       string   `json:"runtime"`
	Network       string   `json:"network"`
	APIPort       int64    `json:"api_port"`
	MTLSPort      int64    `json:"mtls_port"`
	HA            bool     `json:"ha"`
	ControlPlanes []string `json:"controlplanes"`
	Workers       []string `json:"workers"`
}

func (r *localClusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_local_cluster"
}

func (r *localClusterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Creates, scales, and destroys a local Kiri Linux + Kubernetes cluster using `kirictl cluster` (Docker, Kiri Runtime, OrbStack, or Podman). Requires no cloud account or Fleet controller.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Cluster name.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique local cluster name (for example `dev` or `demo`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"control_planes": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
				MarkdownDescription: "Number of control-plane nodes. Defaults to `1`. Increasing or decreasing scales nodes in-place via `kirictl cluster join` / `leave`.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"workers": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
				MarkdownDescription: "Number of worker nodes. Defaults to `1`. Increasing or decreasing scales workers in-place.",
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
			},
			"ha": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Enable embedded etcd HA (`--ha`) even on a 1-control-plane cluster so additional control planes can join later.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"runtime": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("auto"),
				MarkdownDescription: "Container runtime inside Kiri Linux nodes: `auto`, `kiri`, or `containerd`.",
				Validators:          []validator.String{stringvalidator.OneOf("auto", "kiri", "containerd")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"engine": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Host container engine override: `kiri`, `docker`, or `podman`. Auto-detected when omitted.",
				Validators:          []validator.String{stringvalidator.OneOf("kiri", "docker", "podman")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"image": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Kiri Linux container node OCI image (defaults to `kirictl`'s pinned Kiri Linux release image).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"kubeconfig_path": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Filesystem path to the cluster's kubeconfig (`~/.kiri/clusters/<name>/kubeconfig`).",
			},
			"kubeconfig_raw": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Raw kubeconfig YAML for the local cluster.",
			},
			"host": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Kubernetes API server endpoint parsed from kubeconfig (ready for `provider \"kubernetes\"` / `provider \"helm\"`).",
			},
			"cluster_ca_certificate": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM-encoded Kubernetes cluster CA certificate parsed from kubeconfig.",
			},
			"client_certificate": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM-encoded Kubernetes admin client certificate parsed from kubeconfig.",
			},
			"client_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM-encoded Kubernetes admin client private key parsed from kubeconfig.",
			},
			"api_port": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Localhost TCP port exposed for the Kubernetes API server.",
			},
			"mtls_port": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Localhost TCP port exposed for the Kiri Linux mTLS `:7443` control API.",
			},
			"mtls_endpoint": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Localhost `127.0.0.1:<mtls_port>` endpoint for direct mTLS node management.",
			},
			"control_plane_nodes": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Container names of control-plane nodes.",
			},
			"worker_nodes": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Container names of worker nodes.",
			},
		},
	}
}

func (r *localClusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *localClusterResource) kirictl() string {
	if r.pd != nil && r.pd.KirictlPath != "" {
		return r.pd.KirictlPath
	}
	return "kirictl"
}

func localClusterDir(name string) (string, error) {
	if override := strings.TrimSpace(os.Getenv("KIRI_CLUSTERS_DIR")); override != "" {
		return filepath.Join(override, name), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".kiri", "clusters", name), nil
}

func (r *localClusterResource) runKirictl(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, r.kirictl(), args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("`%s %s` failed: %w\n%s", r.kirictl(), strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func (r *localClusterResource) readStateFromDisk(ctx context.Context, state *localClusterModel) (bool, error) {
	dir, err := localClusterDir(state.Name.ValueString())
	if err != nil {
		return false, err
	}
	metaPath := filepath.Join(dir, "cluster.json")
	rawMeta, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read %s: %w", metaPath, err)
	}

	var meta localClusterMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return false, fmt.Errorf("parse %s: %w", metaPath, err)
	}

	state.ID = types.StringValue(meta.Name)
	state.Name = types.StringValue(meta.Name)
	state.ControlPlanes = types.Int64Value(int64(len(meta.ControlPlanes)))
	state.Workers = types.Int64Value(int64(len(meta.Workers)))
	state.HA = types.BoolValue(meta.HA)
	if meta.Runtime != "" {
		state.Runtime = types.StringValue(meta.Runtime)
	}
	if meta.Image != "" {
		state.Image = types.StringValue(meta.Image)
	}
	state.APIPort = types.Int64Value(meta.APIPort)
	state.MTLSPort = types.Int64Value(meta.MTLSPort)
	state.MTLSEndpoint = types.StringValue(fmt.Sprintf("127.0.0.1:%d", meta.MTLSPort))

	var diagsCopy = &struct{}{}
	_ = diagsCopy
	cpList, _ := types.ListValueFrom(ctx, types.StringType, meta.ControlPlanes)
	wkList, _ := types.ListValueFrom(ctx, types.StringType, meta.Workers)
	state.ControlPlaneNodes = cpList
	state.WorkerNodes = wkList

	kcPath := filepath.Join(dir, "kubeconfig")
	state.KubeconfigPath = types.StringValue(kcPath)
	if rawKC, err := os.ReadFile(kcPath); err == nil {
		kcStr := string(rawKC)
		state.KubeconfigRaw = types.StringValue(kcStr)
		parsed := fleetclient.ParseKubeconfig(kcStr)
		state.Host = types.StringValue(parsed.Host)
		state.ClusterCACertificate = types.StringValue(parsed.ClusterCACertificate)
		state.ClientCertificate = types.StringValue(parsed.ClientCertificate)
		state.ClientKey = types.StringValue(parsed.ClientKey)
	} else {
		state.KubeconfigRaw = types.StringNull()
		state.Host = types.StringNull()
		state.ClusterCACertificate = types.StringNull()
		state.ClientCertificate = types.StringNull()
		state.ClientKey = types.StringNull()
	}

	return true, nil
}

func (r *localClusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan localClusterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := []string{
		"cluster", "create", plan.Name.ValueString(),
		"--controlplanes", strconv.FormatInt(plan.ControlPlanes.ValueInt64(), 10),
		"--workers", strconv.FormatInt(plan.Workers.ValueInt64(), 10),
		"--runtime", plan.Runtime.ValueString(),
	}
	if plan.HA.ValueBool() {
		args = append(args, "--ha")
	}
	if !plan.Engine.IsNull() && !plan.Engine.IsUnknown() && plan.Engine.ValueString() != "" {
		args = append(args, "--engine", plan.Engine.ValueString())
	}
	if !plan.Image.IsNull() && !plan.Image.IsUnknown() && plan.Image.ValueString() != "" {
		args = append(args, "--image", plan.Image.ValueString())
	}

	if _, err := r.runKirictl(ctx, args...); err != nil {
		resp.Diagnostics.AddError("Failed to create local Kiri cluster", err.Error())
		return
	}

	found, err := r.readStateFromDisk(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read created local Kiri cluster state", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Local Kiri cluster metadata missing", fmt.Sprintf("Expected cluster.json for %q after `kirictl cluster create`.", plan.Name.ValueString()))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *localClusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state localClusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := r.readStateFromDisk(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read local Kiri cluster", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *localClusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state localClusterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	curCP := state.ControlPlanes.ValueInt64()
	wantCP := plan.ControlPlanes.ValueInt64()
	curWk := state.Workers.ValueInt64()
	wantWk := plan.Workers.ValueInt64()

	// Scale control planes up/down.
	for i := curCP; i < wantCP; i++ {
		if _, err := r.runKirictl(ctx, "cluster", "join", name, "--role", "cp"); err != nil {
			resp.Diagnostics.AddError("Failed to add control-plane node", err.Error())
			return
		}
	}
	if wantCP < curCP {
		cpNodes := listToStringSlice(ctx, state.ControlPlaneNodes, &resp.Diagnostics)
		toRemove := int(curCP - wantCP)
		for i := 0; i < toRemove && len(cpNodes)-1-i > 0; i++ {
			node := cpNodes[len(cpNodes)-1-i]
			if _, err := r.runKirictl(ctx, "cluster", "leave", name, node); err != nil {
				resp.Diagnostics.AddError("Failed to remove control-plane node", err.Error())
				return
			}
		}
	}

	// Scale workers up/down.
	for i := curWk; i < wantWk; i++ {
		if _, err := r.runKirictl(ctx, "cluster", "join", name, "--role", "worker"); err != nil {
			resp.Diagnostics.AddError("Failed to add worker node", err.Error())
			return
		}
	}
	if wantWk < curWk {
		wkNodes := listToStringSlice(ctx, state.WorkerNodes, &resp.Diagnostics)
		toRemove := int(curWk - wantWk)
		for i := 0; i < toRemove && len(wkNodes)-1-i >= 0; i++ {
			node := wkNodes[len(wkNodes)-1-i]
			if _, err := r.runKirictl(ctx, "cluster", "leave", name, node); err != nil {
				resp.Diagnostics.AddError("Failed to remove worker node", err.Error())
				return
			}
		}
	}

	found, err := r.readStateFromDisk(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Failed to refresh local Kiri cluster after update", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *localClusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state localClusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.runKirictl(ctx, "cluster", "destroy", state.Name.ValueString()); err != nil {
		// If cluster metadata is already gone, treat delete as idempotent.
		dir, dirErr := localClusterDir(state.Name.ValueString())
		if dirErr == nil {
			if _, statErr := os.Stat(filepath.Join(dir, "cluster.json")); errors.Is(statErr, os.ErrNotExist) {
				return
			}
		}
		resp.Diagnostics.AddError("Failed to destroy local Kiri cluster", err.Error())
	}
}

func (r *localClusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
