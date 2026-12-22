#!/usr/bin/env bash
# The kit of #wpfk7e4: `bash scaffold/proof.sh marks` prints executors.txt as the tree's comments make it, and `bash
# scaffold/proof.sh edits <rows>`, where rows is the base64 of a gzip of `package<TAB>kind<TAB>path` lines, makes each
# read's edit over those lines and says whether the package's key moves. A scaffold, never landed.
set -u
failed=0
P=go/command/steward/policy/executors.txt
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the marks"; exit 1; }
echo "executors.txt $(sha256sum $P | cut -d' ' -f1)"
git diff -- $P
git diff --quiet -- $P || git -c user.name=proof -c user.email=proof@example.invalid -c core.hooksPath=/dev/null commit -q -am "the marks"
case "${1:-}" in
marks)
  unformatted="$(gofmt -l go/compiler/native go/tests/oracle go/internal/host_configuration go/progress/meter)"
  [ -z "$unformatted" ] || { echo "FAIL gofmt $unformatted"; failed=1; }
  echo "=== MARKS BEGIN"; gzip -9c $P | base64 -w 0; echo; echo "=== MARKS END"
  ;;
edits)
  root="$(pwd -P)"
  printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/edit_probe/main.go":"%s/scaffold/testdata/edit_probe.go.txt"}}' \
    "$root" "$root" > "$TMPDIR/edit-overlay.json"
  go build -overlay "$TMPDIR/edit-overlay.json" -o "$TMPDIR/edit_probe" ./go/command/steward/unit_key/cmd/edit_probe || { echo "FAIL the probe doesn't build"; exit 1; }
  printf '%s' "$2" | base64 -d | gzip -d > "$TMPDIR/rows.tsv" || { echo "FAIL the rows don't unpack"; exit 1; }
  "$TMPDIR/edit_probe" < "$TMPDIR/rows.tsv" || { echo "FAIL the probe exits $?"; failed=1; }
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
