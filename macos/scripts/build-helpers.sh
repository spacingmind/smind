#!/bin/bash
# Builds the two programs that go inside the app, for Apple silicon and Intel, into build/helpers:
#
#   smind        the daemon, with the web UI for browsers and phones (needs Go, and bun for the web UI)
#   smind-link   the relay's encrypted protocol, see link/ (needs Rust with both macOS targets)
#
#   macos/scripts/build-helpers.sh            both architectures
#   macos/scripts/build-helpers.sh --native   this Mac's architecture only
set -euo pipefail
cd "$(dirname "$0")/.."

archs=(arm64 x86_64)
[ "${1:-}" = "--native" ] && archs=("$(uname -m)")
out="$PWD/build/helpers"
mkdir -p "$out"

short="$(git rev-parse --short HEAD)"
# Never a release's own number: this may be any commit.
version="$(sed -n 's/.*: *"\([0-9][0-9.]*\)".*/\1/p' ../.release-please-manifest.json | head -1)-dev+$short"

daemon() {
	(cd ../web && bun install --frozen-lockfile && bun run --filter '@smind/ui' build)
	local parts=() arch
	for arch in "${archs[@]}"; do
		(cd .. && CGO_ENABLED=0 GOOS=darwin GOARCH="${arch/x86_64/amd64}" go build -buildvcs=false -o "$out/smind-$arch" -ldflags \
			"-s -w -X github.com/spacingmind/smind/internal/version.Version=$version -X github.com/spacingmind/smind/internal/version.Commit=$short" ./cmd/smind)
		parts+=("$out/smind-$arch")
	done
	lipo -create "${parts[@]}" -output "$out/smind"
}

link() {
	local parts=() arch target
	for arch in "${archs[@]}"; do
		target="${arch/arm64/aarch64}-apple-darwin"
		MACOSX_DEPLOYMENT_TARGET=14.0 cargo build --release --locked --manifest-path link/Cargo.toml --target "$target"
		parts+=("link/target/$target/release/smind-link")
	done
	lipo -create "${parts[@]}" -output "$out/smind-link"
}

daemon &
building=$!
link
wait "$building"
rm -f "$out"/smind-arm64 "$out"/smind-x86_64
ls -lh "$out"
