#!/usr/bin/env bash
# The quick checks, a probe and the planted faults, the checks and the faults each deciding how this ends. Never landed.
bash scaffold/map.sh; quick=$?
cp scaffold/probe_test.go.txt go/command/steward/receipts/probe_test.go
(source go/setup/sandboxed-job.sh && go test -count=1 -v -run TestProbe ./go/command/steward/receipts/ | grep PROBE)
rm go/command/steward/receipts/probe_test.go
mv scaffold/kit/step.sh scaffold/step.sh
sed -i 's/(red on|declarations)//' scaffold/step.sh; grep -c "'^Mutants:.\*|" scaffold/step.sh
git -c user.name=x -c user.email=x@x -c commit.gpgsign=false commit -qam kit
bash scaffold/step.sh go/command/steward/receipts/receipts.mutants.md; faults=$?
echo "ENDS quick $quick, faults $faults"; [ "$quick$faults" = 00 ]
