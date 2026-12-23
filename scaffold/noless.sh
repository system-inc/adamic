#!/usr/bin/env bash
# Adamic Loom's own probe over the change, then its tests and planted faults. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go test -count=1 -v -run '^TestReaderProbe$' ./go/command/steward/receipts/ | grep -E 'PROBE|^ok|FAIL|panic' | cut -c1-420
rm go/command/steward/receipts/reader_probe_test.go
bash scaffold/map.sh
mv scaffold/kit/step.sh scaffold/step.sh
bash scaffold/step.sh go/command/steward/receipts/receipts.mutants.md
