#!/bin/bash
# Opens the built app against a real daemon with one finished run, and checks that the task, the chat and the terminal
# are on screen. Leaves build/smoke.png. For CI: it writes the app's preferences and reads the screen, which needs the
# Accessibility and Screen Recording permissions that GitHub's macOS runners grant to the shell.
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

# The static texts of the window, as an assistive tool reads them.
read_screen() {
	osascript - "$app" <<'OSA' 2>&1 || true
on run argv
	tell application "System Events"
		set p to first process whose unix id is ((item 1 of argv) as integer)
		set out to ""
		repeat with e in (entire contents of window 1 of p)
			-- SwiftUI puts a text in any of these, depending on the control. A missing one must not hide the others.
			repeat with part in {"AXValue", "AXTitle", "AXDescription"}
				try
					set t to (value of attribute (contents of part) of e) as text
					if t is not "" and t is not "missing value" then set out to out & (role of e) & ": " & t & linefeed
				end try
			end repeat
		end repeat
		return out
	end tell
end run
OSA
}

ok=false
for _ in $(seq 1 12); do
	sleep 2
	kill -0 "$app" 2>/dev/null || { echo "the app quit"; cat "$root/app.log"; exit 1; }
	screen="$(read_screen)"
	if grep -q "Smoke task" <<<"$screen" && grep -q "Say hello" <<<"$screen" && grep -q "Hello, world!" <<<"$screen"; then
		ok=true
		break
	fi
done
screencapture -x build/smoke.png || echo "no screenshot"
shells="$({ pgrep -P "${pids[0]}" || true; } | wc -l | tr -d " ")"
{
	echo "memory after start: $(($(ps -o rss= -p "$app") / 1024)) MB, shells the daemon runs for the app: $shells"
	echo "app log:"
	tail -3 "$root/app.log"
	echo "on screen:"
	sort -u <<<"$screen" | cut -c1-160 | head -20
} | tee build/smoke.txt
$ok || { echo "the task and its chat are not on screen" | tee -a build/smoke.txt; exit 1; }
[ "$shells" -ge 1 ] || { echo "no terminal was opened" | tee -a build/smoke.txt; exit 1; }
echo "smoke: the task, its chat and its terminal are up" | tee -a build/smoke.txt
