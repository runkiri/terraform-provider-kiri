package provider

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = (*accessBindingResource)(nil)
	_ resource.ResourceWithConfigure      = (*accessBindingResource)(nil)
	_ resource.ResourceWithImportState    = (*accessBindingResource)(nil)
	_ resource.ResourceWithValidateConfig = (*accessBindingResource)(nil)
)

type accessBindingResource struct{ client *Client }

func newAccessBindingResource() resource.Resource { return &accessBindingResource{} }

type bindingModel struct {
	ID        types.String `tfsdk:"id"`
	Subject   types.Object `tfsdk:"subject"`
	Role      types.String `tfsdk:"role"`
	Scope     types.Object `tfsdk:"scope"`
	ExpiresAt types.String `tfsdk:"expires_at"`
	ScopeName types.String `tfsdk:"scope_name"`
	CreatedBy types.String `tfsdk:"created_by"`
	CreatedAt types.String `tfsdk:"created_at"`
	ManagedBy types.String `tfsdk:"managed_by"`
}

type subjectModel struct {
	Kind types.String `tfsdk:"kind"`
	Name types.String `tfsdk:"name"`
}

type scopeModel struct {
	Kind types.String `tfsdk:"kind"`
	ID   types.String `tfsdk:"id"`
}

var (
	subjectTypes = map[string]attr.Type{"kind": types.StringType, "name": types.StringType}
	scopeTypes   = map[string]attr.Type{"kind": types.StringType, "id": types.StringType}
)

func (r *accessBindingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_access_binding"
}

func (r *accessBindingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Gives a person or group in the team a role on the whole team, one cluster or one project: who can open which cluster, and what they can do there. " +
			"On a cluster with the Kiri agent, the agent writes the matching Kubernetes role bindings itself; this resource never touches the cluster.\n\n" +
			"Kiri has no way to change a binding in place, so changing any argument removes the binding and gives it again.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The binding's id in Kiri.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"subject": schema.SingleNestedAttribute{
				MarkdownDescription: "Who gets the role.",
				Required:            true,
				PlanModifiers:       []planmodifier.Object{objectplanmodifier.RequiresReplace()},
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						MarkdownDescription: "`person` or `group`.",
						Required:            true,
						Validators:          []validator.String{stringvalidator.OneOf("person", "group")},
					},
					"name": schema.StringAttribute{
						MarkdownDescription: "A person's Kiri login (they must be in the team), or the name of one of the team's groups.",
						Required:            true,
						Validators:          []validator.String{stringvalidator.LengthBetween(1, 100)},
					},
				},
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "The role's id: `viewer`, `operator`, `admin`, or a team role's id (`kiri_role.<name>.id`).",
				Required:            true,
				PlanModifiers:       replace,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 40)},
			},
			"scope": schema.SingleNestedAttribute{
				MarkdownDescription: "Where the role applies.",
				Required:            true,
				PlanModifiers:       []planmodifier.Object{objectplanmodifier.RequiresReplace()},
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						MarkdownDescription: "`team` (every cluster), `cluster` or `project`.",
						Required:            true,
						Validators:          []validator.String{stringvalidator.OneOf("team", "cluster", "project")},
					},
					"id": schema.StringAttribute{
						MarkdownDescription: "The cluster's or project's id (`kiri_cluster.<name>.id`, `kiri_project.<name>.id`). Leave it out for `team`.",
						Optional:            true,
					},
				},
			},
			"expires_at": schema.StringAttribute{
				MarkdownDescription: "When the role ends by itself (RFC 3339, such as `2026-12-31T18:00:00Z`), up to 30 days ahead. Leave it out to keep it until it is removed. " +
					"When it runs out Kiri drops the binding, and Terraform then plans to give it again: move the time on, or remove the resource.",
				Optional:      true,
				PlanModifiers: replace,
			},
			"scope_name": schema.StringAttribute{
				MarkdownDescription: "The cluster's or project's name, or `the whole team`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Who gave the role: the login of the API token's owner.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the role was given (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed_by": schema.StringAttribute{
				MarkdownDescription: "`terraform`: the Kiri dashboard shows the binding read-only, with \"Managed by Terraform\".",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *accessBindingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *accessBindingResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m bindingModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.Scope.IsNull() && !m.Scope.IsUnknown() {
		var sc scopeModel
		resp.Diagnostics.Append(m.Scope.As(ctx, &sc, objectAsOptions)...)
		if !sc.Kind.IsUnknown() && !sc.ID.IsUnknown() {
			switch sc.Kind.ValueString() {
			case "team":
				if !sc.ID.IsNull() {
					resp.Diagnostics.AddAttributeError(path.Root("scope").AtName("id"), "The whole team takes no id", "Leave scope.id out when scope.kind is team.")
				}
			case "cluster", "project":
				if sc.ID.IsNull() {
					resp.Diagnostics.AddAttributeError(path.Root("scope").AtName("id"), "Scope needs an id", "Give the "+sc.Kind.ValueString()+"'s id in scope.id.")
				} else if _, err := parseID(sc.ID.ValueString(), sc.Kind.ValueString()); err != nil {
					resp.Diagnostics.AddAttributeError(path.Root("scope").AtName("id"), "Bad scope id", err.Error())
				}
			}
		}
	}
	if !m.ExpiresAt.IsNull() && !m.ExpiresAt.IsUnknown() {
		if _, err := time.Parse(time.RFC3339, m.ExpiresAt.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("expires_at"), "Bad time", "expires_at is a time such as 2026-12-31T18:00:00Z.")
		}
	}
}

// fill copies the binding into the model, keeping the configured spelling where Kiri means the same thing (a login's
// case, a time zone).
func (m *bindingModel) fill(ctx context.Context, b apiBinding, diags *diag.Diagnostics) {
	m.ID = idString(b.ID)
	var sub subjectModel
	if !m.Subject.IsNull() && !m.Subject.IsUnknown() {
		diags.Append(m.Subject.As(ctx, &sub, objectAsOptions)...)
	}
	name := b.Who.Name
	if strings.EqualFold(sub.Name.ValueString(), name) {
		name = sub.Name.ValueString()
	}
	subj, d := types.ObjectValue(subjectTypes, map[string]attr.Value{"kind": types.StringValue(b.Who.Kind), "name": types.StringValue(name)})
	diags.Append(d...)
	m.Subject = subj
	m.Role = types.StringValue(b.Role)
	scID := types.StringNull()
	if b.Scope.ID != nil {
		scID = idString(*b.Scope.ID)
	}
	sc, d := types.ObjectValue(scopeTypes, map[string]attr.Value{"kind": types.StringValue(b.Scope.Kind), "id": scID})
	diags.Append(d...)
	m.Scope = sc
	switch {
	case b.ExpiresAt == nil:
		m.ExpiresAt = types.StringNull()
	case !sameInstant(m.ExpiresAt.ValueString(), *b.ExpiresAt):
		m.ExpiresAt = types.StringValue(*b.ExpiresAt)
	}
	if b.Scope.Kind == "team" {
		m.ScopeName = types.StringValue("the whole team")
	} else {
		m.ScopeName = types.StringValue(b.Scope.Name)
	}
	m.CreatedBy = types.StringValue(b.By)
	m.CreatedAt = types.StringValue(b.At)
	m.ManagedBy = types.StringValue(b.ManagedBy)
}

func sameInstant(a, b string) bool {
	ta, err1 := time.Parse(time.RFC3339, a)
	tb, err2 := time.Parse(time.RFC3339, b)
	return err1 == nil && err2 == nil && ta.Equal(tb)
}

func (r *accessBindingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bindingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var sub subjectModel
	var sc scopeModel
	resp.Diagnostics.Append(plan.Subject.As(ctx, &sub, objectAsOptions)...)
	resp.Diagnostics.Append(plan.Scope.As(ctx, &sc, objectAsOptions)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := bindingCreate{
		Who:   bindingSubject{Kind: sub.Kind.ValueString(), Name: sub.Name.ValueString()},
		Role:  plan.Role.ValueString(),
		Scope: bindingScope{Kind: sc.Kind.ValueString()},
	}
	if !sc.ID.IsNull() && sc.Kind.ValueString() != "team" {
		id, err := parseID(sc.ID.ValueString(), sc.Kind.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("scope").AtName("id"), "Bad scope id", err.Error())
			return
		}
		in.Scope.ID = &id
	}
	if !plan.ExpiresAt.IsNull() {
		at := plan.ExpiresAt.ValueString()
		in.ExpiresAt = &at
	}
	made, err := r.client.CreateBinding(ctx, in)
	if err != nil {
		apiFailed(&resp.Diagnostics, "give "+sub.Name.ValueString()+" the "+in.Role+" role", err)
		return
	}
	plan.fill(ctx, made, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *accessBindingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "binding")
	if err != nil {
		resp.Diagnostics.AddError("Bad binding id", err.Error())
		return
	}
	got, err := r.client.GetBinding(ctx, id)
	if IsNotFound(err) {
		// Removed, or it ran out.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailed(&resp.Diagnostics, "read the access binding", err)
		return
	}
	state.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called with a change: every argument forces a new binding. It keeps the plan.
func (r *accessBindingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan bindingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *accessBindingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "binding")
	if err != nil {
		resp.Diagnostics.AddError("Bad binding id", err.Error())
		return
	}
	if err := r.client.DeleteBinding(ctx, id); err != nil && !IsNotFound(err) {
		apiFailed(&resp.Diagnostics, "take the role away", err)
	}
}

func (r *accessBindingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := parseID(req.ID, "binding"); err != nil {
		resp.Diagnostics.AddError("Bad binding id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subject"), types.ObjectNull(subjectTypes))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("scope"), types.ObjectNull(scopeTypes))...)
}
