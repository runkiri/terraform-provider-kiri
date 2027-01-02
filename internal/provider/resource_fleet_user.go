package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/fleetclient"
)

var (
	_ resource.Resource              = (*fleetUserResource)(nil)
	_ resource.ResourceWithConfigure = (*fleetUserResource)(nil)
)

type fleetUserResource struct {
	pd *ProviderData
}

func NewFleetUserResource() resource.Resource {
	return &fleetUserResource{}
}

type fleetUserModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Email       types.String `tfsdk:"email"`
	Role        types.String `tfsdk:"role"`
	Token       types.String `tfsdk:"token"`
	TokenPrefix types.String `tfsdk:"token_prefix"`
	Revoked     types.Bool   `tfsdk:"revoked"`
}

func (r *fleetUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fleet_user"
}

func (r *fleetUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Team RBAC user API token (`POST /api/v1/users`, `DELETE /api/v1/users/:id`). Requires an `admin` Fleet token and a Kiri Enterprise controller licensed with the `sso` module.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "User ID (`usr_...`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name or service account identifier (for example `ci-deployer`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"email": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "Optional email address for audit logs.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"role": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("operator"),
				MarkdownDescription: "RBAC role: `viewer`, `operator`, or `admin`. Defaults to `operator`.",
				Validators:          []validator.String{stringvalidator.OneOf("viewer", "operator", "admin")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"token": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Plaintext Bearer API token returned once on user creation.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"token_prefix": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Non-secret prefix identifying this token.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"revoked": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether this user token has been revoked.",
			},
		},
	}
}

func (r *fleetUserResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *fleetUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan fleetUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := client.CreateUser(ctx, fleetclient.CreateUserRequest{
		Name:  plan.Name.ValueString(),
		Email: plan.Email.ValueString(),
		Role:  plan.Role.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Kiri Fleet user", err.Error())
		return
	}

	plan.ID = types.StringValue(created.User.ID)
	plan.Name = types.StringValue(created.User.Name)
	plan.Email = types.StringValue(created.User.Email)
	plan.Role = types.StringValue(created.User.Role)
	plan.Token = types.StringValue(created.Token)
	plan.TokenPrefix = types.StringValue(created.User.TokenPrefix)
	plan.Revoked = types.BoolValue(created.User.Revoked)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *fleetUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	users, err := client.ListUsers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kiri Fleet users", err.Error())
		return
	}

	var found *fleetclient.TeamUserSummary
	for i := range users {
		if users[i].ID == state.ID.ValueString() {
			found = &users[i]
			break
		}
	}
	if found == nil || found.Revoked {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Name = types.StringValue(found.Name)
	state.Email = types.StringValue(found.Email)
	state.Role = types.StringValue(found.Role)
	state.TokenPrefix = types.StringValue(found.TokenPrefix)
	state.Revoked = types.BoolValue(found.Revoked)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *fleetUserResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("In-place update not supported", "All attributes of kiri_fleet_user require replacement.")
}

func (r *fleetUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state fleetUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := client.RevokeUser(ctx, state.ID.ValueString()); err != nil && !fleetclient.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to revoke Kiri Fleet user", err.Error())
	}
}
