#!/usr/bin/env bash
set -euo pipefail

# GitHub's Ubuntu images can carry unrelated third-party apt sources. A broken
# source there must not prevent installation of packages from Ubuntu's own
# repositories. Include our Edge source only when that workflow requests it.
include_edge=false
if [[ "${1:-}" == "--edge" ]]; then
  include_edge=true
  shift
fi
if [[ "$#" -eq 0 ]]; then
  echo "usage: $0 [--edge] package..." >&2
  exit 2
fi

ubuntu_source=/etc/apt/sources.list.d/ubuntu.sources
if [[ ! -s "$ubuntu_source" ]]; then
  echo "missing Ubuntu apt source: $ubuntu_source" >&2
  exit 1
fi

sources_dir="$(mktemp -d "${RUNNER_TEMP:?}/dexo-apt-sources.XXXXXX")"
trap 'rm -rf "$sources_dir"' EXIT
cp "$ubuntu_source" "$sources_dir/ubuntu.sources"
if "$include_edge"; then
  edge_source=/etc/apt/sources.list.d/dexo-edge.list
  if [[ ! -s "$edge_source" ]]; then
    echo "missing Dexo Edge apt source: $edge_source" >&2
    exit 1
  fi
  cp "$edge_source" "$sources_dir/dexo-edge.list"
fi

apt_sources=(
  -o Dir::Etc::sourcelist=/dev/null
  -o "Dir::Etc::sourceparts=$sources_dir"
)
sudo apt-get "${apt_sources[@]}" update -qq
sudo env DEBIAN_FRONTEND=noninteractive apt-get "${apt_sources[@]}" install -y -qq "$@"
