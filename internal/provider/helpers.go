package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/canestack/terraform-provider-kiri/internal/nodeclient"
)

func providerDataFrom(raw any, diags *diag.Diagnostics) *ProviderData {
	if raw == nil {
		return nil
	}
	pd, ok := raw.(*ProviderData)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *ProviderData, got %T", raw))
		return nil
	}
	return pd
}

func mapToStringMap(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return map[string]string{}
	}
	out := make(map[string]string)
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

func stringMapToTF(ctx context.Context, m map[string]string, diags *diag.Diagnostics) types.Map {
	if m == nil {
		m = map[string]string{}
	}
	val, d := types.MapValueFrom(ctx, types.StringType, m)
	diags.Append(d...)
	return val
}

func listToStringSlice(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return []string{}
	}
	var out []string
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

func setToStringSlice(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	if s.IsNull() || s.IsUnknown() {
		return []string{}
	}
	var out []string
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	sort.Strings(out)
	return out
}

func stringSliceToList(ctx context.Context, s []string, diags *diag.Diagnostics) types.List {
	if s == nil {
		s = []string{}
	}
	val, d := types.ListValueFrom(ctx, types.StringType, s)
	diags.Append(d...)
	return val
}

func stringSliceToSet(ctx context.Context, s []string, diags *diag.Diagnostics) types.Set {
	if s == nil {
		s = []string{}
	}
	val, d := types.SetValueFrom(ctx, types.StringType, s)
	diags.Append(d...)
	return val
}

func stringPtrValue(p *string) types.String {
	if p == nil || *p == "" {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

func parseDurationOrDefault(raw types.String, fallback time.Duration) (time.Duration, error) {
	if raw.IsNull() || raw.IsUnknown() || strings.TrimSpace(raw.ValueString()) == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw.ValueString()))
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", raw.ValueString(), err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("duration must be positive, got %q", raw.ValueString())
	}
	return d, nil
}

func waitUntil(ctx context.Context, timeout, interval time.Duration, check func(ctx context.Context) (bool, error)) error {
	deadline := time.Now().Add(timeout)
	for {
		done, err := check(ctx)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

type nodeConnectionAttrs struct {
	Endpoint      types.String
	CACertPEM     types.String
	ClientCertPEM types.String
	ClientKeyPEM  types.String
	CAFile        types.String
	ClientCert    types.String
	ClientKey     types.String
	ServerName    types.String
}

func buildNodeClient(a nodeConnectionAttrs) (*nodeclient.Client, error) {
	return nodeclient.New(nodeclient.Config{
		Endpoint:      a.Endpoint.ValueString(),
		CACertPEM:     a.CACertPEM.ValueString(),
		ClientCertPEM: a.ClientCertPEM.ValueString(),
		ClientKeyPEM:  a.ClientKeyPEM.ValueString(),
		CAFile:        a.CAFile.ValueString(),
		ClientCert:    a.ClientCert.ValueString(),
		ClientKey:     a.ClientKey.ValueString(),
		ServerName:    a.ServerName.ValueString(),
	})
}
