#!/usr/bin/env bash
# Notarize a previously Developer ID-signed Safari containing app.
set -euo pipefail

if [[ $# -lt 3 || $# -gt 4 || ! "$1" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ || ! "$2" =~ ^[A-Z0-9]{10}$ ]]; then
  echo "usage: APPLE_NOTARY_KEY_FILE=/path/key.p8 APPLE_NOTARY_KEY_ID=... APPLE_NOTARY_ISSUER_ID=... scripts/notarize_safari.sh vVERSION TEAM_ID /path/DexoSafari.app [output-directory]" >&2
  exit 2
fi

version="$1"
team="$2"
source_app="$3"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
output_dir="${4:-$repo_root/dist/safari}"
key_file="${APPLE_NOTARY_KEY_FILE:-}"
key_id="${APPLE_NOTARY_KEY_ID:-}"
issuer_id="${APPLE_NOTARY_ISSUER_ID:-}"

[[ -d "$source_app" && ! -L "$source_app" ]] || { echo "Provide a real signed app bundle" >&2; exit 1; }
[[ -f "$key_file" && -r "$key_file" && -n "$key_id" && -n "$issuer_id" ]] || {
  echo "Provide a readable private App Store Connect API key file, key ID, and issuer ID" >&2
  exit 1
}
command -v xcrun >/dev/null
command -v ditto >/dev/null
command -v spctl >/dev/null
python3 "$repo_root/scripts/check_safari_release_version.py" "$version"
python3 "$repo_root/scripts/verify_safari_signed.py" "$source_app" --version "$version" --team-id "$team"

mkdir -p "$output_dir"
output="$output_dir/dexo-safari-${version}-notarized.zip"
[[ ! -e "$output" && ! -L "$output" ]] || { echo "Refusing to replace $output" >&2; exit 1; }

stage="$(mktemp -d "${TMPDIR:-/tmp}/dexo-safari-notary.XXXXXX")"
trap 'rm -rf "$stage"' EXIT
ditto "$source_app" "$stage/DexoSafari.app"
ditto -c -k --keepParent "$stage/DexoSafari.app" "$stage/submission.zip"
xcrun notarytool submit "$stage/submission.zip" \
  --key "$key_file" --key-id "$key_id" --issuer "$issuer_id" \
  --wait --output-format json > "$stage/notary-result.json"
python3 - "$stage/notary-result.json" <<'PY'
import json
import sys

result = json.load(open(sys.argv[1]))
if result.get("status") != "Accepted":
    raise SystemExit(f"Apple notarization status: {result.get('status', 'missing')}")
print("Apple accepted notarization submission", result.get("id", ""))
PY

xcrun stapler staple "$stage/DexoSafari.app"
xcrun stapler validate "$stage/DexoSafari.app"
python3 "$repo_root/scripts/verify_safari_signed.py" "$stage/DexoSafari.app" --version "$version" --team-id "$team"
spctl --assess --type execute --verbose=4 "$stage/DexoSafari.app"

ditto -c -k --keepParent "$stage/DexoSafari.app" "$stage/final.zip"
mkdir "$stage/unpacked"
ditto -x -k "$stage/final.zip" "$stage/unpacked"
xcrun stapler validate "$stage/unpacked/DexoSafari.app"
python3 "$repo_root/scripts/verify_safari_signed.py" "$stage/unpacked/DexoSafari.app" --version "$version" --team-id "$team"
mv "$stage/final.zip" "$output"
shasum -a 256 "$output"
echo "Notarized Safari app: $output"
