#!/usr/bin/env bash
# Changes the GitHub organisation that publishes the provider, everywhere it is named: the registry address in
# internal/provider/provider.go, the Go module path, the examples, docs and README.
# Usage: scripts/set-org.sh <new-org>      (run from the repository's root)
set -euo pipefail
new=${1:?usage: scripts/set-org.sh <new-org>}
[[ $new =~ ^[a-z0-9][a-z0-9-]*$ ]] || { echo "an organisation is lowercase letters, digits and dashes" >&2; exit 1; }
old=$(sed -n 's#^const Address = "registry.terraform.io/\([^/]*\)/kiri"#\1#p' internal/provider/provider.go)
[ -n "$old" ] || { echo "couldn't read the current organisation from internal/provider/provider.go" >&2; exit 1; }
[ "$old" != "$new" ] || { echo "already $new"; exit 0; }
git ls-files -z | xargs -0 grep -l --null -e "$old/" -e "NAMESPACE=$old" | while IFS= read -r -d '' f; do
  sed -i.bak -e "s#\([\"/ =]\)$old/#\1$new/#g" -e "s#^$old/#$new/#" -e "s#NAMESPACE=$old#NAMESPACE=$new#g" "$f" && rm -f "$f.bak"
  echo "changed $f"
done
go mod tidy
gofmt -l . | (! grep .) || { echo "gofmt needed after the change" >&2; exit 1; }
go build ./...
echo "now $new: run 'make generate' and commit the result"
