#!/usr/bin/env bash
# Every small proof of the settings change in one job: the packages it touches, the two debug tests Adamic named, the
# floor, cohere and the merge's own Mutants step. Never landed.
set -u
source go/setup/sandboxed-job.sh || exit 1
bad=0
say() { echo "=== $1 $2"; [ "$2" = pass ] || bad=1; }
go vet ./go/compiler/build_cache/ ./go/compiler/native/runtime_products/ ./go/internal/lowered/ > "$TMPDIR/vet.log" 2>&1 && say vet pass || { cat "$TMPDIR/vet.log"; say vet fail; }
sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
{ go test -count=1 -timeout 0 -run '^TestProduct_' ./go/compiler/native/runtime_products/ && go test -count=1 -timeout 0 ./go/compiler/build_cache/... ./go/compiler/native/runtime_products/ ./go/compiler/native_runtime/ ./go/internal/lowered/ ./go/command/steward/policy/ ./go/command/steward/product_recipes/... ./go/internal/reads_lines/... ; } > "$TMPDIR/tests.log" 2>&1 && say tests pass || say tests fail
grep -E '^(ok|FAIL|---)|_test.go:[0-9]+:' "$TMPDIR/tests.log" | cut -c1-400 | head -40
{ go test -count=1 -timeout 0 -run '^TestProduct_CommandRuntimeDebug$' ./go/command/adamic/ && go test -count=1 -timeout 0 -run '^TestProduct_DebugCommandDriver$' ./go/compiler/native/ && go test -count=1 -timeout 10m -v -run '^(TestDebugSourcePaths|TestDebugSourcePathsSplit)$' ./go/compiler/native/ ; } > "$TMPDIR/debug.log" 2>&1 && say debug-paths pass || say debug-paths fail
grep -E '^(ok|FAIL|---)|_test.go:[0-9]+: build' "$TMPDIR/debug.log" | cut -c1-400
bash scaffold/proof.sh floor && say floor pass || say floor fail
bash scaffold/proof.sh cohere && say cohere pass || say cohere fail
bash scaffold/step.sh go/compiler/build_cache/settings.mutants.md && say step pass || say step fail
[ "$bad" = 0 ] && echo ALL PASS || { echo ALL FAIL; exit 1; }
