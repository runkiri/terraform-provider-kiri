package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// clientFrom takes the configured client out of a resource's or data source's ProviderData. It is nil before the
// provider is configured (Terraform validates configuration first), which callers allow.
func clientFrom(data any, diags *diag.Diagnostics) *Client {
	if data == nil {
		return nil
	}
	pd, ok := data.(*providerData)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *providerData, got %T. Please report this to the provider's maintainers.", data))
		return nil
	}
	return pd.client
}

// parseID reads a numeric id kept as a string in Terraform.
func parseID(s, what string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q isn't a %s id: Kiri's %s ids are whole numbers, as shown on the dashboard and in the address bar", s, what, what)
	}
	return id, nil
}

func idString(id int64) types.String { return types.StringValue(strconv.FormatInt(id, 10)) }

func strOrNull(p *string) types.String {
	if p == nil || *p == "" {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

func labelsValue(ctx context.Context, m map[string]string, diags *diag.Diagnostics) types.Map {
	if m == nil {
		m = map[string]string{}
	}
	v, d := types.MapValueFrom(ctx, types.StringType, m)
	diags.Append(d...)
	return v
}

func stringMap(ctx context.Context, v types.Map, diags *diag.Diagnostics) map[string]string {
	out := map[string]string{}
	if v.IsNull() || v.IsUnknown() {
		return out
	}
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

func stringList(ctx context.Context, v types.List, diags *diag.Diagnostics) []string {
	out := []string{}
	if v.IsNull() || v.IsUnknown() {
		return out
	}
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

func stringSet(ctx context.Context, v types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if v.IsNull() || v.IsUnknown() {
		return out
	}
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

// apiFailed adds an error for a failed call, in plain words.
func apiFailed(diags *diag.Diagnostics, doing string, err error) {
	diags.AddError("Couldn't "+doing, err.Error())
}

// objectAsOptions reads nested attributes into a model; unknown and null values stay as they are.
var objectAsOptions = basetypes.ObjectAsOptions{}
