#!/usr/bin/env bash
# #ppkjh2p: the function-as-object stop's pins, its mutant, and internal/lower's tests that relate functions.
set -uo pipefail
source /opt/adamic-block/environment.sh
source cloud/sandboxed-job.sh
sandboxed_npm stage3/api stage3/typescript >/dev/null 2>&1 || true
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-timeout=40m"
log="$TMPDIR/fnv"
mkdir -p "$log"
verdict=0
step() {
	local name=$1
	shift
	if "$@" > "$log/$name.log" 2>&1; then
		echo "PASS $name"
	else
		echo "FAIL $name"
		grep -E -- '--- FAIL|want |got |panic:|\.go:[0-9]+:' "$log/$name.log" | head -40
		verdict=1
	fi
}
sandboxed_products ./internal/oracle > "$log/products.log" 2>&1 || { echo "FAIL products"; tail -20 "$log/products.log"; }
step pins go test -count=1 ./internal/oracle/ -run 'TestFunctionSeenAsObjectStops' -v
step lower-whole go test -count=1 ./internal/lower/
cp internal/lower/invariance.go "$log/invariance.go.orig"
python3 - <<'PY'
from pathlib import Path
p = Path("internal/lower/invariance.go")
s = p.read_text()
old = "\tif l.functionSeenAsObject(from, to) {\n"
assert s.count(old) == 1
p.write_text(s.replace(old, "\tif false && l.functionSeenAsObject(from, to) {\n"))
PY
if go test -count=1 ./internal/oracle/ -run 'TestFunctionSeenAsObjectStops/e06.ts' > "$log/mutant.log" 2>&1; then
	echo "FAIL mutant M1 (the stop dropped) survived"
	verdict=1
else
	echo "PASS mutant M1 (the stop dropped) red:"
	grep -E -- '--- FAIL|want ' "$log/mutant.log" | head -6
fi
cp "$log/invariance.go.orig" internal/lower/invariance.go
python3 - <<'PY'
from pathlib import Path
p = Path("internal/lower/invariance.go")
s = p.read_text()
old = '\treturn !l.isLibraryType(to, "Function", "CallableFunction", "NewableFunction")\n'
assert s.count(old) == 1
p.write_text(s.replace(old, '\tsymbol := to.Symbol()\n\treturn symbol != nil && len(symbol.Declarations) != 0 && programDeclared(symbol)\n'))
PY
if go test -count=1 ./internal/oracle/ -run 'TestFunctionSeenAsObjectStops/readonly.ts' > "$log/mutant2.log" 2>&1; then
	echo "FAIL mutant M2 (the program-declared exemption back) survived"
	verdict=1
else
	echo "PASS mutant M2 (the program-declared exemption back) red:"
	grep -E -- '--- FAIL|want ' "$log/mutant2.log" | head -6
fi
cp "$log/invariance.go.orig" internal/lower/invariance.go
[ "$verdict" = 0 ] && echo "VERDICT PASS" || echo "VERDICT FAIL"
exit "$verdict"
