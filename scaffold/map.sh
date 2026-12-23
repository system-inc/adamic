#!/usr/bin/env bash
# What the census and the reads lines derive on this tree, as a patch, then the quick checks a new package owes. Never
# landed.
source go/setup/sandboxed-job.sh || exit 1
go run ./go/internal/compiler_census/cmd/dependencies -write || echo "FAIL the census"
go run ./go/internal/reads_lines/cmd/reads_lines -write || echo "FAIL the reads lines"
git diff --stat
echo "=== PATCH"; git diff --full-index; echo "=== END"
go vet ./go/command/steward/receipts/... || exit 1
go test -count=1 ./go/command/steward/receipts/... ./go/command/steward/product_recipes/... ./go/command/steward/unit_key/wide_packages/ ./go/command/steward/policy/ ./go/internal/compiler_census/ ./go/internal/reads_lines/... > "$TMPDIR/quick.log" 2>&1; code=$?
cut -c1-900 "$TMPDIR/quick.log" | tail -40; echo "QUICK CHECKS exit $code"
exit $code
