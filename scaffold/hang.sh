#!/usr/bin/env bash
# A second run that never ends, over the real tools, its setup's time cut to 45 s. Never landed.
set -u
root="$(pwd -P)"; suites=go/command/steward/whole_suite
sed -i 's/secondRunSetup = 10 \* time.Minute/secondRunSetup = 45 * time.Second/' $suites/second_run.go
grep -q 'secondRunSetup = 45 \* time.Second' $suites/second_run.go || { echo "HANG FAIL: the limit wasn't cut"; exit 1; }
printf '{"Replace":{"%s/%s/scaffold_hang_test.go":"%s/scaffold/testdata/hang.go.txt"}}' "$root" "$suites" "$root" > "$TMPDIR/hang.json"
began=$(date +%s)
ADAMIC_STEWARD_REAL_TOOLS=1 go test -overlay "$TMPDIR/hang.json" -count=1 -v -timeout 15m -run '^TestScaffoldHang$/^RealTools$' "./$suites/" > "$TMPDIR/hang.log" 2>&1; code=$?
echo "took $(( $(date +%s) - began )) s"
grep -E 'HANG|Tests: (failed|verdicts|0|1)|--- |_test.go:[0-9]+:' "$TMPDIR/hang.log" | cut -c1-420 | head -40
left=$(ps -eo pid,args | grep -c '[l]ibrary.test'); echo "test binaries still running: $left"
[ "$code" = 0 ] && [ "$left" = 0 ] && echo HANG PASS || { tail -30 "$TMPDIR/hang.log" | cut -c1-300; echo HANG FAIL; exit 1; }
