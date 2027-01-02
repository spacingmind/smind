#!/bin/sh
# `task test`: with SMIND_TEST_BASE set (scripts/verify.sh sets it), run only the
# tests the change affects, using the same selector as CI (scripts/ciselect, #1240);
# without it, run the whole suite (task test:all).
#
#	SMIND_TEST_BASE=origin/develop scripts/test-affected.sh
set -eu

base="${SMIND_TEST_BASE:-}"
if [ -z "$base" ]; then
	exec task test:all
fi

sel="$(go run ./scripts/ciselect -base "$base")"
echo "$sel"
get() { printf '%s\n' "$sel" | sed -n "s/^$1=//p"; }
go_mode="$(get go)"
web_mode="$(get web)"
misc="$(get misc)"
docs_only="$(get docs_only)"

if [ "$docs_only" = true ]; then
	echo "docs-only change: no tests"
	exit 0
fi

case "$web_mode" in
full) task test:web ;;
changed)
	(
		cd web
		bun install
		for pkg in @smind/ui @smind/relay-client @smind/relay-web @smind/client; do
			bun run --filter "$pkg" test --changed "$base" --passWithNoTests
		done
	)
	;;
esac

case "$go_mode" in
full) task test:go ;;
packages)
	python3 scripts/test-isolation-proof.py --self-test
	# shellcheck disable=SC2046
	python3 scripts/test-isolation-proof.py --packages $(get go_packages)
	;;
esac

if [ "$misc" = true ]; then
	task test:scripts
fi
