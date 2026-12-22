#!/usr/bin/env bash
# Proof kit of unit-keys/compiler-join-narrow-5 (#0g4eykb): marks|tests|mutants|cohere|measure. Runs in Loom jobs alone,
# never landed.
source scaffold/common.sh
K=go/command/steward/unit_key
P=go/command/steward/policy/executors.txt
# Every mode runs over the marks as generated from the tree's comments, and says the file's sum, which the head's must equal.
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the marks"; exit 1; }
echo "executors.txt $(sha256sum $P | cut -d' ' -f1)"
git add go && { git diff --cached --quiet || commit "the marks"; }
case "$mode" in
marks)
  echo "=== MARKS BEGIN"; gzip -9c $P | base64 -w 0; echo; echo "=== MARKS END" ;;
tests)
  formatted go/command/steward go/internal/reads_lines
  step vet go vet ./go/command/steward/... ./go/internal/reads_lines/...
  step tests go test -count=1 ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/compiler_census/ ./go/command/adamic_gate/parallel_census/
  grep -E "^(ok|FAIL|--- FAIL)" "$TMPDIR/step-tests.log" ;;
mutants)
  python3 -I -c 'import sys
for d in sys.argv[1:]:
  for l in open(d):
    c=[x.strip().strip("`") for x in l.strip().strip("|").split("|")]
    if len(c)==5 and c[2].endswith(".patch"): print(c[2],c[3],c[4].split()[-1])' $K/guard_only.mutants.md $K/names.mutants.md > "$TMPDIR/rows"
  [ "$(wc -l < "$TMPDIR/rows")" -eq 18 ] || { echo "FAIL rows $(wc -l < "$TMPDIR/rows")"; failed=1; }
  while read -r patch name package; do
    go test -count=1 -run "^$name\$" "$package" > "$TMPDIR/clean.log" 2>&1 && grep -qv "no tests to run" "$TMPDIR/clean.log" || { echo "FAIL $name isn't green on the clean tree"; tail -8 "$TMPDIR/clean.log"; failed=1; continue; }
    git apply "$patch" || { echo "FAIL $patch doesn't apply"; failed=1; continue; }
    if go test -count=1 -run "^$name\$" "$package" > "$TMPDIR/m.log" 2>&1; then echo "FAIL $(basename $patch) survived"; failed=1
    elif grep -q -- "--- FAIL: $name (" "$TMPDIR/m.log"; then echo "PASS $(basename $patch) red on $name"
    else echo "FAIL $(basename $patch) some other way"; tail -12 "$TMPDIR/m.log"; failed=1; fi
    git apply -R "$patch" || failed=1
  done < "$TMPDIR/rows" ;;
cohere) cohere_zero ;;
measure)
  mkdir -p $K/cmd/holds && cp scaffold/holds.go.txt $K/cmd/holds/main.go && go build -o "$TMPDIR/holds" ./$K/cmd/holds || { echo "FAIL build"; exit 1; }
  rm $K/cmd/holds/main.go
  cp $P "$TMPDIR/new.txt"; grep -v '^guard-only' $P > "$TMPDIR/old.txt"
  for side in old new; do
    cp "$TMPDIR/$side.txt" $P; git add -A go; git diff --cached --quiet || commit "$side"
    "$TMPDIR/holds" > "$TMPDIR/$side.jsonl" || { echo "FAIL holds $side"; failed=1; }
  done
  python3 -I scaffold/replay.py.txt before "$TMPDIR/old.jsonl" "$TMPDIR/old.txt" narrowed "$TMPDIR/new.jsonl" "$TMPDIR/new.txt" > "$TMPDIR/replay.txt" || failed=1
  cat "$TMPDIR/replay.txt"
  [ "$(grep -c "123 units, 0 wide or refused" "$TMPDIR/replay.txt")" = 2 ] || { echo "FAIL a unit is wide or refused"; failed=1; } ;;
table)
  mkdir -p $K/cmd/holds && cp scaffold/holds.go.txt $K/cmd/holds/main.go && go build -o "$TMPDIR/holds" ./$K/cmd/holds || { echo "FAIL build"; exit 1; }
  rm $K/cmd/holds/main.go
  cp $P "$TMPDIR/new.txt"; grep -v '^guard-only' $P > "$TMPDIR/old.txt"
  for side in old new; do
    cp "$TMPDIR/$side.txt" $P; git add -A go; git diff --cached --quiet || commit "$side"
    "$TMPDIR/holds" > "$TMPDIR/$side.jsonl" || { echo "FAIL holds $side"; failed=1; }
  done
  python3 -I scaffold/table.py.txt "$TMPDIR/old.jsonl" "$TMPDIR/new.jsonl" "$TMPDIR/new.txt" || failed=1 ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
