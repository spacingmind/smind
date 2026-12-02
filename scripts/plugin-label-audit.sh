#!/bin/sh
# AC34-AC36 plugin labeling and examples audit script.
#
# Checks:
#   1. AC34 (daemon logs): every slog/log call in internal/plugins/ (non-test Go
#      files) labels its plugin via a "plugin" or "plugins" structured field (or
#      carries an explicit `// audit:global` annotation for non-plugin-specific
#      aggregate operations).
#   2. AC34 (UI): web and mobile plugin panel/row surfaces attribute output to
#      pluginId / owner.plugin.
#   3. AC35 (docs & examples): at least two example plugins exist under
#      plugin-examples/, each has smind-plugin.json and README.md, and
#      public-docs/plugins-authoring.md references each example id.
#
# Usage: scripts/plugin-label-audit.sh [--root <dir>]
# Exit:  0 on pass, 1 on any violation.
set -eu

root="$(cd "$(dirname "$0")/.." && pwd)"
while [ $# -gt 0 ]; do
	case $1 in
	--root)
		shift
		[ $# -gt 0 ] || { echo "plugin-label-audit: --root requires a directory" >&2; exit 2; }
		root=$1
		;;
	*)
		echo "plugin-label-audit: unknown argument: $1" >&2
		exit 2
		;;
	esac
	shift
done

fail=0

bad() {
	echo "plugin-label-audit: FAIL: $*" >&2
	fail=1
}

# 1. AC34: Daemon log calls in internal/plugins/ must carry "plugin" or "plugins"
#    unless explicitly marked with `// audit:global`.
if [ -d "$root/internal/plugins" ]; then
	for f in $(find "$root/internal/plugins" -name '*.go' ! -name '*_test.go' | sort); do
		# Match slog.(Debug|Info|Warn|Error) or log.(Print|Printf|Println) lines.
		matches=$(grep -nE '\b(slog\.(Debug|Info|Warn|Error)|log\.Print(f|ln)?)\(' "$f" || true)
		if [ -z "$matches" ]; then
			continue
		fi
		# Check each matched line.
		printf '%s\n' "$matches" | while IFS= read -r line; do
			lineno=$(printf '%s' "$line" | cut -d: -f1)
			body=$(printf '%s' "$line" | cut -d: -f2-)
			# Allow explicit global-only logs annotated with `// audit:global`.
			if printf '%s' "$body" | grep -qF 'audit:global'; then
				continue
			fi
			# Require "plugin" or "plugins" key on the log call line.
			if ! printf '%s' "$body" | grep -qE '"plugins?"[[:space:]]*,'; then
				rel=${f#"$root/"}
				echo "plugin-label-audit: FAIL: unlabeled plugin log at ${rel}:${lineno}: ${body}" >&2
				exit 1
			fi
		done || fail=1
	done
fi

# 2. AC34: Web and mobile plugin UI surfaces must attribute plugin output.
web_pane="$root/web/packages/ui/src/components/plugin-panel/plugin-panel-pane.tsx"
if [ -f "$web_pane" ]; then
	if ! grep -qF 'data-plugin={pluginId}' "$web_pane"; then
		bad "web/packages/ui/src/components/plugin-panel/plugin-panel-pane.tsx missing data-plugin={pluginId}"
	fi
fi

mobile_screen="$root/mobile/src/screens/PluginPanelScreen.tsx"
if [ -f "$mobile_screen" ]; then
	if ! grep -qF 'pluginId' "$mobile_screen"; then
		bad "mobile/src/screens/PluginPanelScreen.tsx missing pluginId attribution"
	fi
fi

# 3. AC35: At least two examples under plugin-examples/, each with manifest + README,
#    and each example referenced in public-docs/plugins-authoring.md.
examples_dir="$root/plugin-examples"
authoring_doc="$root/public-docs/plugins-authoring.md"
example_count=0
if [ ! -d "$examples_dir" ]; then
	bad "missing plugin-examples/ directory"
else
	for d in "$examples_dir"/*; do
		[ -d "$d" ] || continue
		name=$(basename "$d")
		case $name in
		.*) continue ;;
		esac
		example_count=$((example_count + 1))
		if [ ! -f "$d/smind-plugin.json" ]; then
			bad "plugin-examples/$name missing smind-plugin.json"
		fi
		if [ ! -f "$d/README.md" ]; then
			bad "plugin-examples/$name missing README.md"
		fi
		if [ -f "$authoring_doc" ] && ! grep -qF "$name" "$authoring_doc"; then
			bad "public-docs/plugins-authoring.md does not mention example plugin-examples/$name"
		fi
	done
	if [ "$example_count" -lt 2 ]; then
		bad "expected at least 2 example plugins in plugin-examples/, found $example_count"
	fi
fi

if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "plugin-label-audit: ok ($example_count examples, all plugin logs and UI surfaces labeled)"
