#!/usr/bin/env bash
# How long one recipe's own products take, read by the labelled kit (#c1r6m4h). A scaffold, never landed.
set -uo pipefail
root="$(pwd -P)"
stop() { echo "TIME FAIL: $1"; exit 1; }
id -un; env | cut -d= -f1 | sort | tr '\n' ' '; echo
env | grep -oE '[Jj]-[a-z0-9]{7}' | sort | uniq -c
began=$(date +%s); lap() { echo "LAP $1 $(( $(date +%s) - began )) s"; began=$(date +%s); }
export SETTLE_TREE="$root" SETTLE_OVERLAY="$TMPDIR/overlay/label-overlay.json"
mkdir -p "$TMPDIR/overlay"
cat > "$TMPDIR/exec.sh" <<'SH'
binary=$1; shift
exec "$binary" "-test.testlogfile=$SETTLE_LOGS/$(echo "${PWD#"$SETTLE_TREE"/}" | tr / +)-$$.txt" "$@"
SH
python3 -I scaffold/label_overlay.py "$(go env GOROOT)" "$TMPDIR/overlay" || stop "the overlay"
source go/setup/sandboxed-job.sh || stop "sandboxed-job.sh"
sandboxed_typescript_source || stop "the TypeScript source"
sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null || stop "npm"
sandboxed_gate_inputs || stop "the gate's inputs"
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
git ls-files > "$TMPDIR/tracked.txt"
lap setup
recipe() { # name, controls (or none), package, tests...
  local name=$1 controls=$2 package=$3; shift 3
  export SETTLE_LOGS="$TMPDIR/logs-$name"; mkdir -p "$SETTLE_LOGS" "$TMPDIR/found-$name"
  python3 -I - "$package" "$@" > "$TMPDIR/plan-$name" <<'PY' || stop "the plan"
import json, sys
waits = json.load(open('go/command/steward/policy/product-order.json'))['waits']
def level(test):
    return 1 + max([level(each) for each in waits.get(test, [])], default=-1)
wanted, seen = [sys.argv[1] + ' ' + each for each in sys.argv[2:]], set()
while wanted:
    test = wanted.pop()
    if test not in seen:
        seen.add(test); wanted += waits.get(test, [])
rows = {}
for test in seen:
    rows.setdefault((level(test), test.split()[0]), []).append(test.split()[1])
for (wave, package), tests in sorted(rows.items()):
    print(package, '^(%s)$' % '|'.join(sorted(tests)))
PY
  while read -r each expression; do
    go test -overlay "$SETTLE_OVERLAY" -exec "bash $TMPDIR/exec.sh" -count=1 -timeout 0 -run "$expression" "./$each/" > "$TMPDIR/out" 2>&1 < /dev/null || { tail -20 "$TMPDIR/out"; stop "$name's $each"; }
    echo "  $(tail -1 "$TMPDIR/out") $(echo "$expression" | tr '|' '\n' | wc -l) tests"
  done < "$TMPDIR/plan-$name"
  python3 -I scaffold/reads.py "$SETTLE_LOGS" "$root" "$TMPDIR/tracked.txt" "$TMPDIR/found-$name" Declared "$controls" | grep -E 'builds of|^UNDECL|^control'
  lap "$name"
}
recipe record record-union-slots go/tests/oracle TestProduct_RecordUnionSlots
recipe flow 'flow corpus lowering' go/internal/flow $(seq -f 'TestProduct_FlowCorpusRemainder_%03g' 0 31)
recipe one-gcc none go/compiler/native "$(grep -ohE 'func TestProduct_[Gg][Cc][Cc][A-Za-z0-9_]*' go/compiler/native/*_test.go | head -1 | cut -d' ' -f2)"
recipe all-gcc none go/compiler/native $(grep -ohE 'func TestProduct_[Gg][Cc][Cc][A-Za-z0-9_]*' go/compiler/native/*_test.go | cut -d' ' -f2)
echo TIME PASS
