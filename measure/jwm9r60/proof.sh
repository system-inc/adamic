#!/bin/bash
# #jwm9r60 sealed: gofmt and vet, TestSha256AgreesWithNode verbose, mutants M1 (a round constant) and M2 (the second
# padding block dropped) planted, each red, and restored, then internal/oracle whole. Never lands.
# It runs after: sandboxed_repositories && sandboxed_npm stage3/api && sandboxed_products ./internal/oracle
set -uo pipefail
echo "box $(hostname) $(nproc) cpus, load $(cut -d' ' -f1-3 /proc/loadavg), tree $(git rev-parse HEAD)"
T="$TMPDIR/jwm9r60"
mkdir -p "$T"
F=internal/oracle/testdata/sha256/sha256.a
cp "$F" "$T/sha256.a.orig"
[ -z "$(gofmt -l internal/oracle)" ] && echo "PASS gofmt" || { gofmt -l internal/oracle; echo "FAIL gofmt"; exit 1; }
go vet ./internal/oracle > "$T/vet.log" 2>&1 && echo "PASS vet" || { cat "$T/vet.log"; echo "FAIL vet"; exit 1; }
start=$(date +%s.%N)
go test -count=1 -v -run '^TestSha256AgreesWithNode$' ./internal/oracle > "$T/pin.log" 2>&1; code=$?
echo "the pin took $(awk -v a="$start" -v b="$(date +%s.%N)" 'BEGIN { printf "%.1f", b - a }') s"
grep -E -- '^\s*--- (PASS|FAIL)' "$T/pin.log"
[ $code = 0 ] && echo "PASS the pin" || { grep -E '_test.go:[0-9]+:' -A6 "$T/pin.log" | head -60; tail -30 "$T/pin.log"; echo "FAIL pin"; exit 1; }
mutant() {
	local name=$1 from=$2 to=$3
	python3 -I - "$F" "$from" "$to" <<'PY' || { cp "$T/sha256.a.orig" "$F"; echo "FAIL mutant $name seam"; exit 1; }
import sys
path, before, after = sys.argv[1], sys.argv[2], sys.argv[3]
text = open(path).read()
if text.count(before) != 1:
    sys.exit("seam not found once: " + before)
open(path, "w").write(text.replace(before, after, 1))
PY
	go test -count=1 -v -run '^TestSha256AgreesWithNode$' ./internal/oracle > "$T/$name.log" 2>&1; local mcode=$?
	cp "$T/sha256.a.orig" "$F"
	git diff --quiet -- "$F" || { echo "FAIL $F not restored after $name"; exit 1; }
	if [ $mcode != 0 ] && grep -q "Node: " "$T/$name.log"; then echo "PASS mutant $name: red on Node's lines"; else tail -20 "$T/$name.log"; echo "FAIL mutant $name survived"; exit 1; fi
}
mutant M1 "0xe49b69c1, 0xefbe4786," "0xe49b69c1, 0xefbe4787,"
mutant M2 "const tailLength = remaining < 56 ? 64 : 128;" "const tailLength = 64;"
go test -count=1 -timeout 0 ./internal/oracle > "$T/oracle.log" 2>&1; code=$?
grep -E -- '^(--- FAIL|ok |FAIL)' "$T/oracle.log" | head -20
[ $code = 0 ] && echo "PASS internal/oracle whole" || { grep -B3 -A20 -- '--- FAIL' "$T/oracle.log" | head -300; echo "FAIL oracle"; exit 1; }
echo VERDICT PASS
