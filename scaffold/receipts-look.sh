#!/usr/bin/env bash
# A first look at the receipts package. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go vet ./go/command/steward/receipts/... && go test -count=1 ./go/command/steward/receipts/... 2>&1 | cut -c1-1500 | head -150
go run ./go/internal/compiler_census/cmd/compiler_census -write 2>&1 | tail -3; ls go/internal/compiler_census/cmd 2>/dev/null; go run ./go/internal/reads_lines/cmd/reads_lines -write 2>&1 | tail -3; git diff --stat -- go/command/steward/policy; git diff -- go/command/steward/policy | head -60
