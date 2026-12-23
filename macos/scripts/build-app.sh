#!/bin/bash
# Builds "build/sMind Native.app" for Apple silicon and Intel, with an ad-hoc signature.
#
#   macos/scripts/build-app.sh            both architectures (needs Xcode)
#   macos/scripts/build-app.sh --native   this Mac's architecture only (Command Line Tools are enough)
set -euo pipefail
cd "$(dirname "$0")/.."

archs=(--arch arm64 --arch x86_64)
[ "${1:-}" = "--native" ] && archs=()

swift build -c release --product SmindMac ${archs[@]+"${archs[@]}"}
bin="$(swift build -c release --product SmindMac ${archs[@]+"${archs[@]}"} --show-bin-path)"

app="build/sMind Native.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin/SmindMac" "$app/Contents/MacOS/"
cp Info.plist "$app/Contents/Info.plist"
cp ../desktop/src-tauri/icons/icon.icns "$app/Contents/Resources/icon.icns"
# SwiftTerm looks for its Metal shaders in a resource bundle next to the app's own resources.
cp -R "$bin/SwiftTerm_SwiftTerm.bundle" "$app/Contents/Resources/"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $(git rev-list --count HEAD 2>/dev/null || echo 1)" "$app/Contents/Info.plist"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
lipo -archs "$app/Contents/MacOS/SmindMac"
du -sh "$app"
