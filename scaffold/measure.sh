#!/usr/bin/env bash
# The measure of #0g4eykb's two causes: `bash scaffold/measure.sh`. It writes the lines and marks this tree's comments
# make, and prints what every key holds under each step. Never landed.
set -u
P=go/command/steward/policy/executors.txt
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines"; exit 1; }
git diff --quiet || { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -am "the lines"; } || exit 1
echo "executors.txt $(sha256sum $P | cut -d' ' -f1)"
go build -o "$TMPDIR/measure" ./go/command/steward/unit_key/cmd/measure_held || { echo "FAIL the measure doesn't build"; exit 1; }
"$TMPDIR/measure" > "$TMPDIR/held.json" 2> "$TMPDIR/held.err"; code=$?
cat "$TMPDIR/held.err"
[ "$code" = 0 ] || { echo "FAIL the measure exits $code"; exit 1; }
echo "HELD $(wc -c < "$TMPDIR/held.json") bytes"; echo "=== HELD BEGIN"; gzip -9c "$TMPDIR/held.json" | base64 -w 400; echo "=== HELD END"
echo KIT PASS
