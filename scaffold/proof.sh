#!/usr/bin/env bash
# The kit of #8c6fnce, round one: which imports the floor skips because a unit's closure doesn't hold them, and which
# packages key apart in reverse. A scaffold, never landed.
set -u
root="$(pwd -P)"
printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/import_probe/main.go":"%s/scaffold/testdata/import_probe.go.txt","%s/go/command/steward/unit_key/build_floor/floor.go":"%s/scaffold/testdata/floor.go.txt"}}' "$root" "$root" "$root" "$root" > "$TMPDIR/probe.json"
go build -overlay "$TMPDIR/probe.json" -o "$TMPDIR/import_probe" ./go/command/steward/unit_key/cmd/import_probe || { echo "FAIL the probe doesn't build"; exit 1; }
"$TMPDIR/import_probe" || { echo "KIT FAIL"; exit 1; }
echo KIT PASS
