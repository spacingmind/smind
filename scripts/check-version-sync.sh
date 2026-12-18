#!/usr/bin/env bash
# Fails if any of the desktop version fields drifts from
# .release-please-manifest.json. release-please-config.json's extra-files
# bumps them all in lockstep with the manifest on every release PR (the
# Cargo.lock entries too, #1664); this guards against a manual edit (or a
# config regression) desyncing them.
set -euo pipefail

manifest_version="$(jq -r '.["."]' .release-please-manifest.json)"
status=0

check() {
  local label="$1" actual="$2"
  if [ "$actual" != "$manifest_version" ]; then
    echo "::error::$label version ($actual) does not match .release-please-manifest.json ($manifest_version)" >&2
    status=1
  fi
}

check "desktop/package.json" "$(jq -r '.version' desktop/package.json)"
check "desktop/src-tauri/tauri.conf.json" "$(jq -r '.version' desktop/src-tauri/tauri.conf.json)"
check "desktop/src-tauri/Cargo.toml" "$(grep -m1 '^version = ' desktop/src-tauri/Cargo.toml | sed -E 's/^version = "([^"]*)".*/\1/')"
check "desktop/daemon-client/Cargo.toml" "$(grep -m1 '^version = ' desktop/daemon-client/Cargo.toml | sed -E 's/^version = "([^"]*)".*/\1/')"

# lock_version prints the version of package $2 in Cargo.lock $1.
lock_version() {
  awk -v name="$2" '
    /^\[\[package\]\]/ { in_pkg = 0 }
    $0 == "name = \"" name "\"" { in_pkg = 1; next }
    in_pkg && /^version = / { gsub(/^version = "|"$/, ""); print; exit }
  ' "$1"
}

check "desktop/src-tauri/Cargo.lock (smind-desktop)" "$(lock_version desktop/src-tauri/Cargo.lock smind-desktop)"
check "desktop/src-tauri/Cargo.lock (smind-daemon-client)" "$(lock_version desktop/src-tauri/Cargo.lock smind-daemon-client)"
check "desktop/daemon-client/Cargo.lock (smind-daemon-client)" "$(lock_version desktop/daemon-client/Cargo.lock smind-daemon-client)"

if [ "$status" -eq 0 ]; then
  echo "version sync check passed (all desktop fields match manifest $manifest_version)"
fi

exit "$status"
