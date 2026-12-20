// Package userdata renders Kiri Linux cloud bootstrap user-data and release artifact URLs.
package userdata

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// DefaultReleaseVersion is the latest Kiri Linux release used when no version is specified.
const DefaultReleaseVersion = "v0.3.0-alpha.2"

const githubReleaseBase = "https://github.com/libracoder/kiri-linux/releases/download"

// Params configures Kiri Linux bootstrap user-data consumed by kiri-initd on first boot
// (Hetzner IMDS, AWS IMDSv2, GCP Metadata, DigitalOcean Metadata, Azure IMDS, Proxmox NoCloud).
type Params struct {
	FleetURL      string
	CAFingerprint string
	JoinToken     string
	Hostname      string
	Endpoint      string
	MeshPort      int64
	LanIface      string
	LanIP         string
	Labels        map[string]string
}

// Rendered holds all cloud user-data encodings for a Kiri Linux node.
type Rendered struct {
	KV     string
	TOML   string
	Base64 string
}

// Render builds kv, toml, and base64-encoded Kiri Linux bootstrap user-data.
func Render(p Params) Rendered {
	var kvLines []string
	var tomlLines []string

	if v := strings.TrimSpace(p.FleetURL); v != "" {
		kvLines = append(kvLines, "kiri.fleet="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("controller = %q", v))
	}
	if v := strings.TrimSpace(p.CAFingerprint); v != "" {
		kvLines = append(kvLines, "kiri.ca_fp="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("ca_fingerprint = %q", v))
	}
	if v := strings.TrimSpace(p.JoinToken); v != "" {
		kvLines = append(kvLines, "kiri.join="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("join_token = %q", v))
	}
	if v := strings.TrimSpace(p.Hostname); v != "" {
		kvLines = append(kvLines, "kiri.hostname="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("hostname = %q", v))
	}
	if v := strings.TrimSpace(p.Endpoint); v != "" {
		kvLines = append(kvLines, "kiri.endpoint="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("endpoint = %q", v))
	}
	if p.MeshPort > 0 {
		kvLines = append(kvLines, "kiri.mesh_port="+strconv.FormatInt(p.MeshPort, 10))
		tomlLines = append(tomlLines, fmt.Sprintf("mesh_port = %d", p.MeshPort))
	}
	if v := strings.TrimSpace(p.LanIface); v != "" {
		kvLines = append(kvLines, "kiri.lan_iface="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("lan_iface = %q", v))
	}
	if v := strings.TrimSpace(p.LanIP); v != "" {
		kvLines = append(kvLines, "kiri.lan_ip="+v)
		tomlLines = append(tomlLines, fmt.Sprintf("lan_ip = %q", v))
	}
	if len(p.Labels) > 0 {
		keys := make([]string, 0, len(p.Labels))
		for k := range p.Labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pairs := make([]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, fmt.Sprintf("%s=%s", k, p.Labels[k]))
		}
		joined := strings.Join(pairs, ",")
		kvLines = append(kvLines, "kiri.labels="+joined)
		tomlLines = append(tomlLines, fmt.Sprintf("labels = %q", joined))
	}

	kv := ""
	if len(kvLines) > 0 {
		kv = "# Kiri Linux bootstrap user-data\n" + strings.Join(kvLines, "\n") + "\n"
	}

	toml := ""
	if len(tomlLines) > 0 {
		toml = "[fleet]\n" + strings.Join(tomlLines, "\n") + "\n"
	}

	return Rendered{
		KV:     kv,
		TOML:   toml,
		Base64: base64.StdEncoding.EncodeToString([]byte(kv)),
	}
}

// ReleaseArtifacts holds official Kiri Linux image download URLs for a version and CPU architecture.
type ReleaseArtifacts struct {
	Version       string
	Arch          string
	CloudRawGzURL string
	ISOURL        string
	VHDURL        string
	ChecksumsURL  string
}

// NormalizeArch maps common architecture aliases to Kiri Linux release arch names (x86_64 or aarch64).
func NormalizeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "arm64", "aarch64":
		return "aarch64"
	default:
		return "x86_64"
	}
}

// Artifacts returns the official Kiri Linux release artifact URLs for a version and architecture.
func Artifacts(version, arch string) ReleaseArtifacts {
	v := strings.TrimSpace(version)
	if v == "" {
		v = DefaultReleaseVersion
	}
	a := NormalizeArch(arch)
	base := fmt.Sprintf("%s/%s", githubReleaseBase, v)
	return ReleaseArtifacts{
		Version:       v,
		Arch:          a,
		CloudRawGzURL: fmt.Sprintf("%s/kiri-linux-%s-%s-cloud.raw.gz", base, v, a),
		ISOURL:        fmt.Sprintf("%s/kiri-linux-%s-%s.iso", base, v, a),
		VHDURL:        fmt.Sprintf("%s/kiri-linux-%s-%s-azure.vhd.gz", base, v, a),
		ChecksumsURL:  fmt.Sprintf("%s/SHA256SUMS", base),
	}
}
