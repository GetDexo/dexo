#!/bin/sh
# Install a verified public Dexo archive into this user's account.
set -eu
umask 077

usage() {
  cat <<'EOF'
Usage: sh install.sh [--version vX.Y.Z] [--to ABSOLUTE_PATH] [--no-desktop] [--autostart]

Downloads the matching macOS or Linux release archive and SHA256SUMS from
GetDexo/dexo, checks its SHA-256, then runs the included per-user installer.
No administrator permission is requested. Existing installations are changed
only when Dexo's receipt confirms ownership and unchanged files.
EOF
}

fail() { printf 'Dexo install: %s\n' "$*" >&2; exit 1; }

version=
destination=
desktop=1
autostart=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --version|--to)
      [ "$#" -ge 2 ] || fail "missing value for $1"
      if [ "$1" = --version ]; then version=$2; else destination=$2; fi
      shift 2 ;;
    --no-desktop) desktop=0; shift ;;
    --autostart) autostart=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) fail "unknown option: $1" ;;
  esac
done

case "$destination" in
  ""|/*) ;;
  *) fail "--to must be an absolute path" ;;
esac

case "$(uname -s)" in
  Darwin) system=darwin ;;
  Linux) system=linux ;;
  *) fail "this shell installer supports macOS and Linux; use the Windows release or Scoop on Windows" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) fail "unsupported CPU architecture: $(uname -m)" ;;
esac

if command -v curl >/dev/null 2>&1; then
  fetch() { curl --fail --location --silent --show-error --retry 2 --connect-timeout 10 --max-time 180 --output "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget --quiet --timeout=180 --output-document="$2" "$1"; }
else
  fail "curl or wget is required"
fi

temporary=$(mktemp -d "${TMPDIR:-/tmp}/dexo-install.XXXXXX") || fail "cannot create a private temporary directory"
trap 'rm -rf "$temporary"' EXIT HUP INT TERM

if [ -z "$version" ]; then
  fetch https://api.github.com/repos/GetDexo/dexo/releases/latest "$temporary/latest.json" || fail "cannot read the latest public release"
  version=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\(v[0-9][^"]*\)".*/\1/p' "$temporary/latest.json" | head -n 1)
fi
printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || fail "invalid or missing release version"

root="dexo-$version-$system-$arch"
archive="$root.tar.gz"
base="https://github.com/GetDexo/dexo/releases/download/$version"
fetch "$base/SHA256SUMS" "$temporary/SHA256SUMS" || fail "cannot download release checksums"
fetch "$base/$archive" "$temporary/$archive" || fail "cannot download $archive"

expected=$(awk -v name="$archive" '$2 == name { count++; digest = $1 } END { if (count != 1) exit 1; print digest }' "$temporary/SHA256SUMS") || fail "release checksums do not contain exactly one entry for $archive"
printf '%s\n' "$expected" | grep -Eq '^[0-9a-f]{64}$' || fail "invalid release checksum"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$temporary/$archive" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
  actual=$(shasum -a 256 "$temporary/$archive" | awk '{print $1}')
else
  fail "sha256sum or shasum is required"
fi
[ "$actual" = "$expected" ] || fail "SHA-256 mismatch for $archive"

tar -tzf "$temporary/$archive" | awk -v root="$root/" '
  index($0, root) != 1 || $0 ~ /(^|\/)\.\.(\/|$)/ { bad = 1 }
  END { exit bad }
' || fail "archive contains an unexpected path"
tar -xzf "$temporary/$archive" -C "$temporary" || fail "cannot extract verified archive"
[ -f "$temporary/$root/dexo-install" ] || fail "verified archive has no installation helper"

set -- install
if [ -n "$destination" ]; then set -- "$@" -to "$destination"; fi
if [ "$desktop" -eq 1 ]; then set -- "$@" -desktop; fi
if [ "$autostart" -eq 1 ]; then set -- "$@" -autostart; fi
"$temporary/$root/dexo-install" "$@" || fail "installation helper rejected this installation"

if [ -n "$destination" ]; then
  installed=$destination
elif [ "$system" = darwin ]; then
  installed="$HOME/Applications/Dexo"
else
  installed="${XDG_DATA_HOME:-$HOME/.local/share}/dexo"
fi
printf 'Dexo %s installed at %s\nRun: %s/dxo doctor\nThen: %s/dxo ui\n' "$version" "$installed" "$installed" "$installed"
