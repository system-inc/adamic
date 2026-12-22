#!/usr/bin/env bash
# The kit of #wpfk7e4: `bash scaffold/proof.sh edits <head|base> <rows>`, where rows is the base64 of a gzip of
# `package<TAB>kind<TAB>path` lines, makes each read's edit and says whether the package's key moves, over the lines
# this head's comments make or over executors.txt as committed; and `bash scaffold/proof.sh order` says which packages
# key apart alone and beside the others. A scaffold, never landed.
set -u
failed=0
root="$(pwd -P)"
built() {
  printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/%s/main.go":"%s/scaffold/testdata/%s.go.txt"}}' "$root" "$1" "$root" "$1" > "$TMPDIR/$1.json"
  go build -overlay "$TMPDIR/$1.json" -o "$TMPDIR/$1" "./go/command/steward/unit_key/cmd/$1" || { echo "FAIL $1 doesn't build"; exit 1; }
}
case "${1:-}" in
edits)
  if [ "$2" = head ]; then
    go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the marks"; exit 1; }
    git diff --quiet || git -c user.name=proof -c user.email=proof@example.invalid -c core.hooksPath=/dev/null commit -q -am "the marks"
  fi
  built edit_probe
  printf '%s' "$3" | base64 -d | gzip -d > "$TMPDIR/rows.tsv" || { echo "FAIL the rows don't unpack"; exit 1; }
  "$TMPDIR/edit_probe" < "$TMPDIR/rows.tsv" || { echo "FAIL the probe exits $?"; failed=1; }
  ;;
order)
  built order_probe
  "$TMPDIR/order_probe" || { echo "FAIL the probe exits $?"; failed=1; }
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
