#!/usr/bin/env bash
# Round one of #0xqpb1v: `bash scaffold/proof.sh <mode>`, mode opens (every open call of the inventoried compilers, by a
# syntax rule and by type-checked truth) or keys (what keying the tree costs today). A scaffold, never landed.
set -u
failed=0
case "${1:-opens}" in
opens)
  cp scaffold/testdata/opens_probe.go.txt "$TMPDIR/opens_probe.go"
  go build -o "$TMPDIR/opens_probe" "$TMPDIR/opens_probe.go" || { echo "FAIL the probe doesn't build"; exit 1; }
  "$TMPDIR/opens_probe" || { echo "FAIL the probe exits $?"; failed=1; }
  ;;
keys)
  go build -o "$TMPDIR/unit_keys" ./go/command/steward/unit_key/cmd/unit_keys || { echo "FAIL unit_keys doesn't build"; exit 1; }
  for run in 1 2 3; do
    begun=$(date +%s%N)
    "$TMPDIR/unit_keys" -floor none > "$TMPDIR/keys-$run.txt" || { echo "FAIL unit_keys exits $?"; failed=1; }
    echo "KEYS run $run: $(( ($(date +%s%N) - begun) / 1000000 )) ms, $(tail -1 "$TMPDIR/keys-$run.txt")"
  done
  cmp "$TMPDIR/keys-2.txt" "$TMPDIR/keys-3.txt" || { echo "FAIL two runs key apart"; failed=1; }
  grep -q '"wide":0,"refused":0' "$TMPDIR/keys-3.txt" || { echo "FAIL the tree isn't wide 0, refused 0"; failed=1; }
  ;;
*)
  echo "no mode $1"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
