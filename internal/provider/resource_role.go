package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*roleResource)(nil)
	_ resource.ResourceWithConfigure   = (*roleResource)(nil)
	_ resource.ResourceWithImportState = (*roleResource)(nil)
)

// verbs are what a Kiri role may allow.
var verbs = []string{"view", "logs", "port-forward", "exec", "scale", "restart", "edit", "delete", "access"}

var builtinRoles = map[string]bool{"viewer": true, "operator": true, "admin": true}

var roleNameRe = regexp.MustCompile(`[A-Za-z0-9]`)

type roleResource struct{ client *Client }

func newRoleResource() resource.Resource { return &roleResource{} }

type roleModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	About       types.String `tfsdk:"about"`
	Allows      types.Set    `tfsdk:"allows"`
	ClusterRole types.String `tfsdk:"cluster_role"`
	CreatedBy   types.String `tfsdk:"created_by"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A role of the team's own, between Kiri's built-in `viewer`, `operator` and `admin`. " +
			"Inside a cluster with the Kiri agent it becomes the ClusterRole `kiri:<id>`, which the agent writes; this resource never touches a cluster.\n\n" +
			"A role's id is made from its name, so changing the name makes a new role. Kiri refuses to remove a role while a binding still gives it, " +
			"so removing a role never takes access away silently: remove those bindings first (Terraform does when they are in the same configuration).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The role's id, made from its name (`On call` is `on-call`): what `kiri_access_binding.role` takes.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The role's name, up to 40 characters with at least one letter or digit. Changing it makes a new role.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 40),
					stringvalidator.RegexMatches(roleNameRe, "needs at least one letter or digit"),
					stringvalidator.NoneOfCaseInsensitive("viewer", "operator", "admin"),
				},
			},
			"about": schema.StringAttribute{
				MarkdownDescription: "What the role is for, up to 200 characters.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				Validators:          []validator.String{stringvalidator.LengthAtMost(200)},
			},
			"allows": schema.SetAttribute{
				MarkdownDescription: "What the role allows: any of `view`, `logs`, `port-forward`, `exec`, `scale`, `restart`, `edit`, `delete` and `access` (give access inside its scope).",
				Required:            true,
				ElementType:         types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(verbs...)),
				},
			},
			"cluster_role": schema.StringAttribute{
				MarkdownDescription: "The ClusterRole the Kiri agent writes for it in each cluster, `kiri:<id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Who made the role: the login of the API token's owner.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed_by": schema.StringAttribute{
				MarkdownDescription: "`terraform`: the Kiri dashboard shows the role with \"Managed by Terraform\".",
				Computed:            true,
			},
		},
	}
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *roleModel) fill(ctx context.Context, role apiRole, diags *diag.Diagnostics) {
	m.ID = types.StringValue(role.ID)
	if m.Name.IsNull() || m.Name.IsUnknown() || strings.TrimSpace(m.Name.ValueString()) != role.Name {
		m.Name = types.StringValue(role.Name)
	}
	if m.About.IsNull() || m.About.IsUnknown() || strings.TrimSpace(m.About.ValueString()) != role.About {
		m.About = types.StringValue(role.About)
	}
	allows, d := types.SetValueFrom(ctx, types.StringType, role.Allows)
	diags.Append(d...)
	m.Allows = allows
	m.ClusterRole = types.StringValue(role.ClusterRole)
	m.CreatedBy = strOrNull(role.CreatedBy)
	m.ManagedBy = types.StringValue(role.ManagedBy)
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	allows := stringSet(ctx, plan.Allows, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	made, err := r.client.CreateRole(ctx, roleCreate{Name: plan.Name.ValueString(), About: plan.About.ValueString(), Allows: allows})
	if err != nil {
		apiFailed(&resp.Diagnostics, "make the "+plan.Name.ValueString()+" role", err)
		return
	}
	plan.fill(ctx, made, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.GetRole(ctx, state.ID.ValueString())
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailed(&resp.Diagnostics, "read the role", err)
		return
	}
	if got.Builtin {
		resp.Diagnostics.AddError("Built-in role", "The built-in "+got.Name+" role can't be managed by Terraform: use its id, "+got.ID+", in kiri_access_binding.role.")
		return
	}
	state.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	about := plan.About.ValueString()
	allows := stringSet(ctx, plan.Allows, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.UpdateRole(ctx, plan.ID.ValueString(), rolePatch{About: &about, Allows: &allows})
	if err != nil {
		apiFailed(&resp.Diagnostics, "change the "+plan.Name.ValueString()+" role", err)
		return
	}
	plan.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteRole(ctx, state.ID.ValueString()); err != nil && !IsNotFound(err) {
		apiFailed(&resp.Diagnostics, "remove the "+state.Name.ValueString()+" role", err)
	}
}

func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if builtinRoles[id] {
		resp.Diagnostics.AddError("Built-in role", "The built-in roles (viewer, operator, admin) aren't imported: use their id in kiri_access_binding.role.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
