#!/usr/bin/env bash
# The receipts' own proof, then the tests of what else reads a trace. Never landed.
bash scaffold/look.sh; code=$?
source go/setup/sandboxed-job.sh || exit 1
go test -count=1 ./go/compiler/build_cache/ ./go/compiler/build_cache/cmd/traced/ ./go/command/steward/audit_reads/ 2>&1 | tail -30; echo "TRACE READERS ${PIPESTATUS[0]}"
exit $code
