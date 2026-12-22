#!/usr/bin/env bash
# Whether each product recipe that is new or edited declares every file it reads, and its row for recipes.json when it
# does (cmd/cover). It runs in a Loom job, whose command recipes_test.go's red message gives whole. A recipe can be
# named instead, `cover.sh <its package's directory> <its function>`, or every one, `cover.sh --every`.
set -uo pipefail
# The last line is always a verdict, and only one that says settled exits 0: whatever ends this script before the
# command has said its own, a stage that fails or a command that says nothing, is said as no answer and is red.
verdict=
said="$(mktemp)" || exit 2
finish() {
	local ended=$?
	if [ -z "$verdict" ]; then
		echo "Verdict: no answer. It ended before it could say one, so nothing is covered; what stopped it is above."
		[ "$ended" != 0 ] || ended=2
	fi
	exit "$ended"
}
trap finish EXIT
cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." || exit 2
# shellcheck source=go/setup/sandboxed-job.sh
source go/setup/sandboxed-job.sh || exit 2
sandboxed_typescript_source || exit 2
# npm's own notes would come before the answer, which begins with its verdict, so they are said only when it fails.
npmSaid="$(mktemp)" || exit 2
sandboxed_npm adamic/language/api adamic/language/typescript > "$npmSaid" 2>&1 || { cat "$npmSaid" >&2; exit 2; }
sandboxed_gate_inputs || exit 2
# What the whole suite's tests run under (go/command/steward/whole_suite's suiteVariables), so each product is the one a
# landing builds.
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
# Built and then run, since go run says a line of its own after a command that fails, and the verdict is the last.
answers="$(mktemp -d)/cover" || exit 2
go build -o "$answers" ./go/command/steward/product_recipes/cmd/cover || exit 2
"$answers" "$@" | tee "$said"
ended=${PIPESTATUS[0]}
verdict="$(tail -n 1 "$said")"
case "$verdict" in
	"Verdict: settled"*) exit "$ended" ;;
	"Verdict: "*) [ "$ended" != 0 ] || ended=2; exit "$ended" ;;
esac
verdict=
exit 2
