package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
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
	_ resource.Resource                = (*hiveSecretResource)(nil)
	_ resource.ResourceWithConfigure   = (*hiveSecretResource)(nil)
	_ resource.ResourceWithImportState = (*hiveSecretResource)(nil)

	hiveSecretNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]*[a-z0-9])?$`)
)

type hiveSecretResource struct {
	pd *ProviderData
}

func NewHiveSecretResource() resource.Resource {
	return &hiveSecretResource{}
}

type hiveSecretModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Value         types.String `tfsdk:"value"`
	ValueBase64   types.String `tfsdk:"value_base64"`
	DeleteTimeout types.String `tfsdk:"delete_timeout"`
	Version       types.Int64  `tfsdk:"version"`
	Digest        types.String `tfsdk:"digest"`
	ByteLen       types.Int64  `tfsdk:"byte_len"`
	UpdatedAtMs   types.Int64  `tfsdk:"updated_at_ms"`
}

func (r *hiveSecretResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hive_secret"
}

func (r *hiveSecretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an encrypted, versioned Kiri Hive secret in `kiri-fleetd` (`PUT /api/v1/secrets/{name}`). Secrets are encrypted at rest with AES-256-GCM and mounted exclusively into worker container tmpfs at `/run/secrets/<name>` (mode `0400`). Note: `kiri-fleetd` rejects deletion (`409 Conflict`) while any draining task or retained Hive revision still references the secret.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Secret name.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique secret name (`a-z`, `0-9`, `-`, `_`, 1 to 63 chars, starting and ending with alphanumeric) referenced by Compose `secrets:` with `external: true`.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 63),
					stringvalidator.RegexMatches(hiveSecretNameRe, "must contain only lowercase ASCII letters, digits, '-', and '_', starting and ending with a lowercase letter or digit"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "UTF-8 secret plaintext. Mutually exclusive with `value_base64`. Maximum size is 64 KiB.",
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("value_base64")),
					stringvalidator.LengthAtLeast(1),
				},
			},
			"value_base64": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Base64-encoded binary secret bytes. Mutually exclusive with `value`. Maximum decoded size is 64 KiB.",
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("value")),
					stringvalidator.LengthAtLeast(1),
				},
			},
			"delete_timeout": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("60s"),
				MarkdownDescription: "Maximum duration to retry `DELETE /api/v1/secrets/{name}` on HTTP `409 Conflict` while tasks from a removed Hive finish draining. Defaults to `60s`.",
			},
			"version": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Monotonically increasing secret version assigned by `kiri-fleetd`. Pass `tostring(kiri_hive_secret.<name>.version)` into `kiri_hive.triggers` to roll containers on secret rotation without marking triggers sensitive.",
			},
			"digest": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "SHA-256 content digest (`sha256:<64 hex>`) returned by `kiri-fleetd` for Operator/Admin tokens. Marked sensitive because it is an unsalted digest of the secret bytes.",
			},
			"byte_len": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Secret payload size in bytes.",
			},
			"updated_at_ms": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Unix timestamp in milliseconds when this secret version was stored.",
			},
		},
	}
}

func (r *hiveSecretResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func buildPutSecretRequest(m hiveSecretModel) (fleetclient.PutHiveSecretRequest, error) {
	if !m.Value.IsNull() && !m.Value.IsUnknown() {
		v := m.Value.ValueString()
		return fleetclient.PutHiveSecretRequest{Value: &v}, nil
	}
	if !m.ValueBase64.IsNull() && !m.ValueBase64.IsUnknown() {
		raw := strings.TrimSpace(m.ValueBase64.ValueString())
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return fleetclient.PutHiveSecretRequest{}, fmt.Errorf("invalid base64 in value_base64: %w", err)
		}
		if len(decoded) == 0 {
			return fleetclient.PutHiveSecretRequest{}, fmt.Errorf("decoded value_base64 must not be empty")
		}
		return fleetclient.PutHiveSecretRequest{ValueB64: &raw}, nil
	}
	return fleetclient.PutHiveSecretRequest{}, fmt.Errorf("either value or value_base64 must be set")
}

func localSecretDigest(m hiveSecretModel) (string, bool) {
	if !m.Value.IsNull() && !m.Value.IsUnknown() {
		sum := sha256.Sum256([]byte(m.Value.ValueString()))
		return "sha256:" + hex.EncodeToString(sum[:]), true
	}
	if !m.ValueBase64.IsNull() && !m.ValueBase64.IsUnknown() {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.ValueBase64.ValueString()))
		if err != nil {
			return "", false
		}
		sum := sha256.Sum256(decoded)
		return "sha256:" + hex.EncodeToString(sum[:]), true
	}
	return "", false
}

func fillHiveSecretMeta(m *hiveSecretModel, meta *fleetclient.HiveSecretMetadata) {
	m.ID = types.StringValue(meta.Name)
	m.Name = types.StringValue(meta.Name)
	m.Version = types.Int64Value(meta.Version)
	if meta.Digest != "" {
		m.Digest = types.StringValue(meta.Digest)
	} else {
		m.Digest = types.StringNull()
	}
	m.ByteLen = types.Int64Value(meta.ByteLen)
	m.UpdatedAtMs = types.Int64Value(meta.UpdatedAtMs)
}

func (r *hiveSecretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var plan hiveSecretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := parseDurationOrDefault(plan.DeleteTimeout, 60*time.Second); err != nil {
		resp.Diagnostics.AddError("Invalid delete_timeout", err.Error())
		return
	}

	putReq, err := buildPutSecretRequest(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Kiri Hive secret value", err.Error())
		return
	}

	name := plan.Name.ValueString()
	existing, err := client.ListHiveSecrets(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to check existing Kiri Hive secrets", err.Error())
		return
	}
	for _, s := range existing {
		if s.Name == name {
			resp.Diagnostics.AddError(
				"Kiri Hive secret already exists",
				fmt.Sprintf("secret %q already exists in kiri-fleetd; import it with `terraform import kiri_hive_secret.<name> %s` instead of overwriting it", name, name),
			)
			return
		}
	}

	meta, err := client.PutHiveSecret(ctx, name, putReq)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Kiri Hive secret", err.Error())
		return
	}

	fillHiveSecretMeta(&plan, meta)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hiveSecretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state hiveSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	secrets, err := client.ListHiveSecrets(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list Kiri Hive secrets", err.Error())
		return
	}

	name := state.ID.ValueString()
	var found *fleetclient.HiveSecretMetadata
	for i := range secrets {
		if secrets[i].Name == name {
			found = &secrets[i]
			break
		}
	}
	if found == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// Detect out-of-band secret rotation when the server exposes the SHA-256 digest.
	if found.Digest != "" {
		if localDigest, ok := localSecretDigest(state); ok && localDigest != found.Digest {
			if !state.Value.IsNull() {
				state.Value = types.StringValue("")
			}
			if !state.ValueBase64.IsNull() {
				state.ValueBase64 = types.StringValue("")
			}
		}
	}

	fillHiveSecretMeta(&state, found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *hiveSecretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state, plan hiveSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := parseDurationOrDefault(plan.DeleteTimeout, 60*time.Second); err != nil {
		resp.Diagnostics.AddError("Invalid delete_timeout", err.Error())
		return
	}

	// Avoid bumping the server secret version if only delete_timeout changed.
	if plan.Value.Equal(state.Value) && plan.ValueBase64.Equal(state.ValueBase64) {
		plan.ID = state.ID
		plan.Version = state.Version
		plan.Digest = state.Digest
		plan.ByteLen = state.ByteLen
		plan.UpdatedAtMs = state.UpdatedAtMs
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	putReq, err := buildPutSecretRequest(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Kiri Hive secret value", err.Error())
		return
	}

	meta, err := client.PutHiveSecret(ctx, plan.Name.ValueString(), putReq)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update Kiri Hive secret", err.Error())
		return
	}

	fillHiveSecretMeta(&plan, meta)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *hiveSecretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	client, err := r.pd.RequireFleet()
	if err != nil {
		resp.Diagnostics.AddError("Kiri Fleet not configured", err.Error())
		return
	}

	var state hiveSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, err := parseDurationOrDefault(state.DeleteTimeout, 60*time.Second)
	if err != nil {
		timeout = 60 * time.Second
	}

	name := state.ID.ValueString()
	var lastConflict error
	err = waitUntil(ctx, timeout, 1*time.Second, func(ctx context.Context) (bool, error) {
		delErr := client.DeleteHiveSecret(ctx, name)
		if delErr == nil || fleetclient.IsNotFound(delErr) {
			return true, nil
		}
		if fleetclient.IsConflict(delErr) {
			lastConflict = delErr
			return false, nil
		}
		if fleetclient.IsTransient(delErr) {
			return false, nil
		}
		return false, delErr
	})
	if err != nil {
		if lastConflict != nil {
			resp.Diagnostics.AddError(
				"Failed to delete Kiri Hive secret (still in use)",
				fmt.Sprintf("%s. Wait for draining Hive tasks to terminate, or remove the referencing Hive if the secret is still pinned by a retained revision (timed out after %s)", lastConflict, timeout),
			)
			return
		}
		resp.Diagnostics.AddError("Failed to delete Kiri Hive secret", err.Error())
	}
}

func (r *hiveSecretResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("delete_timeout"), "60s")...)
}
