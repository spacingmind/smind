#!/bin/bash
# Opens the built app against a real daemon with one finished run, and checks that the task, the chat and the terminal
# are on screen. Leaves build/smoke.png. For CI: it writes the app's preferences and reads the screen, which needs the
# Screen Recording permission that GitHub's macOS runners grant to the shell.
#
#   SMIND_TEST_DAEMON=<smind> SMIND_TEST_AGENT=<fakeagent> macos/scripts/smoke.sh
set -euo pipefail
cd "$(dirname "$0")/.."
: "${SMIND_TEST_DAEMON:?}" "${SMIND_TEST_AGENT:?}"

id=dev.spacingmind.native
port=46480
root="$(mktemp -d)"
export SMIND_HOME="$root/home"
pids=()
cleanup() {
	for pid in ${pids[@]+"${pids[@]}"}; do kill "$pid" 2>/dev/null || true; done
	defaults delete "$id" 2>/dev/null || true
	rm -rf "$root"
}
trap cleanup EXIT

mkdir -p "$SMIND_HOME" "$root/demo"
cat >"$SMIND_HOME/config.yaml" <<YAML
server:
  listen: 127.0.0.1:$port
providers:
  custom:
    - id: fake
      label: Fake agent
      command: $SMIND_TEST_AGENT
YAML
git -C "$root/demo" init -q -b main
git -C "$root/demo" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m init
"$SMIND_TEST_DAEMON" serve >"$root/daemon.log" 2>&1 &
pids+=($!)
curl -fsS --retry 30 --retry-delay 1 --retry-connrefused "http://127.0.0.1:$port/healthz" >/dev/null
"$SMIND_TEST_DAEMON" workspace create "$root/demo" demo priority
"$SMIND_TEST_DAEMON" task new 1 "Smoke task"
"$SMIND_TEST_DAEMON" task send 1 fake "Say hello"

defaults write "$id" daemonAddress "127.0.0.1:$port"
defaults write "$id" showsTerminal -bool true
defaults write "$id" selectedTask -int 1
"build/sMind Native.app/Contents/MacOS/SmindMac" >"$root/app.log" 2>&1 &
app=$!
pids+=("$app")

# The text on the screen, read from a picture of it: that is what a person would see.
swiftc -o "$root/read-screen" scripts/read-screen.swift
read_screen() {
	osascript -e "tell application \"System Events\" to set frontmost of first process whose unix id is $app to true" 2>/dev/null || true
	local wid=""
	wid="$("$root/read-screen" --window-id "$app" 2>/dev/null || true)"
	if [ -n "$wid" ]; then
		screencapture -x -o -l "$wid" build/smoke.png || screencapture -x build/smoke.png
	else
		screencapture -x build/smoke.png
	fi
	"$root/read-screen" build/smoke.png
}

ok=false
for _ in $(seq 1 12); do
	sleep 2
	kill -0 "$app" 2>/dev/null || { echo "the app quit"; cat "$root/app.log"; exit 1; }
	screen="$(read_screen 2>&1 || true)"
	if grep -q "Smoke task" <<<"$screen" && grep -q "Say hello" <<<"$screen" && grep -q "Hello, world" <<<"$screen"; then
		ok=true
		break
	fi
done
shells="$({ pgrep -P "${pids[0]}" || true; } | wc -l | tr -d " ")"
# What VoiceOver finds without the pointer over a turn. Not checked where the runner may not read it.
buttons="$(osascript 2>&1 <<'APPLESCRIPT' || true
set out to ""
tell application "System Events" to tell process "SmindMac"
	set found to entire contents of window 1
	repeat with e in found
		try
			if role of e is "AXButton" then set out to out & (description of e) & " / " & (name of e) & linefeed
		end try
	end repeat
end tell
return out
APPLESCRIPT
)"
if grep -qi "copy\|new chat" <<<"$buttons"; then
	for name in "Copy Reply" "Fork from Here" "Edit and Retry"; do
		grep -q "$name" <<<"$buttons" || { echo "VoiceOver cannot find: $name"; echo "$buttons"; exit 1; }
	done
	found="a finished turn's actions"
else
	found="nothing, $(head -c 160 <<<"$buttons" | tr "\n" " ")"
fi
{
	echo "for VoiceOver: $found"
	echo "memory after start: $(($(ps -o rss= -p "$app") / 1024)) MB, shells the daemon runs for the app: $shells"
	echo "app log:"
	tail -3 "$root/app.log"
	echo "on screen:"
	cut -c1-160 <<<"$screen" | sed -n '1,20p'
} | tee build/smoke.txt
$ok || { echo "the task and its chat are not on screen" | tee -a build/smoke.txt; exit 1; }
[ "$shells" -ge 1 ] || { echo "no terminal was opened" | tee -a build/smoke.txt; exit 1; }
echo "smoke: the task, its chat and its terminal are up" | tee -a build/smoke.txt
