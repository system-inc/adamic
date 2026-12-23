#!/usr/bin/env bash
# A first look at the receipts package. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go vet ./go/command/steward/receipts/... && go test -count=1 ./go/command/steward/receipts/... 2>&1 | cut -c1-1500 | head -150
go run ./go/internal/compiler_census/cmd/dependencies -write; go run ./go/internal/reads_lines/cmd/reads_lines -write; echo POLICY BEGIN; git diff -- go/command/steward/policy; echo POLICY END; bash scaffold/proof.sh floor; bash scaffold/step.sh go/command/steward/receipts/receipts.mutants.md; bash scaffold/proof.sh cohere
