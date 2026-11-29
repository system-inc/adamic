#!/usr/bin/env bash
# #v48gxes: the optional comparator's two mutants at the head, each beside the test green at head.
set -uo pipefail
source /opt/adamic-block/environment.sh
source cloud/sandboxed-job.sh
sandboxed_products ./internal/oracle > /dev/null 2>&1 || true
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-timeout=40m"
log="$TMPDIR/cmpm"
mkdir -p "$log"
cp internal/lower/object.go "$log/object.go.orig"
verdict=0
if go test -count=1 ./internal/oracle/ -run 'TestSortOptionalComparator' -v > "$log/head.log" 2>&1; then
	echo "PASS head: TestSortOptionalComparator green"
else
	echo "FAIL head"; grep -E -- '--- FAIL|got ' "$log/head.log" | head; verdict=1
fi
mutant() {
	local name=$1 run=$2 old=$3 new=$4
	cp "$log/object.go.orig" internal/lower/object.go
	OLD="$old" NEW="$new" python3 - <<'PY'
import os
from pathlib import Path
p = Path("internal/lower/object.go")
s = p.read_text()
old, new = os.environ["OLD"], os.environ["NEW"]
assert s.count(old) == 1, "mutant line not found once"
p.write_text(s.replace(old, new))
PY
	if go test -count=1 ./internal/oracle/ -run "$run" -v > "$log/$name.log" 2>&1; then
		echo "FAIL mutant $name survived"; verdict=1
	else
		echo "PASS mutant $name red:"; grep -E -- '--- FAIL|got |want ' "$log/$name.log" | cut -c1-300 | head -6
	fi
}
mutant M1 'TestSortOptionalComparator/absent.ts' 'ir.If{Condition: ir.IsUndefined{Value: read}, Then: []ir.Statement{' 'ir.If{Condition: ir.BooleanConstant{Value: false}, Then: []ir.Statement{'
mutant M2 'TestSortOptionalComparator/(present|tosorted).ts' 'if sorting && proven.Flags()' 'if false && sorting && proven.Flags()'
cp "$log/object.go.orig" internal/lower/object.go
[ "$verdict" = 0 ] && echo "VERDICT PASS" || echo "VERDICT FAIL"
exit "$verdict"
