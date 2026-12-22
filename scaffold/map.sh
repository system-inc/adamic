#!/usr/bin/env bash
# The kit of the compiler map's measure (#0g4eykb): `bash scaffold/map.sh starts`. Never landed.
set -u
case "${1:-}" in
starts)
  go build -o "$TMPDIR/map_starts" ./go/command/steward/unit_key/cmd/map_starts || { echo "FAIL the probe doesn't build"; exit 1; }
  "$TMPDIR/map_starts" > starts.json || { echo "FAIL the probe"; exit 1; }
  gzip -9 starts.json; ls -l starts.json.gz
  ;;
*) echo "no mode"; exit 2 ;;
esac
echo KIT PASS
