#!/usr/bin/env bash
# Whether each product recipe that is new or edited declares every file it reads, and its row for recipes.json when it
# does (cmd/cover). It runs in a Loom job, whose command recipes_test.go's red message gives whole. A recipe can be named
# instead, `cover.sh <its package's directory> <its function>`, or every one, `cover.sh --every`.
set -uo pipefail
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
go run ./go/command/steward/product_recipes/cmd/cover "$@"
