#!/bin/bash
# Builds "build/sMind Native.app" for Apple silicon and Intel, with an ad-hoc signature.
#
#   macos/scripts/build-app.sh            both architectures
#   macos/scripts/build-app.sh --native   this Mac's architecture only
set -euo pipefail
cd "$(dirname "$0")/.."

# One build per architecture, joined with lipo: SwiftPM's own universal build cannot resolve SwiftTerm's build plugin.
archs=(arm64 x86_64)
[ "${1:-}" = "--native" ] && archs=("$(uname -m)")

binaries=()
for arch in "${archs[@]}"; do
	build=(swift build -c release --product SmindMac --triple "$arch-apple-macosx14.0")
	"${build[@]}"
	bin="$("${build[@]}" --show-bin-path)"
	binaries+=("$bin/SmindMac")
done

app="build/sMind Native.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create "${binaries[@]}" -output "$app/Contents/MacOS/SmindMac"
cp Info.plist "$app/Contents/Info.plist"
cp ../desktop/src-tauri/icons/icon.icns "$app/Contents/Resources/icon.icns"
# SwiftTerm looks for its Metal shaders in a resource bundle next to the app's own resources.
cp -R "$bin/SwiftTerm_SwiftTerm.bundle" "$app/Contents/Resources/"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $(git rev-list --count HEAD 2>/dev/null || echo 1)" "$app/Contents/Info.plist"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
lipo -archs "$app/Contents/MacOS/SmindMac"
du -sh "$app"
