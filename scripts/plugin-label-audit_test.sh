#!/bin/sh
# Tests scripts/plugin-label-audit.sh on synthetic trees (clean, unlabeled log,
# global-annotated log, missing UI label, fewer than 2 examples, undocumented
# example).
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
audit="$here/plugin-label-audit.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fail=0

make_good_tree() {
	dir=$1
	rm -rf "$dir"
	mkdir -p \
		"$dir/internal/plugins/sub" \
		"$dir/web/packages/ui/src/components/plugin-panel" \
		"$dir/mobile/src/screens" \
		"$dir/plugin-examples/ex-one" \
		"$dir/plugin-examples/ex-two" \
		"$dir/public-docs"

	cat >"$dir/internal/plugins/sub/ok.go" <<'EOF'
package sub

import "log/slog"

func f(id string, err error) {
	slog.Warn("plugins: failed", "plugin", id, "err", err)
	slog.Warn("plugins: global db error", "err", err) // audit:global
}
EOF
	cat >"$dir/web/packages/ui/src/components/plugin-panel/plugin-panel-pane.tsx" <<'EOF'
export function Pane({ pluginId }: { pluginId: string }) {
  return <div data-plugin={pluginId} />;
}
EOF
	cat >"$dir/mobile/src/screens/PluginPanelScreen.tsx" <<'EOF'
export function PluginPanelScreen({ pluginId }: { pluginId: string }) {
  return pluginId;
}
EOF
	echo '{}' >"$dir/plugin-examples/ex-one/smind-plugin.json"
	echo '# ex-one' >"$dir/plugin-examples/ex-one/README.md"
	echo '{}' >"$dir/plugin-examples/ex-two/smind-plugin.json"
	echo '# ex-two' >"$dir/plugin-examples/ex-two/README.md"
	printf 'Examples: ex-one and ex-two.\n' >"$dir/public-docs/plugins-authoring.md"
}

expect_pass() {
	name=$1
	dir=$2
	if ! sh "$audit" --root "$dir" >"$work/out" 2>&1; then
		echo "FAIL: $name: expected pass, got failure:" >&2
		cat "$work/out" >&2
		fail=1
	fi
}

expect_fail() {
	name=$1
	dir=$2
	needle=$3
	if sh "$audit" --root "$dir" >"$work/out" 2>&1; then
		echo "FAIL: $name: expected failure containing '$needle', got pass" >&2
		fail=1
		return
	fi
	if ! grep -qF -- "$needle" "$work/out"; then
		echo "FAIL: $name: output missing '$needle':" >&2
		cat "$work/out" >&2
		fail=1
	fi
}

# 1. Clean tree passes.
make_good_tree "$work/good"
expect_pass "clean-tree" "$work/good"

# 2. Unlabeled slog.Warn fails.
make_good_tree "$work/unlabeled-log"
cat >>"$work/unlabeled-log/internal/plugins/sub/ok.go" <<'EOF'
func bad(err error) {
	slog.Warn("plugins: mystery failure", "err", err)
}
EOF
expect_fail "unlabeled-log" "$work/unlabeled-log" "unlabeled plugin log"

# 3. Missing data-plugin on web pane fails.
make_good_tree "$work/unlabeled-web"
echo 'export function Pane() { return <div />; }' >"$work/unlabeled-web/web/packages/ui/src/components/plugin-panel/plugin-panel-pane.tsx"
expect_fail "unlabeled-web" "$work/unlabeled-web" "data-plugin={pluginId}"

# 4. Fewer than 2 examples fails.
make_good_tree "$work/one-example"
rm -rf "$work/one-example/plugin-examples/ex-two"
expect_fail "one-example" "$work/one-example" "at least 2 example plugins"

# 5. Undocumented example fails.
make_good_tree "$work/undoc-example"
echo 'Examples: ex-one only.' >"$work/undoc-example/public-docs/plugins-authoring.md"
expect_fail "undoc-example" "$work/undoc-example" "does not mention example plugin-examples/ex-two"

# 6. Missing README in example fails.
make_good_tree "$work/no-readme"
rm -f "$work/no-readme/plugin-examples/ex-two/README.md"
expect_fail "no-readme" "$work/no-readme" "missing README.md"

if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "plugin-label-audit_test: ok"
