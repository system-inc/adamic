#!/usr/bin/env bash
# Every small proof of the product check in one job. Never landed.
set -u
source go/setup/sandboxed-job.sh || exit 1
bad=0
say() { echo "=== $1 $2"; [ "$2" = pass ] || bad=1; }
go vet ./go/command/steward/product_recipes/... > "$TMPDIR/vet.log" 2>&1 && say vet pass || { cat "$TMPDIR/vet.log"; say vet fail; }
go test -count=1 -timeout 0 ./go/command/steward/product_recipes/... ./go/command/steward/policy/ ./go/internal/reads_lines/... > "$TMPDIR/tests.log" 2>&1 && say tests pass || say tests fail
grep -E '^(ok|FAIL|---)|_test.go:[0-9]+:' "$TMPDIR/tests.log" | cut -c1-400 | head -40
bash scaffold/proof.sh floor && say floor pass || say floor fail
bash scaffold/proof.sh cohere && say cohere pass || say cohere fail
bash scaffold/step.sh go/command/steward/product_recipes/recipe_reads/recipe_reads.mutants.md && say step pass || say step fail
[ "$bad" = 0 ] && echo ALL PASS || { echo ALL FAIL; exit 1; }
