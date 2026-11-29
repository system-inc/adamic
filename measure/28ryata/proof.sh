#!/bin/bash
# #28ryata (a1) with #gt5pbfe beneath, sealed: vet, the view's pins and the match brand verbose, M8 planted and restored,
# then internal/lower's view and cast tests, internal/native, native_runtime, runtimeproducts, javascript, the admission
# delta and internal/oracle whole. Never lands.
# It runs after: sandboxed_repositories && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle ./internal/native
set -uo pipefail
echo "box $(hostname) $(nproc) cpus, load $(cut -d' ' -f1-3 /proc/loadavg), tree $(git rev-parse HEAD)"
T="$TMPDIR/28ryata"
mkdir -p "$T"
F=internal/native/union.go
cp "$F" "$T/union.go.orig"
go vet ./internal/lower ./internal/native ./internal/javascript ./internal/oracle ./cmd/adamic-admission-delta > "$T/vet.log" 2>&1 && echo "PASS vet" || { cat "$T/vet.log"; echo "FAIL vet"; exit 1; }
go test -count=1 -v -run '^TestDictionaryView|^TestReflectGetRegExpMatchBrand$' ./internal/oracle > "$T/pins.log" 2>&1; code=$?
grep -E -- '^\s*--- (PASS|FAIL)' "$T/pins.log"
[ $code = 0 ] && echo "PASS the pins" || { grep -E '_test.go:[0-9]+:' -A4 "$T/pins.log"; tail -30 "$T/pins.log"; echo "FAIL pins"; exit 1; }
python3 -I - "$F" <<'PY' || { cp "$T/union.go.orig" "$F"; echo "FAIL mutant seam"; exit 1; }
import sys
path = sys.argv[1]
text = open(path).read()
seam = 'e.line("if (%s == NULL || %s->kind != adamic_kind_array) {", value, value)'
if text.count(seam) != 1:
    sys.exit("seam not found once")
open(path, "w").write(text.replace(seam, 'e.line("if (true) {")', 1))
PY
go test -count=1 -v -run '^TestDictionaryViewAgreesWithNode$' ./internal/oracle > "$T/m8.log" 2>&1
cp "$T/union.go.orig" "$F"
git diff --quiet -- "$F" || { echo "FAIL union.go not restored"; exit 1; }
grep -E -- '--- FAIL' "$T/m8.log"
red=$(grep -cE -- '--- FAIL: TestDictionaryViewAgreesWithNode/array_(cast|identity|walk)\.ts' "$T/m8.log")
other=$(grep -E -- '--- FAIL: TestDictionaryViewAgreesWithNode/' "$T/m8.log" | grep -cvE 'array_(cast|identity|walk)\.ts')
if [ "$red" = 3 ] && [ "$other" = 0 ]; then echo "PASS M8: the three array rows red, the rest green"; else tail -30 "$T/m8.log"; echo "FAIL M8: $red array rows red, $other others"; exit 1; fi
go test -count=1 -timeout 0 -run 'DictionaryView|CastStop|Cast' ./internal/lower > "$T/lower.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/lower.log"
[ $code = 0 ] && echo "PASS lower's view and cast tests" || { grep -B3 -A20 -- '--- FAIL' "$T/lower.log" | head -60; echo "FAIL lower"; exit 1; }
go test -count=1 -timeout 0 ./internal/native ./internal/native_runtime ./internal/native/runtimeproducts ./internal/javascript ./cmd/adamic-admission-delta > "$T/whole.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/whole.log"
[ $code = 0 ] && echo "PASS native, native_runtime, runtimeproducts, javascript and the admission delta whole" || { grep -B3 -A20 -- '--- FAIL' "$T/whole.log" | head -80; echo "FAIL whole"; exit 1; }
go test -count=1 -timeout 0 ./internal/oracle > "$T/oracle.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/oracle.log" | head -20
[ $code = 0 ] && echo "PASS internal/oracle whole" || { grep -B3 -A20 -- '--- FAIL' "$T/oracle.log" | head -80; echo "FAIL oracle"; exit 1; }
echo VERDICT PASS
