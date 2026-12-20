#!/usr/bin/env bash
# #na6sav9's tool measure, never landed: bash scaffold/proof.sh
set -u
go vet ./go/command/steward/unit_key/... || { echo "FAIL vet"; exit 1; }
SCAFFOLD_TOOL_MEASURE=1 SCAFFOLD_TOOL_MEASURE_OUT="$PWD/scaffold/tools.jsonl" go test -count=1 -run '^TestScaffoldToolMeasure$' -v ./go/command/steward/unit_key/ > "$TMPDIR/measure.log" 2>&1
echo "measure exit=$?"
tail -5 "$TMPDIR/measure.log"
python3 -I scaffold/analyze_tools.py scaffold/tools.jsonl | head -c 20000
exit 0
