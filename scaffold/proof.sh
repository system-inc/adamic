#!/usr/bin/env bash
# Measure of unit-keys/compiler-join-narrow (#0g4eykb). Never landed.
source scaffold/common.sh
K=go/command/steward/unit_key; P=go/command/steward/policy/executors.txt
case "$mode" in
tests)
  formatted go/command/steward go/internal/reads_lines
  step vet go vet ./go/command/steward/... ./go/internal/reads_lines/...
  go run ./go/internal/reads_lines/cmd/reads_lines -write || failed=1
  step tests go test -count=1 ./go/command/steward/... ./go/internal/reads_lines/...
  grep -E "^(ok|FAIL|---)" "$TMPDIR/step-tests.log" ;;
measure)
  mkdir -p $K/cmd/holds && cp scaffold/holds.go.txt $K/cmd/holds/main.go && go build -o "$TMPDIR/holds" ./$K/cmd/holds || { echo FAIL build; exit 1; }
  rm $K/cmd/holds/main.go
  go run ./go/internal/reads_lines/cmd/reads_lines -write || exit 1
  echo "guard-only lines: $(grep -c '^guard-only' $P) of $(grep -c '^reads' $P)"
  cp $P "$TMPDIR/new.txt"; grep -v '^guard-only' $P > "$TMPDIR/old.txt"
  grep -vE '^(reads|guard-only) go/(compiler/lower|compiler/native|tests/oracle) go/(compiler|internal)/\*$' $P > "$TMPDIR/narrow.txt"
  for side in old new narrow; do cp "$TMPDIR/$side.txt" $P; git add -A go; commit "$side" || true; "$TMPDIR/holds" > "$TMPDIR/$side.jsonl" || { echo "FAIL holds $side"; tail -2 "$TMPDIR/$side.jsonl" | cut -c1-300; failed=1; }; done
  cp "$TMPDIR/new.txt" $P; git add -A go; commit "no-settled" || true; MEASURE_NO_SETTLED=1 "$TMPDIR/holds" > "$TMPDIR/ns.jsonl" || failed=1
  python3 -I scaffold/replay.py.txt today "$TMPDIR/old.jsonl" "$TMPDIR/old.txt" narrowed "$TMPDIR/new.jsonl" "$TMPDIR/new.txt" with-products "$TMPDIR/narrow.jsonl" "$TMPDIR/narrow.txt" no-settled "$TMPDIR/ns.jsonl" "$TMPDIR/new.txt" || failed=1 ;;
esac
ending
