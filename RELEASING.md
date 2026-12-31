# Releasing `canestack/kiri`

This document covers both day-to-day releases (fully automated, no browser UI) and the one-time Terraform Registry / GPG bootstrap process (for disaster recovery, key rotation, or publishing additional providers under `canestack`).

---

## Automated vs. UI-only steps

| Action | Needs HCP Terraform UI? | How it works |
| --- | --- | --- |
| Publish a new version (`v0.1.1`, `v0.2.0`, etc.) | **No** | Push a `v*` git tag. GitHub Actions builds, signs, and creates the GitHub Release; the Terraform Registry webhook indexes it automatically within ~30 seconds. |
| Claim a new public namespace | **Yes (one-time)** | HashiCorp requires interactive GitHub App + GitHub OAuth verification in HCP Terraform (`Registry -> Public namespaces`). There is no public API for initial public namespace claims. |
| Connect a brand-new `terraform-provider-*` repo | **Yes (one-time per repo)** | Done once under `Public namespaces -> <namespace> -> Publish -> Provider`. |
| Add or rotate a public namespace GPG key | **Yes (rare)** | Done under `Public namespaces -> <namespace> -> Settings -> GPG Keys`. |
| Publish to OpenTofu Registry | **No** | Git PR to `opentofu/registry` (no web UI required). |

---

## Day-to-day release (no UI)

Everything is already wired for `canestack/terraform-provider-kiri`. To ship a new version:

1. **Run tests and regenerate docs**:
   ```sh
   make generate
   make test
   ```
   Confirm `git status` is clean after `make generate` (or commit updated `docs/`).

2. **Update [CHANGELOG.md](CHANGELOG.md)** and push to `main`.

3. **Tag and push**:
   ```sh
   git tag -a v0.1.1 -m "Release v0.1.1"
   git push origin v0.1.1
   ```

4. **Watch the GitHub Actions release workflow** (`.github/workflows/release.yml`):
   ```sh
   gh run watch --repo canestack/terraform-provider-kiri
   ```
   GoReleaser (`.goreleaser.yml`) builds 8 platform zips (`linux`, `darwin`, `windows`, `freebsd` x `amd64`, `arm64`), includes `terraform-registry-manifest.json` (`protocol_versions: ["6.0"]`), computes `SHA256SUMS`, signs it with `GPG_PRIVATE_KEY` + `PASSPHRASE` (`SHA256SUMS.sig`), and publishes a non-draft GitHub Release.

5. **Verify the public Terraform Registry indexed the new version** (usually 10 to 30 seconds after the GitHub Release finishes):
   ```sh
   curl -fsS https://registry.terraform.io/v1/providers/canestack/kiri/versions | jq .
   ```

6. **Run a live `terraform init` smoke test** (passing `TF_CLI_CONFIG_FILE=/dev/null` so any local `~/.terraformrc` `dev_overrides` do not bypass the Registry):
   ```sh
   tmpdir=$(mktemp -d)
   cat <<'EOF' > "$tmpdir/main.tf"
   terraform {
     required_providers {
       kiri = {
         source  = "canestack/kiri"
         version = "0.1.1"
       }
     }
   }
   EOF
   (cd "$tmpdir" && TF_CLI_CONFIG_FILE=/dev/null terraform init)
   rm -rf "$tmpdir"
   ```
   Confirm the output shows `Installed canestack/kiri v0.1.1 (self-signed, key ID 8E0AFD67B0DE100F)`.

---

## Current signing key metadata

- **UID**: `Kiri Releases <releases@runkiri.com>`
- **Algorithm**: RSA-4096
- **Key ID**: `8E0AFD67B0DE100F`
- **Fingerprint**: `0AD260FFC790BFB2F76F67F78E0AFD67B0DE100F`
- **GitHub Actions secrets**: `GPG_PRIVATE_KEY`, `PASSPHRASE`

---

## One-time bootstrap (for a new namespace or new provider)

Keep these steps and gotchas in mind if you ever publish another provider or re-bootstrap from scratch.

### 1. Repository naming rule
The Terraform Registry derives the provider address from the GitHub repository name:
- Repo: `github.com/<org>/terraform-provider-<name>`
- Registry address: `<org>/<name>` (for example, `canestack/terraform-provider-kiri` -> `canestack/kiri`)

Do not include `provider` inside `<name>`, or users would have to write `source = "canestack/provider-kiri"`.

### 2. Generate and back up the GPG signing key
Generate a dedicated RSA-4096 signing key with a strong passphrase:
```sh
gpg --full-generate-key   # RSA and RSA, 4096 bits, UID: "Kiri Releases <releases@runkiri.com>"
```
Export the public key, encrypted private key, and revocation certificate, and store the private key backup + revocation cert in an encrypted backup location (never commit them to Git):
```sh
gpg --armor --export <FINGERPRINT> > kiri-terraform-gpg-public.asc
gpg --armor --export-secret-keys <FINGERPRINT> > kiri-terraform-gpg-private.asc
gpg --output kiri-terraform-gpg-revocation.rev --gen-revoke <FINGERPRINT>
```
Upload the private key and passphrase to GitHub Actions secrets:
```sh
gh secret set GPG_PRIVATE_KEY --repo canestack/terraform-provider-kiri < kiri-terraform-gpg-private.asc
printf '%s' "$PASSPHRASE" | gh secret set PASSPHRASE --repo canestack/terraform-provider-kiri
```

### 3. Cut the initial `v0.1.0` GitHub Release first
Push `v0.1.0` and verify all 11 release assets exist on GitHub (`8` platform zips, `*_manifest.json`, `*_SHA256SUMS`, `*_SHA256SUMS.sig`) before connecting the repo in HCP Terraform.

### 4. Claim the public namespace in HCP Terraform (UI)
1. Sign in at `https://app.terraform.io`.
2. Open **Registry -> Public namespaces -> Claim namespace**.
   - **Gotcha (free-tier org limit)**: HCP Terraform limits free accounts to one private organization. You do **not** need a new HCP Terraform org named `canestack`. Claim the `canestack` public namespace inside your existing HCP Terraform org; the private org name is never visible on `registry.terraform.io`.
3. Click **Continue with GitHub**.
   - **Gotcha (popup blocker)**: HCP Terraform opens an OAuth popup (`torii`). Make sure popups are allowed for `app.terraform.io`.
   - **Gotcha (org OAuth grant)**: During GitHub OAuth authorization, explicitly click **Grant** next to the `canestack` GitHub organization so HCP Terraform can list `canestack` repositories.
4. Install the **Terraform Cloud** GitHub App on the `canestack` GitHub organization (either all repositories or selected `terraform-provider-*` repositories).
5. Select `canestack` and click **Claim Namespace**.
   - **Gotcha (async validation)**: The **Claim Namespace** button stays disabled briefly while HCP Terraform checks namespace availability in the background; wait a second for it to enable.

### 5. Add the public GPG key BEFORE publishing
1. Go to **Public namespaces -> `canestack` -> Settings -> GPG Keys**.
2. Click **New GPG Key**, paste the full ASCII-armored `-----BEGIN PGP PUBLIC KEY BLOCK-----` public key, and save.
3. Verify Key ID `8E0AFD67B0DE100F` appears in the table.

### 6. Publish the provider
1. Go to **Public namespaces -> `canestack` -> Publish -> Provider**.
2. Select `terraform-provider-kiri`, pick a category (`Container Orchestration`), accept the Terms of Use, and click **Publish provider**.
3. HCP Terraform installs the release webhook and immediately syncs all existing semantic-version tags.

---

## Rotating the GPG key

1. Generate a new RSA-4096 key and back up its private key + revocation certificate.
2. Add the **new** public key under **Public namespaces -> `canestack` -> Settings -> GPG Keys** (keep the old public key registered so older releases remain verifiable).
3. Update `GPG_PRIVATE_KEY` and `PASSPHRASE` in GitHub Actions secrets.
4. Cut the next release tag and verify `terraform init` reports the new Key ID.
5. Only delete/revoke the old key if it was compromised.

---

## Troubleshooting

- **Registry did not pick up a new tag**: Check that the GitHub Release is not a draft, contains `*_manifest.json`, `*_SHA256SUMS`, and `*_SHA256SUMS.sig`, and that the signing key ID matches a GPG key listed under `canestack -> Settings -> GPG Keys`. You can trigger a manual resync from the HCP Terraform provider page if a webhook delivery failed.
- **`terraform init` uses a local binary instead of the Registry**: Check `~/.terraformrc` for `dev_overrides` and test with `TF_CLI_CONFIG_FILE=/dev/null terraform init`.
- **Missing repo in Publish Provider dropdown**: Check the Terraform Cloud GitHub App permissions for the `canestack` organization and verify the repo name starts with `terraform-provider-`.
