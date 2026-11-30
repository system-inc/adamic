#!/bin/bash
# #jwm9r60's bitwise head, sealed: gofmt and vet, the wide pin, the sweep's and bitwise.a's families on every
# backend, bitwise.c's GCC unit, mutants W1 to W3 each red on the wide pin and green on the sweep, then
# internal/native, native_runtime, runtimeproducts and internal/oracle whole. Never lands.
# It runs after: sandboxed_repositories && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle ./internal/native
set -uo pipefail
echo "box $(hostname) $(nproc) cpus, load $(cut -d' ' -f1-3 /proc/loadavg), tree $(git rev-parse HEAD)"
T="$TMPDIR/bitwise"
mkdir -p "$T"
F=internal/native_runtime/c/bitwise.c
cp "$F" "$T/bitwise.c.orig"
[ -z "$(gofmt -l internal/oracle)" ] && echo "PASS gofmt" || { gofmt -l internal/oracle; echo "FAIL gofmt"; exit 1; }
go vet ./internal/oracle ./internal/native ./internal/native_runtime > "$T/vet.log" 2>&1 && echo "PASS vet" || { cat "$T/vet.log"; echo "FAIL vet"; exit 1; }
pins='^(TestBitwiseWideValuesAgreeWithNode|Test[A-Za-z]*AgreesWithNode_bitwise(_sweep)?)$'
go test -count=1 -v -run "$pins" ./internal/oracle > "$T/pins.log" 2>&1; code=$?
grep -E -- '^\s*--- (PASS|FAIL|SKIP)' "$T/pins.log"
[ $code = 0 ] && echo "PASS the pins" || { grep -E '_test.go:[0-9]+:' -A6 "$T/pins.log" | head -60; tail -30 "$T/pins.log"; echo "FAIL pins"; exit 1; }
go test -count=1 -v -run 'GCCRuntimeBitwise' ./internal/native > "$T/gcc.log" 2>&1; code=$?
grep -E -- '^\s*--- (PASS|FAIL|SKIP)' "$T/gcc.log"
[ $code = 0 ] && echo "PASS bitwise.c's GCC unit" || { tail -30 "$T/gcc.log"; echo "FAIL gcc"; exit 1; }
mutant() {
	local name=$1 from=$2 to=$3
	python3 -I - "$F" "$from" "$to" <<'PY' || { cp "$T/bitwise.c.orig" "$F"; echo "FAIL mutant $name seam"; exit 1; }
import sys
path, before, after = sys.argv[1], sys.argv[2], sys.argv[3]
text = open(path).read()
if text.count(before) != 1:
    sys.exit("seam not found once: " + before)
open(path, "w").write(text.replace(before, after, 1))
PY
	go test -count=1 -v -run '^TestBitwiseWideValuesAgreeWithNode$' ./internal/oracle > "$T/$name.wide.log" 2>&1; local wide=$?
	go test -count=1 -v -run '^TestNativeAgreesWithNode_bitwise_sweep$' ./internal/oracle > "$T/$name.sweep.log" 2>&1; local sweep=$?
	cp "$T/bitwise.c.orig" "$F"
	git diff --quiet -- "$F" || { echo "FAIL $F not restored after $name"; exit 1; }
	if [ $wide != 0 ]; then echo "PASS mutant $name: red on the wide pin ($(grep -oE '(release|sanitized|javascript) disagrees' "$T/$name.wide.log" | head -1))"; else tail -20 "$T/$name.wide.log"; echo "FAIL mutant $name survived the wide pin"; exit 1; fi
	[ $sweep = 0 ] && echo "NOTE mutant $name: the sweep stays green, so only the wide pin holds this road" || echo "NOTE mutant $name: the sweep is red too"
}
mutant W1 "if (value > -9223372036854775808.0 && value < 9223372036854775808.0) {" "if (true) {"
mutant W2 "value < 9223372036854775808.0" "value < 18446744073709551616.0"
mutant W3 "return (uint32_t)(uint64_t)(int64_t)value;" "return (uint32_t)(int32_t)value;"
go test -count=1 -timeout 0 ./internal/native ./internal/native_runtime ./internal/native/runtimeproducts > "$T/whole.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/whole.log"
[ $code = 0 ] && echo "PASS native, native_runtime and runtimeproducts whole" || { grep -B3 -A20 -- '--- FAIL' "$T/whole.log" | head -300; echo "FAIL whole"; exit 1; }
go test -count=1 -timeout 0 ./internal/oracle > "$T/oracle.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/oracle.log" | head -20
[ $code = 0 ] && echo "PASS internal/oracle whole" || { grep -B3 -A20 -- '--- FAIL' "$T/oracle.log" | head -300; echo "FAIL oracle"; exit 1; }
echo VERDICT PASS
