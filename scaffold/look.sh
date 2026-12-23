#!/usr/bin/env bash
# A first look at the receipts package. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go vet ./go/command/steward/receipts/... && go test -count=1 ./go/command/steward/receipts/... 2>&1 | cut -c1-1500 | head -150
go run ./go/internal/compiler_census/cmd/dependencies -write; go run ./go/internal/reads_lines/cmd/reads_lines -write; echo POLICY BEGIN; git diff --exit-code --stat && echo CLEAN; git diff -- go/command/steward/policy; echo POLICY END; bash scaffold/proof.sh floor; bash scaffold/step.sh go/command/steward/receipts/receipts.mutants.md; bash scaffold/proof.sh cohere
go test -count=1 ./go/command/steward/policy/ ./go/internal/compiler_census/ ./go/internal/reads_lines/... ./go/command/steward/unit_key/... ./go/command/steward/product_recipes/... 2>&1 | grep -vE '^ok|no test files' | head -40; echo NEIGHBOURS "${PIPESTATUS[0]}"
