#!/bin/bash
# Builds "build/sMind Native.app" for Apple silicon and Intel, with an ad-hoc signature.
#
#   macos/scripts/build-app.sh            both architectures
#   macos/scripts/build-app.sh --native   this Mac's architecture only
#   SMIND_RELEASE=1 ...                   for a release: the app then looks for updates by itself
#
# Run build-helpers.sh first to have a daemon and relay connections inside. The app works without them, but then it only
# finds a daemon that already runs, and has no relay.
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
# One version for all of smind. The next release's, that is, once its release pull request has merged.
version="$(sed -n 's/.*"\.": *"\([0-9.]*\)".*/\1/p' ../.release-please-manifest.json)"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${version:?}" "$app/Contents/Info.plist"
[ "${SMIND_RELEASE:-}" = 1 ] && /usr/libexec/PlistBuddy -c "Add :SmindRelease bool true" "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $(git rev-list --count HEAD 2>/dev/null || echo 1)" "$app/Contents/Info.plist"
for helper in smind smind-link; do
	if [ -s "build/helpers/$helper" ]; then
		install -m 755 "build/helpers/$helper" "$app/Contents/MacOS/$helper"
		codesign --force --sign - "$app/Contents/MacOS/$helper"
	else
		echo "warning: no $helper inside of this app; see scripts/build-helpers.sh"
	fi
done
codesign --force --sign - "$app"
codesign --verify --strict "$app"
lipo -archs "$app/Contents/MacOS/SmindMac"
du -sh "$app"
