package provider

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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
	_ resource.Resource                = (*clusterResource)(nil)
	_ resource.ResourceWithConfigure   = (*clusterResource)(nil)
	_ resource.ResourceWithImportState = (*clusterResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*clusterResource)(nil)
)

var (
	clusterNameRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	labelKeyRe    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`)
	labelValueRe  = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9._-]{0,61}[A-Za-z0-9])?)?$`)
)

const (
	statusWaiting   = "waiting"
	statusExpired   = "expired"
	statusConnected = "connected"
)

type clusterResource struct{ client *Client }

func newClusterResource() resource.Resource { return &clusterResource{} }

type clusterModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Labels            types.Map    `tfsdk:"labels"`
	AllLabels         types.Map    `tfsdk:"all_labels"`
	Note              types.String `tfsdk:"note"`
	Status            types.String `tfsdk:"status"`
	NamePending       types.Bool   `tfsdk:"name_pending"`
	JoinCode          types.String `tfsdk:"join_code"`
	JoinExpiresAt     types.String `tfsdk:"join_expires_at"`
	APIHost           types.String `tfsdk:"api_host"`
	Distribution      types.String `tfsdk:"distribution"`
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	ConnectedAt       types.String `tfsdk:"connected_at"`
	AddedBy           types.String `tfsdk:"added_by"`
	ManagedBy         types.String `tfsdk:"managed_by"`
}

func (r *clusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster"
}

func (r *clusterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Kubernetes cluster in Kiri Cloud. Making one makes a **waiting** cluster and a one-time `join_code`; " +
			"the cluster joins when the Kiri agent, installed in it with that code (for example with HashiCorp's `helm_release`), connects. " +
			"The agent then fills in its address, provider and Kubernetes version.\n\n" +
			"Kiri Cloud never stores a way into the cluster: no kubeconfig, token or certificate. Destroying this resource removes the " +
			"cluster from Kiri (with the access bindings and join codes on it); the cluster itself and the agent in it are left alone, " +
			"so uninstall the agent too (destroying its `helm_release` does).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The cluster's id in Kiri.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The cluster's name in Kiri: 1 to 63 lowercase letters, digits and dashes. Leave it out and Kiri gives a placeholder such as `cluster-3fa9c1`, which an agent that knows the cluster's own name replaces when it joins. Setting `name` later renames the cluster.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{keepNameUnlessPending{}},
				Validators: []validator.String{
					stringvalidator.RegexMatches(clusterNameRe, "must be 1 to 63 lowercase letters, digits and dashes, not starting or ending with a dash"),
				},
			},
			"labels": schema.MapAttribute{
				MarkdownDescription: "Labels Kiri uses to pick clusters (policies, templates, filters): up to 16. Labels the team's cluster templates add, or that were added outside this resource, are kept and listed in `all_labels`.",
				Optional:            true,
				ElementType:         types.StringType,
				Validators: []validator.Map{
					mapvalidator.SizeAtMost(16),
					mapvalidator.KeysAre(stringvalidator.RegexMatches(labelKeyRe, "label keys are up to 63 letters, digits, dashes, underscores and dots, starting and ending with a letter or digit")),
					mapvalidator.ValueStringsAre(stringvalidator.RegexMatches(labelValueRe, "label values are up to 63 letters, digits, dashes, underscores and dots, starting and ending with a letter or digit")),
				},
			},
			"all_labels": schema.MapAttribute{
				MarkdownDescription: "Every label on the cluster: `labels` plus any the team's cluster templates added.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"note": schema.StringAttribute{
				MarkdownDescription: "A note for the team, up to 500 characters.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				Validators:          []validator.String{stringvalidator.LengthAtMost(500)},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`waiting` (its agent hasn't joined and a join code is live), `expired` (every join code ran out before the agent joined; the next apply makes a new code) or `connected` (its agent joined).",
				Computed:            true,
			},
			"name_pending": schema.BoolAttribute{
				MarkdownDescription: "True while `name` is a placeholder the agent may replace when it joins; false once the agent has joined or a name was given.",
				Computed:            true,
			},
			"join_code": schema.StringAttribute{
				MarkdownDescription: "The one-time code (`kdj_...`) the Kiri agent joins with: pass it to the agent chart's `joinCode`. " +
					"It works **once**, for **24 hours**, and is only known to Terraform from the apply that made it (it is empty after `terraform import`). " +
					"If it runs out before the agent joins, the next apply makes a new one. Treat it as a secret: it is marked sensitive and is kept in the state.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"join_expires_at": schema.StringAttribute{
				MarkdownDescription: "When the newest join code runs out (RFC 3339); null once the agent has joined or every code ran out.",
				Computed:            true,
			},
			"api_host": schema.StringAttribute{
				MarkdownDescription: "The cluster's public API address (host and port), as its agent reports it; empty until then, or when the agent can't find it.",
				Computed:            true,
			},
			"distribution": schema.StringAttribute{
				MarkdownDescription: "Where the cluster runs, as its agent reports it: `eks`, `gke`, `aks`, `doks`, `openshift`, `rancher`, `k3s`, `k0s`, `kind`, `minikube`, `talos` or `other`. (The Kiri API calls this `provider`, a reserved word in Terraform.)",
				Computed:            true,
			},
			"kubernetes_version": schema.StringAttribute{
				MarkdownDescription: "The cluster's Kubernetes version, as its agent reports it.",
				Computed:            true,
			},
			"connected_at": schema.StringAttribute{
				MarkdownDescription: "When the agent joined (RFC 3339); null until then.",
				Computed:            true,
			},
			"added_by": schema.StringAttribute{
				MarkdownDescription: "Who made the cluster in Kiri: the login of the API token's owner.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed_by": schema.StringAttribute{
				MarkdownDescription: "`terraform`: the Kiri dashboard shows the cluster read-only, with \"Managed by Terraform\".",
				Computed:            true,
			},
		},
	}
}

func (r *clusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan keeps the plan honest about what an apply changes: a placeholder name may be replaced by the agent,
// all_labels follows labels, and an expired join code is renewed.
func (r *clusterResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var state, plan, config clusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.Labels.Equal(state.Labels) {
		plan.AllLabels = types.MapUnknown(types.StringType)
	} else {
		plan.AllLabels = state.AllLabels
	}
	if state.Status.ValueString() == statusExpired {
		plan.JoinCode = types.StringUnknown()
		plan.JoinExpiresAt = types.StringUnknown()
		plan.Status = types.StringUnknown()
		resp.Diagnostics.AddWarning("The cluster's join code ran out",
			"Cluster "+state.Name.ValueString()+"'s join code ran out before its agent joined. This apply makes a new one (join_code changes), so anything that passes it to the agent chart is updated too.")
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// keepNameUnlessPending is UseStateForUnknown for name, except while the name is a placeholder: then an apply that
// changes the cluster may find the agent has named it, so the name stays unknown in that plan.
type keepNameUnlessPending struct{}

func (keepNameUnlessPending) Description(context.Context) string {
	return "Keeps the cluster's name from the state unless it is a placeholder the agent may replace."
}

func (m keepNameUnlessPending) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepNameUnlessPending) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() {
		return
	}
	var pending types.Bool
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("name_pending"), &pending)...)
	if pending.ValueBool() {
		return
	}
	resp.PlanValue = req.StateValue
}

// fill copies what Kiri Cloud says into the model, keeping the configured values where Kiri only tidied them.
func (m *clusterModel) fill(ctx context.Context, c apiCluster, diags *diag.Diagnostics) {
	m.ID = idString(c.ID)
	m.Name = types.StringValue(c.Name)
	all := c.Labels
	if all == nil {
		all = map[string]string{}
	}
	m.AllLabels = labelsValue(ctx, all, diags)
	if !m.Labels.IsNull() && !m.Labels.IsUnknown() {
		mine := stringMap(ctx, m.Labels, diags)
		kept := map[string]string{}
		for k := range mine {
			if v, ok := all[k]; ok {
				kept[k] = v
			}
		}
		m.Labels = labelsValue(ctx, kept, diags)
	}
	if m.Note.IsNull() || m.Note.IsUnknown() || cleanNote(m.Note.ValueString()) != c.Note {
		m.Note = types.StringValue(c.Note)
	}
	m.Status = types.StringValue(c.Status)
	m.NamePending = types.BoolValue(c.NamePending)
	m.JoinExpiresAt = strOrNull(c.JoinExpiresAt)
	m.APIHost = types.StringValue(c.APIHost)
	m.Distribution = strOrNull(c.Provider)
	m.KubernetesVersion = strOrNull(c.KubernetesVersion)
	m.ConnectedAt = strOrNull(c.ConnectedAt)
	m.AddedBy = types.StringValue(c.AddedBy)
	m.ManagedBy = types.StringValue(c.ManagedBy)
	if m.JoinCode.IsUnknown() {
		m.JoinCode = types.StringNull()
	}
}

// cleanNote is how Kiri Cloud keeps a note: trimmed, without control characters.
func cleanNote(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func (r *clusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clusterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := clusterCreate{Labels: stringMap(ctx, plan.Labels, &resp.Diagnostics), Note: plan.Note.ValueString()}
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		n := plan.Name.ValueString()
		in.Name = &n
	}
	if resp.Diagnostics.HasError() {
		return
	}
	made, err := r.client.CreateCluster(ctx, in)
	if err != nil {
		apiFailed(&resp.Diagnostics, "add the cluster to Kiri", err)
		return
	}
	plan.JoinCode = types.StringValue(made.JoinCode)
	plan.fill(ctx, made, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "cluster")
	if err != nil {
		resp.Diagnostics.AddError("Bad cluster id", err.Error())
		return
	}
	got, err := r.client.GetCluster(ctx, id)
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailed(&resp.Diagnostics, "read the cluster", err)
		return
	}
	state.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state clusterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "cluster")
	if err != nil {
		resp.Diagnostics.AddError("Bad cluster id", err.Error())
		return
	}
	var patch clusterPatch
	send := false
	if !plan.Name.IsUnknown() && !plan.Name.IsNull() && plan.Name.ValueString() != state.Name.ValueString() {
		n := plan.Name.ValueString()
		patch.Name, send = &n, true
	}
	if !plan.Note.Equal(state.Note) {
		n := plan.Note.ValueString()
		patch.Note, send = &n, true
	}
	if !plan.Labels.Equal(state.Labels) {
		// Labels Terraform doesn't keep (added by templates or by hand) stay; the ones it keeps are what the file says.
		mine := stringMap(ctx, state.Labels, &resp.Diagnostics)
		all := stringMap(ctx, state.AllLabels, &resp.Diagnostics)
		next := stringMap(ctx, plan.Labels, &resp.Diagnostics)
		for k, v := range all {
			if _, kept := mine[k]; !kept {
				if _, set := next[k]; !set {
					next[k] = v
				}
			}
		}
		patch.Labels, send = &next, true
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if send {
		if _, err := r.client.UpdateCluster(ctx, id, patch); err != nil {
			apiFailed(&resp.Diagnostics, "change the cluster", err)
			return
		}
	}
	plan.JoinCode = state.JoinCode
	if state.Status.ValueString() == statusExpired {
		code, err := r.client.NewJoinCode(ctx, id)
		if err != nil {
			apiFailed(&resp.Diagnostics, "make a new join code for the cluster", err)
			return
		}
		plan.JoinCode = types.StringValue(code.Code)
	}
	got, err := r.client.GetCluster(ctx, id)
	if err != nil {
		apiFailed(&resp.Diagnostics, "read the cluster", err)
		return
	}
	plan.fill(ctx, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := parseID(state.ID.ValueString(), "cluster")
	if err != nil {
		resp.Diagnostics.AddError("Bad cluster id", err.Error())
		return
	}
	if err := r.client.DeleteCluster(ctx, id); err != nil && !IsNotFound(err) {
		apiFailed(&resp.Diagnostics, "remove the cluster from Kiri", err)
	}
}

// ImportState takes a cluster's id. The join code isn't known after an import: run
// `terraform apply -replace` or make a new code on the dashboard to install the agent again.
func (r *clusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := parseID(req.ID, "cluster"); err != nil {
		resp.Diagnostics.AddError("Bad cluster id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("join_code"), types.StringNull())...)
}
