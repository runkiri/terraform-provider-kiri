// Package userdata renders Kiri Linux cloud bootstrap user-data, in-place host join scripts,
// and release artifact URLs.
package userdata

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// DefaultReleaseVersion is the latest Kiri Linux release used when no version is specified.
const DefaultReleaseVersion = "v0.4.0-alpha.4"

const (
	githubReleaseBase = "https://github.com/libracoder/kiri-linux/releases/download"
	githubRawBase     = "https://raw.githubusercontent.com/libracoder/kiri-linux"
)

// Params configures Kiri Linux bootstrap user-data consumed by kiri-initd on first boot
// (Hetzner IMDS, AWS IMDSv2, GCP Metadata, DigitalOcean Metadata, Azure IMDS, Proxmox NoCloud)
// as well as in-place Linux host join commands (`install.sh join`).
//
// Note: Endpoint, LanIface, and LanIP apply only to immutable Kiri OS user-data (`KV`, `TOML`,
// `Base64`); `install.sh join` does not accept those flags.
type Params struct {
	Version       string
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

// Rendered holds all cloud user-data and in-place host join encodings for a Kiri Linux node.
type Rendered struct {
	KV            string
	TOML          string
	Base64        string
	JoinCommand   string
	CloudInitJoin string
}

// NormalizeVersion ensures a non-empty release tag carries a leading "v" prefix.
func NormalizeVersion(version string) string {
	v := strings.TrimSpace(version)
	if v == "" {
		return DefaultReleaseVersion
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

func sanitizeKVValue(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func sortedLabelsString(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, fmt.Sprintf("%s=%s", k, labels[k]))
	}
	return strings.Join(pairs, ",")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Render builds kv, toml, base64-encoded Kiri Linux bootstrap user-data, and in-place host join
// commands (`install.sh join`) + `#cloud-config` YAML for stock Linux cloud VMs.
func Render(p Params) Rendered {
	var kvLines []string
	var tomlLines []string

	fleetURL := sanitizeKVValue(p.FleetURL)
	caFP := sanitizeKVValue(p.CAFingerprint)
	joinToken := sanitizeKVValue(p.JoinToken)
	hostname := sanitizeKVValue(p.Hostname)
	endpoint := sanitizeKVValue(p.Endpoint)
	lanIface := sanitizeKVValue(p.LanIface)
	lanIP := sanitizeKVValue(p.LanIP)
	rawLabels := sortedLabelsString(p.Labels)
	kvLabels := sanitizeKVValue(rawLabels)

	if fleetURL != "" {
		kvLines = append(kvLines, "kiri.fleet="+fleetURL)
		tomlLines = append(tomlLines, fmt.Sprintf("controller = %q", fleetURL))
	}
	if caFP != "" {
		kvLines = append(kvLines, "kiri.ca_fp="+caFP)
		tomlLines = append(tomlLines, fmt.Sprintf("ca_fingerprint = %q", caFP))
	}
	if joinToken != "" {
		kvLines = append(kvLines, "kiri.join="+joinToken)
		tomlLines = append(tomlLines, fmt.Sprintf("join_token = %q", joinToken))
	}
	if hostname != "" {
		kvLines = append(kvLines, "kiri.hostname="+hostname)
		tomlLines = append(tomlLines, fmt.Sprintf("hostname = %q", hostname))
	}
	if endpoint != "" {
		kvLines = append(kvLines, "kiri.endpoint="+endpoint)
		tomlLines = append(tomlLines, fmt.Sprintf("endpoint = %q", endpoint))
	}
	if p.MeshPort > 0 {
		kvLines = append(kvLines, "kiri.mesh_port="+strconv.FormatInt(p.MeshPort, 10))
		tomlLines = append(tomlLines, fmt.Sprintf("mesh_port = %d", p.MeshPort))
	}
	if lanIface != "" {
		kvLines = append(kvLines, "kiri.lan_iface="+lanIface)
		tomlLines = append(tomlLines, fmt.Sprintf("lan_iface = %q", lanIface))
	}
	if lanIP != "" {
		kvLines = append(kvLines, "kiri.lan_ip="+lanIP)
		tomlLines = append(tomlLines, fmt.Sprintf("lan_ip = %q", lanIP))
	}
	if kvLabels != "" {
		kvLines = append(kvLines, "kiri.labels="+kvLabels)
		tomlLines = append(tomlLines, fmt.Sprintf("labels = %q", kvLabels))
	}

	kv := ""
	if len(kvLines) > 0 {
		kv = "# Kiri Linux bootstrap user-data\n" + strings.Join(kvLines, "\n") + "\n"
	}

	toml := ""
	if len(tomlLines) > 0 {
		toml = "[fleet]\n" + strings.Join(tomlLines, "\n") + "\n"
	}

	joinCmd := ""
	cloudInitJoin := ""
	if fleetURL != "" && caFP != "" && joinToken != "" {
		ver := NormalizeVersion(p.Version)
		installURL := fmt.Sprintf("%s/%s/scripts/install.sh", githubRawBase, ver)
		args := []string{
			"join",
			"--version", shellQuote(ver),
			"--fleet", shellQuote(fleetURL),
			"--ca-fp", shellQuote(caFP),
			"--join", shellQuote(joinToken),
		}
		if hostname != "" {
			args = append(args, "--hostname", shellQuote(hostname))
		}
		if p.MeshPort > 0 {
			args = append(args, "--mesh-port", strconv.FormatInt(p.MeshPort, 10))
		}
		if rawLabels != "" {
			args = append(args, "--labels", shellQuote(rawLabels))
		}
		// Download to a temporary file before invoking sh so HTTP/network errors fail non-zero
		// instead of being masked by `curl | sudo sh` exiting 0 on empty stdin.
		joinCmd = fmt.Sprintf(
			"tmp=$(mktemp) && trap 'rm -f \"$tmp\"' EXIT && curl -fsSL %s -o \"$tmp\" && sudo sh \"$tmp\" %s",
			shellQuote(installURL),
			strings.Join(args, " "),
		)
		// Encode the shell command as a JSON string (valid YAML 1.2 scalar) to avoid YAML injection.
		yamlCmd, _ := json.Marshal(joinCmd)
		cloudInitJoin = fmt.Sprintf("#cloud-config\npackage_update: false\nruncmd:\n  - [\"sh\", \"-eu\", \"-c\", %s]\n", string(yamlCmd))
	}

	return Rendered{
		KV:            kv,
		TOML:          toml,
		Base64:        base64.StdEncoding.EncodeToString([]byte(kv)),
		JoinCommand:   joinCmd,
		CloudInitJoin: cloudInitJoin,
	}
}

// ReleaseArtifacts holds official Kiri Linux image download URLs for a version and CPU architecture.
type ReleaseArtifacts struct {
	Version          string
	Arch             string
	CloudRawGzURL    string
	ISOURL           string
	BundleURL        string
	ManifestURL      string
	VHDURL           string
	ChecksumsURL     string
	InstallScriptURL string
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
	v := NormalizeVersion(version)
	a := NormalizeArch(arch)
	base := fmt.Sprintf("%s/%s", githubReleaseBase, v)
	return ReleaseArtifacts{
		Version:          v,
		Arch:             a,
		CloudRawGzURL:    fmt.Sprintf("%s/kiri-linux-%s-%s-cloud.raw.gz", base, v, a),
		ISOURL:           fmt.Sprintf("%s/kiri-linux-%s-%s.iso", base, v, a),
		BundleURL:        fmt.Sprintf("%s/kiri-linux-%s-%s-bundle.tar.gz", base, v, a),
		ManifestURL:      fmt.Sprintf("%s/kiri-linux-%s-%s-manifest.json", base, v, a),
		VHDURL:           fmt.Sprintf("%s/kiri-linux-%s-%s-azure.vhd.gz", base, v, a),
		ChecksumsURL:     fmt.Sprintf("%s/SHA256SUMS", base),
		InstallScriptURL: fmt.Sprintf("%s/%s/scripts/install.sh", githubRawBase, v),
	}
}
