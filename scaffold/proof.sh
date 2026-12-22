#!/usr/bin/env bash
# Proof kit of unit-keys/compiler-join-narrow (#0g4eykb): tests|mutants|cohere. Never landed.
source scaffold/common.sh
K=go/command/steward/unit_key
case "$mode" in
marks)
  go run ./go/internal/reads_lines/cmd/reads_lines -write || failed=1
  echo "=== MARKS BEGIN"; gzip -9c go/command/steward/policy/executors.txt | base64 -w 0; echo; echo "=== MARKS END" ;;
tests)
  formatted go/command/steward go/internal/reads_lines
  step vet go vet ./go/command/steward/... ./go/internal/reads_lines/...
  step tests go test -count=1 ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/compiler_census/
  grep -E "^(ok|FAIL|--- FAIL)" "$TMPDIR/step-tests.log" ;;
mutants)
  python3 -I -c 'import sys
for d in sys.argv[1:]:
  for l in open(d):
    c=[x.strip().strip("`") for x in l.strip().strip("|").split("|")]
    if len(c)==5 and c[2].endswith(".patch"): print(c[2],c[3],c[4].split()[-1])' $K/guard_only.mutants.md $K/names.mutants.md > "$TMPDIR/rows"
  [ "$(wc -l < "$TMPDIR/rows")" -eq 13 ] || { echo "FAIL rows $(wc -l < "$TMPDIR/rows")"; failed=1; }
  while read -r patch name package; do
    git apply "$patch" || { echo "FAIL $patch doesn't apply"; failed=1; continue; }
    if go test -count=1 -run "^$name\$" "$package" > "$TMPDIR/m.log" 2>&1; then echo "FAIL $(basename $patch) survived"; failed=1
    elif grep -q -- "--- FAIL: $name (" "$TMPDIR/m.log"; then echo "PASS $(basename $patch) red on $name"; grep "_test.go:" "$TMPDIR/m.log" | head -2 | cut -c1-220
    else echo "FAIL $(basename $patch) some other way"; tail -12 "$TMPDIR/m.log"; failed=1; fi
    git apply -R "$patch" || failed=1
  done < "$TMPDIR/rows" ;;
cohere) cohere_zero ;;
esac
ending
