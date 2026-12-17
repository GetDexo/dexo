#!/usr/bin/env bash
# Archive a certificate-free Safari containing app for local development only.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || ! "$1" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "usage: scripts/package_safari_dev.sh vVERSION [output-directory]" >&2
  exit 2
fi

version="${1#v}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
output_dir="${2:-$repo_root/dist/safari}"

# Do not relabel an older Safari build as a new release. Signed builds cannot
# rewrite their embedded manifest, so the unsigned package must follow the
# same source-version rule.
python3 "$repo_root/scripts/check_safari_release_version.py" "v${version}"

if ! xcodebuild -version >/dev/null 2>&1; then
  if [[ -d /Applications/Xcode.app/Contents/Developer ]]; then
    export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
  else
    echo "Full Xcode is required to build Dexo for Safari." >&2
    exit 1
  fi
fi

build_root="$(mktemp -d "${TMPDIR:-/tmp}/dexo-safari-dev.XXXXXX")"
trap 'rm -rf "$build_root"' EXIT

xcodebuild \
  -project "$repo_root/safari/DexoSafari.xcodeproj" \
  -scheme DexoSafari \
  -configuration Release \
  -sdk macosx \
  -destination 'generic/platform=macOS' \
  -derivedDataPath "$build_root/derived" \
  -archivePath "$build_root/DexoSafari.xcarchive" \
  CODE_SIGNING_ALLOWED=NO \
  MARKETING_VERSION="$version" \
  CURRENT_PROJECT_VERSION=1 \
  archive -quiet

archive_root="$build_root/DexoSafari.xcarchive"
app="$archive_root/Products/Applications/DexoSafari.app"
extension="$app/Contents/PlugIns/DexoSafariExtension.appex"
[[ "$(/usr/libexec/PlistBuddy -c 'Print :ApplicationProperties:ApplicationPath' "$archive_root/Info.plist")" == Applications/DexoSafari.app ]] || {
  echo "Xcode archive does not contain the expected installable app" >&2
  exit 1
}
[[ "$(find "$archive_root/Products" -type d -name '*.app' | wc -l | tr -d ' ')" == 1 ]] || {
  echo "Xcode archive must contain exactly one app" >&2
  exit 1
}
test -x "$app/Contents/MacOS/DexoSafari"
test -x "$extension/Contents/MacOS/DexoSafariExtension"
for executable in "$app/Contents/MacOS/DexoSafari" "$extension/Contents/MacOS/DexoSafariExtension"; do
  architectures="$(lipo -archs "$executable")"
  [[ " $architectures " == *" arm64 "* && " $architectures " == *" x86_64 "* ]] || {
    echo "Expected universal arm64 and x86_64 executable: $executable ($architectures)" >&2
    exit 1
  }
done
for resource in manifest.json background.js popup.html popup.js popup.css theme.js; do
  test -f "$extension/Contents/Resources/$resource"
done
for resource in icons/dexo-16.png icons/dexo-128.png fonts/manrope-latin.woff2; do
  test -f "$extension/Contents/Resources/$resource"
done
# The packaged manifest must be the exact versioned source manifest. Changing
# resources after archiving would hide source-version drift.
python3 - "$extension/Contents/Resources/manifest.json" "$version" <<'PY'
import json
import pathlib
import sys

path = pathlib.Path(sys.argv[1])
manifest = json.loads(path.read_text())
if manifest.get("manifest_version") != 3:
    raise SystemExit("expected a Manifest V3 Safari extension")
if manifest.get("version") != sys.argv[2]:
    raise SystemExit("built Safari manifest version does not match the source release")
PY
for bundle in "$app" "$extension"; do
  actual="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$bundle/Contents/Info.plist")"
  [[ "$actual" == "$version" ]] || { echo "Unexpected bundle version: $actual" >&2; exit 1; }
done
[[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")" == net.getdexo.DexoSafari ]]
[[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$extension/Contents/Info.plist")" == net.getdexo.DexoSafariExtension ]]
[[ "$(/usr/libexec/PlistBuddy -c 'Print :NSExtension:NSExtensionPointIdentifier' "$extension/Contents/Info.plist")" == com.apple.Safari.web-extension ]]

mkdir -p "$output_dir"
archive="$output_dir/dexo-safari-v${version}-unsigned-dev.zip"
[[ ! -e "$archive" && ! -L "$archive" ]] || { echo "Refusing to replace $archive" >&2; exit 1; }
# Resource forks and extended attributes become AppleDouble `._*` entries in
# ZIP files. The developer package needs only the app bundle's actual files.
ditto -c -k --keepParent --norsrc --noextattr --noqtn "$app" "$build_root/archive.zip"
ditto -x -k "$build_root/archive.zip" "$build_root/unpacked"
test -x "$build_root/unpacked/DexoSafari.app/Contents/MacOS/DexoSafari"
test -f "$build_root/unpacked/DexoSafari.app/Contents/PlugIns/DexoSafariExtension.appex/Contents/Resources/manifest.json"
python3 - "$build_root/unpacked/DexoSafari.app/Contents/PlugIns/DexoSafariExtension.appex/Contents/Resources/manifest.json" "$version" <<'PY'
import json
import sys

if json.load(open(sys.argv[1]))["version"] != sys.argv[2]:
    raise SystemExit("packaged Safari manifest version does not match the app")
PY
mv "$build_root/archive.zip" "$archive"
shasum -a 256 "$archive"
echo "Developer package: $archive"
