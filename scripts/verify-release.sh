set -euo pipefail

if [ "$#" -ne 1 ] || ! [[ "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo 'Usage: TALLY_RELEASE_PUBLIC_KEY=/path/to/key TALLY_RELEASE_FINGERPRINT=FINGERPRINT verify-release VERSION' >&2
  exit 1
fi
: "${TALLY_RELEASE_PUBLIC_KEY:?Set the trusted public key file}"
: "${TALLY_RELEASE_FINGERPRINT:?Set the trusted full fingerprint}"
fingerprint="$(printf '%s' "$TALLY_RELEASE_FINGERPRINT" | tr '[:lower:]' '[:upper:]')"
[[ "$fingerprint" =~ ^([0-9A-F]{40}|[0-9A-F]{64})$ ]]
version="$1"
name="terraform-provider-tally_${version}"
base="https://github.com/takeokunn/terraform-provider-tally/releases/download/v${version}"
registry="https://registry.terraform.io/v1/providers/takeokunn/tally/${version}/download"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export GNUPGHOME="$work/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --batch --import "$TALLY_RELEASE_PUBLIC_KEY"
curl -fsSL "$base/${name}_SHA256SUMS" -o "$work/SHA256SUMS"
curl -fsSL "$base/${name}_SHA256SUMS.sig" -o "$work/SHA256SUMS.sig"
gpg --batch --status-fd 1 --verify "$work/SHA256SUMS.sig" "$work/SHA256SUMS" > "$work/signature-status"
awk -v f="$fingerprint" '
  $1 == "[GNUPG:]" && $2 ~ /^(EXPSIG|EXPKEYSIG|REVKEYSIG|KEYEXPIRED|SIGEXPIRED|KEYREVOKED)$/ { bad=1 }
  $1 == "[GNUPG:]" && $2 == "GOODSIG" { good++ }
  $1 == "[GNUPG:]" && $2 == "VALIDSIG" { valid++; if ($3 == f || $NF == f) trusted++ }
  END { exit !(good == 1 && valid == 1 && trusted == 1 && !bad) }
' "$work/signature-status"
manifest="${name}_manifest.json"
curl -fsSL "$base/$manifest" -o "$work/$manifest"
jq -e '.version == 1 and .metadata.protocol_versions == ["6.0"]' "$work/$manifest" > /dev/null
for os in linux darwin; do
  for arch in amd64 arm64; do
    zip="${name}_${os}_${arch}.zip"
    curl -fsSL "$base/$zip" -o "$work/$zip"
    curl -fsSL "$registry/$os/$arch" -o "$work/registry.json"
    digest="$(sha256sum "$work/$zip" | cut -d ' ' -f 1)"
    jq -e --arg os "$os" --arg arch "$arch" --arg zip "$zip" --arg digest "$digest" --arg base "$base" --arg name "$name" '
      .os == $os and .arch == $arch and .filename == $zip and .shasum == $digest and
      .download_url == ($base + "/" + $zip) and
      .shasums_url == ($base + "/" + $name + "_SHA256SUMS") and
      .shasums_signature_url == ($base + "/" + $name + "_SHA256SUMS.sig") and
      (.protocols | index("6.0") != null) and
      (.signing_keys.gpg_public_keys | length > 0)
    ' "$work/registry.json" > /dev/null
    jq -r '.signing_keys.gpg_public_keys[].ascii_armor' "$work/registry.json" > "$work/registry-keys"
    gpg --batch --with-colons --import-options show-only --import "$work/registry-keys" > "$work/registry-fingerprints"
    awk -F: -v f="$fingerprint" '$1 == "fpr" && $10 == f { found=1 } END { exit !found }' "$work/registry-fingerprints"
  done
done
cd "$work"
for file in "$manifest" "${name}_linux_amd64.zip" "${name}_linux_arm64.zip" "${name}_darwin_amd64.zip" "${name}_darwin_arm64.zip"; do
  awk -v file="$file" '$2 == file || $2 == "*" file { print; count++ } END { if (count != 1) exit 1 }' SHA256SUMS | sha256sum --check --strict
done
mkdir install
cd install
cat > main.tf <<EOF
terraform {
  required_providers {
    tally = {
      source = "takeokunn/tally"
      version = "= $version"
    }
  }
}
provider "tally" {}
EOF
mkdir "$work/home"
env -i PATH="$PATH" HOME="$work/home" TF_IN_AUTOMATION=1 terraform init -input=false
env -i PATH="$PATH" HOME="$work/home" TF_IN_AUTOMATION=1 terraform providers schema -json > "$work/schema.json"
jq -e '
  .provider_schemas["registry.terraform.io/takeokunn/tally"] |
  (.resource_schemas | keys) == (["tally_workspace", "tally_folder", "tally_form", "tally_webhook", "tally_invite"] | sort) and
  (.data_source_schemas | keys) == (["tally_me", "tally_organization_users", "tally_invites", "tally_workspaces", "tally_workspace", "tally_folders", "tally_forms", "tally_form", "tally_form_blocks", "tally_form_questions", "tally_submissions", "tally_submission", "tally_analytics_metrics", "tally_analytics_visits", "tally_analytics_submissions", "tally_analytics_dimensions", "tally_analytics_drop_off", "tally_webhooks", "tally_webhook_events"] | sort)
' "$work/schema.json" > /dev/null
grep -F "version     = \"$version\"" .terraform.lock.hcl > /dev/null
echo "Verified takeokunn/tally $version"
