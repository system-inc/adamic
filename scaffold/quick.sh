#!/usr/bin/env bash
# The quick checks and the planted faults, each deciding how this ends. Never landed.
bash scaffold/map.sh; quick=$?
mv scaffold/kit/step.sh scaffold/step.sh
git -c user.name=x -c user.email=x@x -c commit.gpgsign=false commit -qam kit
bash scaffold/step.sh go/command/steward/receipts/receipts.mutants.md; faults=$?
echo "ENDS quick $quick, faults $faults"; [ "$quick$faults" = 00 ]
