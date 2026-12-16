#!/usr/bin/env bash
# Exercise the installed per-user startup entry on disposable CI runners only.
set -euo pipefail

if [[ "${GITHUB_ACTIONS:-}" != true || -z "${RUNNER_TEMP:-}" ]]; then
  echo 'Autostart live smoke requires a disposable GitHub Actions runner' >&2
  exit 2
fi
if [[ $# -ne 1 || ! -d "$1" ]]; then
  echo 'usage: autostart_live_smoke.sh ARCHIVE_DIR' >&2
  exit 2
fi

case "$(uname -s)" in
  Darwin) dexo_os=darwin ;;
  Linux) dexo_os=linux ;;
  *) echo 'Autostart live smoke supports only macOS and Linux' >&2; exit 2 ;;
esac
case "$(uname -m)" in
  arm64|aarch64) dexo_arch=arm64 ;;
  x86_64) dexo_arch=amd64 ;;
  *) echo 'Unsupported runner architecture' >&2; exit 2 ;;
esac

dexo_version=v0.0.0-ci
dexo_name="dexo-${dexo_version}-${dexo_os}-${dexo_arch}"
dexo_archive="$1/${dexo_name}.tar.gz"
if [[ ! -f "$dexo_archive" ]]; then
  echo "Missing installed archive: $dexo_archive" >&2
  exit 2
fi
dexo_root="$(mktemp -d "$RUNNER_TEMP/dexo-autostart-live-XXXXXXXX")"
dexo_home="$dexo_root/home"
dexo_target="$dexo_root/app"
mkdir -p "$dexo_home" "$dexo_root/extracted"
dexo_config="$dexo_home/.config"
dexo_state="$dexo_home/.dexo"
dexo_env=(
  "HOME=$dexo_home"
  "XDG_CONFIG_HOME=$dexo_config"
  "XDG_DATA_HOME=$dexo_home/.local/share"
  "XDG_CACHE_HOME=$dexo_home/.cache"
  "DEXO_HOME=$dexo_state"
)
dexo_source="$dexo_root/extracted/$dexo_name"
dexo_installer="$dexo_source/dexo-install"
dexo_bootstrapped=0
dexo_launchctl_env_changed=0
dexo_old_launchctl_env=''

cleanup() {
  local exit_code=$?
  trap - EXIT
  if [[ -x "$dexo_target/dxo" ]]; then
    env "${dexo_env[@]}" "$dexo_target/dxo" shutdown >/dev/null 2>&1 || true
  fi
  if [[ "$dexo_bootstrapped" == 1 ]]; then
    launchctl bootout "gui/$(id -u)/net.getdexo.service" >/dev/null 2>&1 || true
  fi
  if [[ "$dexo_launchctl_env_changed" == 1 ]]; then
    if [[ -n "$dexo_old_launchctl_env" ]]; then
      launchctl setenv DEXO_HOME "$dexo_old_launchctl_env" >/dev/null 2>&1 || true
    else
      launchctl unsetenv DEXO_HOME >/dev/null 2>&1 || true
    fi
  fi
  if [[ -x "$dexo_installer" && -d "$dexo_target" ]]; then
    env "${dexo_env[@]}" "$dexo_installer" uninstall -to "$dexo_target" >/dev/null 2>&1 || true
  fi
  rm -rf "$dexo_root"
  exit "$exit_code"
}
trap cleanup EXIT

# A CI runner should never contain another service on Dexo's fixed loopback port.
if command -v lsof >/dev/null && lsof -nP -iTCP:39009 -sTCP:LISTEN | grep -q .; then
  echo 'Dexo loopback port is already in use' >&2
  exit 1
fi
tar -xzf "$dexo_archive" -C "$dexo_root/extracted"
env "${dexo_env[@]}" "$dexo_installer" install -to "$dexo_target" -autostart
env "${dexo_env[@]}" "$dexo_installer" status -to "$dexo_target" -json | python3 -c 'import json, sys; status = json.load(sys.stdin); assert status["files"]["state"] == "ok" and status["autostart"]["state"] == "ok", status'

if [[ "$dexo_os" == darwin ]]; then
  dexo_domain="gui/$(id -u)"
  if launchctl print "$dexo_domain/net.getdexo.service" >/dev/null 2>&1; then
    echo 'A Dexo launchd job is already loaded; refusing to replace it' >&2
    exit 1
  fi
  dexo_old_launchctl_env="$(launchctl getenv DEXO_HOME || true)"
  launchctl setenv DEXO_HOME "$dexo_state"
  dexo_launchctl_env_changed=1
  [[ "$(launchctl getenv DEXO_HOME)" == "$dexo_state" ]]
  launchctl bootstrap "$dexo_domain" "$dexo_home/Library/LaunchAgents/net.getdexo.service.plist"
  dexo_bootstrapped=1
  launchctl print "$dexo_domain/net.getdexo.service" >/dev/null
else
  command -v dex >/dev/null || { echo 'Install dex before running the XDG autostart smoke' >&2; exit 2; }
  # The launched service inherits dex's stdout. Capture to a file so the
  # shell does not wait for that long-lived child to close a substitution pipe.
  dexo_dex_log="$dexo_root/dex.log"
  env "${dexo_env[@]}" dex --autostart --verbose --search-paths "$dexo_config/autostart" --environment GNOME >"$dexo_dex_log" 2>&1
  if ! grep -Fq "Executing command: $dexo_target/dxo serve" "$dexo_dex_log"; then
    echo 'XDG autostart runner did not select the installed Dexo entry:' >&2
    cat "$dexo_dex_log" >&2
    exit 1
  fi
fi

dexo_started=0
for ((dexo_attempt=0; dexo_attempt<100; dexo_attempt++)); do
  if env "${dexo_env[@]}" "$dexo_target/dxo" doctor 2>/dev/null | grep -q '^Local service: running$'; then
    dexo_started=1
    break
  fi
  sleep 0.1
done
if [[ "$dexo_started" != 1 ]]; then
  echo "Installed $dexo_os autostart entry did not start the Dexo service" >&2
  exit 1
fi

env "${dexo_env[@]}" "$dexo_target/dxo" shutdown
if [[ "$dexo_os" == darwin ]]; then
  launchctl bootout "$dexo_domain/net.getdexo.service"
  dexo_bootstrapped=0
fi
env "${dexo_env[@]}" "$dexo_installer" uninstall -to "$dexo_target"
if [[ "$dexo_os" == darwin ]]; then
  test ! -e "$dexo_home/Library/LaunchAgents/net.getdexo.service.plist"
else
  test ! -e "$dexo_config/autostart/net.getdexo.service.desktop"
fi
echo "verified installed $dexo_os autostart startup, service shutdown, and entry removal"
