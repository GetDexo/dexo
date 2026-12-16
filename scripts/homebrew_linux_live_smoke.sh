#!/usr/bin/env bash
# Verify the checked-in formula against the published Linux release on an
# ephemeral GitHub-hosted Ubuntu runner. Never run this on a user's machine.
set -euo pipefail

if [[ "${GITHUB_ACTIONS:-}" != "true" || "${RUNNER_OS:-}" != "Linux" || -z "${RUNNER_TEMP:-}" || -z "${GITHUB_SHA:-}" ]]; then
  echo "This smoke requires a disposable GitHub-hosted Linux runner." >&2
  exit 1
fi

brew=/home/linuxbrew/.linuxbrew/bin/brew
if [[ ! -x "$brew" ]]; then
  echo "GitHub's Ubuntu image does not provide Homebrew at $brew." >&2
  exit 1
fi

export XDG_CONFIG_HOME="$RUNNER_TEMP/dexo-homebrew-live-config"
export HOMEBREW_NO_AUTO_UPDATE=1
export HOMEBREW_NO_ENV_HINTS=1
formula=GetDexo/dexo/dexo

if "$brew" list --formula | grep -Fxq dexo; then
  echo "Refusing to replace a pre-existing Dexo Homebrew installation." >&2
  exit 1
fi
if "$brew" tap | grep -Fxq GetDexo/dexo; then
  echo "Refusing to reuse a pre-existing GetDexo tap." >&2
  exit 1
fi

tapped=0
trusted=0
cleanup() {
  local status=$?
  trap - EXIT
  if "$brew" list --formula | grep -Fxq dexo; then
    "$brew" uninstall "$formula" || status=1
  fi
  if (( trusted )); then
    "$brew" untrust --formula "$formula" || status=1
  fi
  if (( tapped )); then
    "$brew" untap GetDexo/dexo || status=1
  fi
  if "$brew" list --formula | grep -Fxq dexo; then
    echo "Homebrew left Dexo installed after cleanup." >&2
    status=1
  fi
  exit "$status"
}
trap cleanup EXIT

"$brew" tap GetDexo/dexo https://github.com/GetDexo/dexo.git
tapped=1
tap_dir="$("$brew" --repo GetDexo/dexo)"
# Pin the tap to the workflow's checkout so concurrent pushes cannot change
# which formula the live smoke exercises.
git -C "$tap_dir" checkout --detach "$GITHUB_SHA"
"$brew" trust --formula "$formula"
trusted=1
"$brew" install "$formula"

"$brew" test "$formula"
prefix="$("$brew" --prefix "$formula")"
if [[ ! -d "$prefix" || ! -x "$prefix/bin/dxo" || ! -x "$prefix/bin/dexo-native-host" || ! -x "$prefix/bin/dexo-host-install" || ! -x "$prefix/bin/dexo-desktop" ]]; then
  echo "Homebrew omitted a required Dexo executable." >&2
  exit 1
fi
version="$("$prefix/bin/dxo" version)"
expected_version="$("$brew" info --json=v2 "$formula" | python3 -c 'import json,sys; print(json.load(sys.stdin)["formulae"][0]["versions"]["stable"])')"
if [[ ! "$expected_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ || "$version" != "dxo v$expected_version" ]]; then
  echo "Unexpected Dexo version: $version" >&2
  exit 1
fi
if [[ ! -f "$prefix/share/dexo/LICENSE" || ! -f "$prefix/share/dexo/PRIVACY.md" ]]; then
  echo "Homebrew omitted Dexo's license or privacy notice." >&2
  exit 1
fi

echo "Homebrew installed $version and all Dexo binaries from the public Linux archive."
