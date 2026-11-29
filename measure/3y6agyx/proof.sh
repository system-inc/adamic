#!/bin/bash
# #3y6agyx before review, sealed: the dictionary view's two forms allowlisted and its five stop programs listed. Vet,
# the new test verbose, the mutant planted by python and restored with a check, cmd/adamic-admission-delta whole
# (TestRuntimeNotYetListReads reads the real list), and oracle's dictionary view tests. Never lands.
# It runs after: sandboxed_repositories && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle
set -uo pipefail
echo "box $(hostname) $(nproc) cpus, load $(cut -d' ' -f1-3 /proc/loadavg), tree $(git rev-parse HEAD)"
T="$TMPDIR/3y6agyx"
mkdir -p "$T"
F=cmd/adamic-admission-delta/notyet.go
cp "$F" "$T/notyet.go.orig"
go vet ./cmd/adamic-admission-delta > "$T/vet.log" 2>&1 && echo "PASS vet" || { cat "$T/vet.log"; echo "FAIL vet"; exit 1; }
go test -count=1 -v -run '^TestRuntimeNotYetDictionaryViewForms$|^TestRuntimeNotYetListReads$' ./cmd/adamic-admission-delta > "$T/pins.log" 2>&1; code=$?
grep -E -- '^\s*--- (PASS|FAIL)' "$T/pins.log"
[ $code = 0 ] && echo "PASS the pins" || { grep -E '_test.go:[0-9]+:' -A4 "$T/pins.log"; tail -30 "$T/pins.log"; echo "FAIL pins"; exit 1; }
python3 -I - "$F" <<'PY' || { cp "$T/notyet.go.orig" "$F"; echo "FAIL mutant seam"; exit 1; }
import sys
path = sys.argv[1]
text = open(path).read()
seam = '\tir.DictionaryViewRecordStop:     "#2v3xtgm",\n'
if text.count(seam) != 1:
    sys.exit("seam not found once")
open(path, "w").write(text.replace(seam, '', 1))
PY
go test -count=1 -v -run '^TestRuntimeNotYetDictionaryViewForms$|^TestRuntimeNotYetListReads$' ./cmd/adamic-admission-delta > "$T/m1.log" 2>&1
cp "$T/notyet.go.orig" "$F"
git diff --quiet -- "$F" || { echo "FAIL notyet.go not restored"; exit 1; }
grep -E -- '--- FAIL' "$T/m1.log"
if grep -q -- '--- FAIL: TestRuntimeNotYetDictionaryViewForms' "$T/m1.log" && grep -q -- '--- FAIL: TestRuntimeNotYetListReads' "$T/m1.log"; then
	echo "PASS mutant: the form's test and the landed list both red"
else
	tail -30 "$T/m1.log"; echo "FAIL mutant"; exit 1
fi
go test -count=1 -timeout 0 ./cmd/adamic-admission-delta > "$T/whole.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/whole.log"
[ $code = 0 ] && echo "PASS cmd/adamic-admission-delta whole" || { grep -B3 -A20 -- '--- FAIL' "$T/whole.log" | head -80; echo "FAIL whole"; exit 1; }
go test -count=1 -timeout 0 -run 'DictionaryView' ./internal/oracle > "$T/oracle.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/oracle.log"
[ $code = 0 ] && echo "PASS oracle's dictionary view tests" || { grep -B3 -A20 -- '--- FAIL' "$T/oracle.log" | head -60; echo "FAIL oracle"; exit 1; }
echo VERDICT PASS
