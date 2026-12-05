package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*projectResource)(nil)
	_ resource.ResourceWithConfigure   = (*projectResource)(nil)
	_ resource.ResourceWithImportState = (*projectResource)(nil)
)

var namespaceRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// Starting quota on each cluster, as on the dashboard.
const (
	startCPU      = 8
	startMemoryGB = 16
	startPods     = 100
)

type projectResource struct{ client *Client }

func newProjectResource() resource.Resource { return &projectResource{} }

type projectModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Isolation   types.Bool   `tfsdk:"isolation"`
	Clusters    types.List   `tfsdk:"clusters"`
	CreatedBy   types.String `tfsdk:"created_by"`
	CreatedAt   types.String `tfsdk:"created_at"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

type partModel struct {
	ClusterID  types.String  `tfsdk:"cluster_id"`
	Namespaces types.List    `tfsdk:"namespaces"`
	CPU        types.Float64 `tfsdk:"cpu"`
	MemoryGB   types.Float64 `tfsdk:"memory_gb"`
	Pods       types.Int64   `tfsdk:"pods"`
}

var partTypes = map[string]attr.Type{
	"cluster_id": types.StringType,
	"namespaces": types.ListType{ElemType: types.StringType},
	"cpu":        types.Float64Type,
	"memory_gb":  types.Float64Type,
	"pods":       types.Int64Type,
}

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Kiri project: a group of namespaces across clusters, with the quota they share on each cluster and optional network isolation. " +
			"Give people access to it with `kiri_access_binding` (scope `project`).\n\n" +
			"On a cluster whose Kiri agent writes projects' quotas and isolation, the agent applies them; elsewhere they are shown in Kiri but not written into the cluster. " +
			"A project may name a cluster that is still waiting for its agent: its share applies when the agent joins. " +
			"Destroying the project removes it and the access bindings on it from Kiri; the namespaces in the clusters are left alone.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The project's id in Kiri.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The project's name: 1 to 63 lowercase letters, digits and dashes. Changing it makes a new project.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.RegexMatches(namespaceRe, "must be 1 to 63 lowercase letters, digits and dashes, not starting or ending with a dash")},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "What the project is, up to 500 characters.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				Validators:          []validator.String{stringvalidator.LengthAtMost(500)},
			},
			"isolation": schema.BoolAttribute{
				MarkdownDescription: "When true, pods in the project take traffic only from the project's own namespaces and from ingress (a NetworkPolicy in each namespace).",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"clusters": schema.ListNestedAttribute{
				MarkdownDescription: "The project's share of each cluster: its namespaces there and the quota they share. Each cluster once.",
				Optional:            true,
				Validators:          []validator.List{listvalidator.SizeAtMost(200)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"cluster_id": schema.StringAttribute{
							MarkdownDescription: "The cluster's id (`kiri_cluster.<name>.id`).",
							Required:            true,
						},
						"namespaces": schema.ListAttribute{
							MarkdownDescription: "The project's namespaces on this cluster (1 to 50).",
							Required:            true,
							ElementType:         types.StringType,
							Validators: []validator.List{
								listvalidator.SizeBetween(1, 50),
								listvalidator.UniqueValues(),
								listvalidator.ValueStringsAre(stringvalidator.RegexMatches(namespaceRe, "a namespace is 1 to 63 lowercase letters, digits and dashes")),
							},
						},
						"cpu": schema.Float64Attribute{
							MarkdownDescription: "CPU cores the namespaces share on this cluster. Defaults to 8.",
							Optional:            true,
							Computed:            true,
							Default:             float64default.StaticFloat64(startCPU),
							Validators:          []validator.Float64{float64validator.Between(0, 100000)},
						},
						"memory_gb": schema.Float64Attribute{
							MarkdownDescription: "Memory in GB the namespaces share on this cluster. Defaults to 16.",
							Optional:            true,
							Computed:            true,
							Default:             float64default.StaticFloat64(startMemoryGB),
							Validators:          []validator.Float64{float64validator.Between(0, 1000000)},
						},
						"pods": schema.Int64Attribute{
							MarkdownDescription: "Pods the namespaces may run on this cluster. Defaults to 100.",
							Optional:            true,
							Computed:            true,
							Default:             int64default.StaticInt64(startPods),
							Validators:          []validator.Int64{int64validator.Between(0, 1000000)},
						},
					},
				},
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Who made the project: the login of the API token's owner.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the project was made (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed_by": schema.StringAttribute{
				MarkdownDescription: "`terraform`: the Kiri dashboard shows the project read-only, with \"Managed by Terraform\".",
				Computed:            true,
			},
		},
	}
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// parts turns the clusters list into what the API takes.
func (m *projectModel) parts(ctx context.Context, diags *diag.Diagnostics) []partInput {
	out := []partInput{}
	if m.Clusters.IsNull() || m.Clusters.IsUnknown() {
		return out
	}
	var list []partModel
	diags.Append(m.Clusters.ElementsAs(ctx, &list, false)...)
	seen := map[int64]bool{}
	for i, p := range list {
		id, err := parseID(p.ClusterID.ValueString(), "cluster")
		if err != nil {
			diags.AddAttributeError(path.Root("clusters").AtListIndex(i).AtName("cluster_id"), "Bad cluster id", err.Error())
			continue
		}
		if seen[id] {
			diags.AddAttributeError(path.Root("clusters").AtListIndex(i).AtName("cluster_id"), "Cluster named twice", "A project has one share of each cluster: name each cluster once.")
			continue
		}
		seen[id] = true
		out = append(out, partInput{
			ClusterID: id, Namespaces: stringList(ctx, p.Namespaces, diags),
			CPU: p.CPU.ValueFloat64(), MemoryGB: p.MemoryGB.ValueFloat64(), Pods: p.Pods.ValueInt64(),
		})
	}
	return out
}

// fill copies the project into the model. Its shares follow the order of the clusters already in the model, so a
// list Kiri sorts differently doesn't show as a change; shares added outside Terraform come last.
func (m *projectModel) fill(ctx context.Context, p apiProject, diags *diag.Diagnostics) {
	m.ID = idString(p.ID)
	m.Name = types.StringValue(p.Name)
	if m.Description.IsNull() || m.Description.IsUnknown() || strings.TrimSpace(m.Description.ValueString()) != p.Description {
		m.Description = types.StringValue(p.Description)
	}
	m.Isolation = types.BoolValue(p.Isolation)
	m.CreatedBy = types.StringValue(p.CreatedBy)
	m.CreatedAt = types.StringValue(p.CreatedAt)
	m.ManagedBy = types.StringValue(p.ManagedBy)

	var order []string
	if !m.Clusters.IsNull() && !m.Clusters.IsUnknown() {
		var prior []partModel
		diags.Append(m.Clusters.ElementsAs(ctx, &prior, false)...)
		for _, x := range prior {
			order = append(order, x.ClusterID.ValueString())
		}
	}
	byID := map[string]apiPart{}
	for _, x := range p.Parts {
		byID[idString(x.ClusterID).ValueString()] = x
	}
	var sorted []apiPart
	for _, id := range order {
		if x, ok := byID[id]; ok {
			sorted = append(sorted, x)
			delete(byID, id)
		}
	}
	for _, x := range p.Parts {
		if _, ok := byID[idString(x.ClusterID).ValueString()]; ok {
			sorted = append(sorted, x)
		}
	}
	if len(sorted) == 0 && m.Clusters.IsNull() {
		return
	}
	elems := make([]attr.Value, 0, len(sorted))
	for _, x := range sorted {
		ns, d := types.ListValueFrom(ctx, types.StringType, x.Namespaces)
		diags.Append(d...)
		obj, d := types.ObjectValue(partTypes, map[string]attr.Value{
			"cluster_id": idString(x.ClusterID),
			"namespaces": ns,
			"cpu":        types.Float64Value(x.CPU.Limit),
			"memory_gb":  types.Float64Value(x.MemoryGB.Limit),
			"pods":       types.Int64Value(int64(x.Pods.Limit)),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: partTypes}, elems)
	diags.Append(d...)
	m.Clusters = list
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	parts := plan.parts(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	made, err := r.client.CreateProject(ctx, projectCreate{
		Name: plan.Name.ValueString(), Description: plan.Description.ValueString(), Isolation: plan.Isolation.ValueBool(), Parts: parts,
	})
	if err != nil {
		apiFailed(&resp.Diagnostics, "make the "+plan.Name.ValueString()+" project", err)
		return
	}
	plan.fill(ctx, made, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "project")
	if err != nil {
		resp.Diagnostics.AddError("Bad project id", err.Error())
		return
	}
	got, err := r.client.GetProject(ctx, id)
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailed(&resp.Diagnostics, "read the project", err)
		return
	}
	state.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(plan.ID.ValueString(), "project")
	if err != nil {
		resp.Diagnostics.AddError("Bad project id", err.Error())
		return
	}
	parts := plan.parts(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.UpdateProject(ctx, id, projectPatch{Description: plan.Description.ValueString(), Isolation: plan.Isolation.ValueBool(), Parts: parts})
	if err != nil {
		apiFailed(&resp.Diagnostics, "change the "+plan.Name.ValueString()+" project", err)
		return
	}
	plan.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "project")
	if err != nil {
		resp.Diagnostics.AddError("Bad project id", err.Error())
		return
	}
	if err := r.client.DeleteProject(ctx, id); err != nil && !IsNotFound(err) {
		apiFailed(&resp.Diagnostics, "remove the project", err)
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := parseID(req.ID, "project"); err != nil {
		resp.Diagnostics.AddError("Bad project id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
