#!/usr/bin/env bash
# Proof kit of unit-keys/names-hold-what-is-there (#0g4eykb): `bash scaffold/proof.sh tests|mutants|keys|cohere`. Never landed.
source scaffold/common.sh
K=go/command/steward/unit_key; A=go/command/steward/audit_reads
case "$mode" in
tests)
  formatted $K $A
  step vet go vet ./go/command/steward/...
  step new-tests go test -count=1 -v -run 'TestAPathsLineHoldsASubmodule|TestAReadsOf|TestAnAuditHolds|TestAKeyHashes|TestAUnitKeysSets' ./$K/ ./$A/
  grep -E "^--- |^ok" "$TMPDIR/step-new-tests.log"
  step tests go test -count=1 ./go/command/steward/...
  grep -E "^(ok|FAIL)" "$TMPDIR/step-tests.log" ;;
mutants)
  python3 -I - $K/names.mutants.md > "$TMPDIR/rows" <<'PY'
import sys
for line in open(sys.argv[1]):
    c=[x.strip().strip("`") for x in line.strip().strip("|").split("|")]
    if len(c)==5 and c[2].endswith(".patch"): print(c[2],c[3],c[4].split()[-1])
PY
  [ "$(wc -l < "$TMPDIR/rows")" -eq 4 ] || { echo "FAIL rows"; failed=1; }
  while read -r patch name package; do
    git apply "$patch" || { echo "FAIL $patch doesn't apply"; failed=1; continue; }
    if go test -count=1 -run "^$name\$" "$package" > "$TMPDIR/m.log" 2>&1; then echo "FAIL $(basename $patch) survived"; failed=1
    elif grep -q -- "--- FAIL: $name (" "$TMPDIR/m.log"; then echo "PASS $(basename $patch) red on $name"; grep "_test.go:" "$TMPDIR/m.log" | head -3 | cut -c1-260
    else echo "FAIL $(basename $patch) some other way"; tail -20 "$TMPDIR/m.log"; failed=1; fi
    git apply -R "$patch" || { echo "FAIL $patch stays"; failed=1; }
  done < "$TMPDIR/rows" ;;
keys)
  # The old code with the new scheme, so a key that differs differs by what it holds.
  python3 -I -c 'import json,os
r=os.path.realpath("."); o=os.path.join(r,"scaffold/old"); print(json.dumps({"Replace":{os.path.join(r,os.path.relpath(os.path.join(d,f),o)[:-4]):os.path.join(d,f) for d,_,fs in os.walk(o) for f in fs}}))' > "$TMPDIR/old.json"
  step build-new go build -o "$TMPDIR/k-new" ./$K/cmd/unit_keys
  step build-old go build -overlay "$TMPDIR/old.json" -o "$TMPDIR/k-old" ./$K/cmd/unit_keys
  for side in new old; do "$TMPDIR/k-$side" -floor none > "$TMPDIR/$side.jsonl" 2> "$TMPDIR/$side.err" || { echo "FAIL $side"; tail -5 "$TMPDIR/$side.err"; failed=1; }; echo "$side: $(tail -1 "$TMPDIR/$side.jsonl")"; done
  step compare python3 -I scaffold/compare.py.txt "$TMPDIR/old.jsonl" "$TMPDIR/new.jsonl"; cat "$TMPDIR/step-compare.log" ;;
cohere) cohere_zero ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
