#!/bin/bash
# Packs "build/sMind Native.app" the way people get it: a DMG to install from, and the zip that the app's own updates use.
#
#   macos/scripts/package.sh                         for trying a branch out
#   macos/scripts/package.sh --release <tag> [notes] also signs the zip for updates and writes the feed for them
#
# A release needs the app built with SMIND_RELEASE=1, `npm ci` in desktop/ for the Tauri CLI, and the desktop updater's
# key in TAURI_SIGNING_PRIVATE_KEY (and TAURI_SIGNING_PRIVATE_KEY_PASSWORD). Upload what is in build/dist, with
# native-macos.json last: an app that reads it must find the zip there.
set -euo pipefail
cd "$(dirname "$0")/.."

app="build/sMind Native.app"
version="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$app/Contents/Info.plist")"
archs="$(lipo -archs "$app/Contents/MacOS/SmindMac" | tr ' ' '\n' | sort | paste -sd ' ' -)"
if [ "$archs" = "arm64 x86_64" ]; then
	arch="universal"
else
	arch="$(tr ' ' '-' <<<"$archs")"
fi
name="smind-native-$version-macos-$arch"
rm -rf build/dist
mkdir -p build/dist

# ditto keeps the executable bits and the signature.
ditto -c -k --keepParent "$app" "build/dist/$name.zip"

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
ditto "$app" "$stage/sMind Native.app"
ln -s /Applications "$stage/Applications"
# hdiutil says "Resource busy" now and then, for no fault of ours.
for try in 1 2 3; do
	if hdiutil create -quiet -volname "sMind Native" -srcfolder "$stage" -format UDZO -ov "build/dist/$name.dmg"; then break; fi
	[ "$try" = 3 ] && exit 1
	sleep 5
done
hdiutil verify -quiet "build/dist/$name.dmg"

if [ "${1:-}" = "--release" ]; then
	tag="${2:?the release tag, such as v1.2.3}"
	[ "${tag#v}" = "$version" ] || { echo "error: the app is $version and the tag is $tag" >&2; exit 1; }
	[ "$(/usr/libexec/PlistBuddy -c 'Print :SmindRelease' "$app/Contents/Info.plist" 2>/dev/null)" = true ] || { echo "error: build the app with SMIND_RELEASE=1" >&2; exit 1; }
	: "${TAURI_SIGNING_PRIVATE_KEY:?a release is never published unsigned}"
	# The version goes into the signature, so that an old zip cannot pass for a new one.
	../desktop/node_modules/.bin/tauri signer sign --app-version "$version" "build/dist/$name.zip" >/dev/null
	if [ "$arch" = "universal" ]; then
		jq -n --arg version "$version" --rawfile notes "${3:-/dev/null}" --rawfile signature "build/dist/$name.zip.sig" \
			--arg url "https://github.com/spacingmind/smind/releases/download/$tag/$name.zip" \
			'{version: $version, notes: $notes, platforms: {"darwin-universal": {url: $url, signature: ($signature | rtrimstr("\n"))}}}' >build/dist/native-macos.json
	fi
fi
ls -l build/dist
