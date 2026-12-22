#!/usr/bin/env bash
# What moved since the wide runs: the recipe list. Never landed.
set -u
source go/setup/sandboxed-job.sh || exit 1
bad=0
go test -count=1 -timeout 0 ./go/command/steward/... ./go/internal/reads_lines/... > "$TMPDIR/tests.log" 2>&1 || bad=1
grep -E '^(ok|FAIL|---)|_test.go:[0-9]+:' "$TMPDIR/tests.log" | cut -c1-300 | head -60
bash scaffold/proof.sh cohere || bad=1
bash scaffold/proof.sh floor || bad=1
[ "$bad" = 0 ] && echo ALL PASS || { echo ALL FAIL; exit 1; }
