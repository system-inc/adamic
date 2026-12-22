#!/usr/bin/env bash
# The kit of #wpfk7e4: `bash scaffold/proof.sh edits <rows>`, where rows is the base64 of a gzip of `package<TAB>kind<TAB>
# path` lines: makes each read's edit and says whether the package's key moves. A scaffold, never landed.
set -u
failed=0
case "${1:-}" in
edits)
  root="$(pwd -P)"
  printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/edit_probe/main.go":"%s/scaffold/testdata/edit_probe.go.txt"}}' \
    "$root" "$root" > "$TMPDIR/edit-overlay.json"
  go build -overlay "$TMPDIR/edit-overlay.json" -o "$TMPDIR/edit_probe" ./go/command/steward/unit_key/cmd/edit_probe || { echo "FAIL the probe doesn't build"; exit 1; }
  printf '%s' "$2" | base64 -d | gzip -d > "$TMPDIR/rows.tsv" || { echo "FAIL the rows don't unpack"; exit 1; }
  git status --porcelain | head -5
  "$TMPDIR/edit_probe" < "$TMPDIR/rows.tsv" || { echo "FAIL the probe exits $?"; failed=1; }
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
