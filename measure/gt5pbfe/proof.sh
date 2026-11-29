#!/bin/bash
# #gt5pbfe before review, sealed: vet, the brand pins verbose, the own-name mutant planted and restored, the run-time key
# road's oracle tests, internal/javascript whole and internal/oracle whole. Never lands.
# It runs after: sandboxed_repositories && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle
set -uo pipefail
echo "box $(hostname) $(nproc) cpus, load $(cut -d' ' -f1-3 /proc/loadavg), tree $(git rev-parse HEAD)"
T="$TMPDIR/gt5pbfe"
mkdir -p "$T"
F=internal/javascript/dynamic_keyed.go
cp "$F" "$T/keyed.orig"
go vet ./internal/javascript ./internal/oracle > "$T/vet.log" 2>&1 && echo "PASS vet" || { cat "$T/vet.log"; echo "FAIL vet"; exit 1; }
go test -count=1 -v -run '^TestReflectGetRegExpMatchBrand$' ./internal/oracle > "$T/pins.log" 2>&1; code=$?
grep -E -- '^\s*--- (PASS|FAIL)' "$T/pins.log"
[ $code = 0 ] && echo "PASS the brand pins" || { grep -E '_test.go:[0-9]+:' -A4 "$T/pins.log"; tail -30 "$T/pins.log"; echo "FAIL pins"; exit 1; }
python3 -I - "$F" <<'PY' || { cp "$T/keyed.orig" "$F"; echo "FAIL mutant seam"; exit 1; }
import sys
path = sys.argv[1]
text = open(path).read()
seam = "adamicRegExpMatches.has(value)"
if text.count(seam) != 1:
    sys.exit("seam not found once")
open(path, "w").write(text.replace(seam, "Object.hasOwn(value, 'input')", 1))
PY
go test -count=1 -v -run '^TestReflectGetRegExpMatchBrand$' ./internal/oracle > "$T/m.log" 2>&1
cp "$T/keyed.orig" "$F"
git diff --quiet -- "$F" || { echo "FAIL dynamic_keyed.go not restored"; exit 1; }
grep -E -- '--- FAIL' "$T/m.log"
if grep -q -- '--- FAIL: TestReflectGetRegExpMatchBrand/regexp_match_metadata.ts' "$T/m.log" && [ "$(grep -c -- '--- FAIL: TestReflectGetRegExpMatchBrand/' "$T/m.log")" = 1 ]; then
	echo "PASS mutant: the repro alone red"
else
	tail -30 "$T/m.log"; echo "FAIL mutant"; exit 1
fi
go test -count=1 -timeout 0 ./internal/javascript > "$T/js.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/js.log"
[ $code = 0 ] && echo "PASS internal/javascript whole" || { grep -B3 -A20 -- '--- FAIL' "$T/js.log" | head -60; echo "FAIL javascript"; exit 1; }
go test -count=1 -timeout 0 ./internal/oracle > "$T/oracle.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/oracle.log" | head -20
[ $code = 0 ] && echo "PASS internal/oracle whole" || { grep -B3 -A20 -- '--- FAIL' "$T/oracle.log" | head -80; echo "FAIL oracle"; exit 1; }
echo VERDICT PASS
