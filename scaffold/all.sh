#!/usr/bin/env bash
# Every proof of the printed key in one job. Never landed.
set -u
source go/setup/sandboxed-job.sh || exit 1
bad=0
say() { echo "=== $1 $2"; [ "$2" = pass ] || bad=1; }
go vet ./go/command/steward/whole_suite/ > "$TMPDIR/vet.log" 2>&1 && say vet pass || { cat "$TMPDIR/vet.log"; say vet fail; }
go test -count=1 -timeout 0 ./go/command/steward/... ./go/internal/reads_lines/... > "$TMPDIR/tests.log" 2>&1 && say tests pass || say tests fail
grep -E '^(ok|FAIL|---)|_test.go:[0-9]+:' "$TMPDIR/tests.log" | cut -c1-300 | head -60
bash scaffold/proof.sh cohere && say cohere pass || say cohere fail
bash scaffold/proof.sh floor && say floor pass || say floor fail
bash scaffold/step.sh go/command/steward/whole_suite/verdict_plan.mutants.md && say step pass || say step fail
[ "$bad" = 0 ] && echo ALL PASS || { echo ALL FAIL; exit 1; }
