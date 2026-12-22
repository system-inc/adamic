#!/usr/bin/env bash
# The settings in build_cache's keys, never landed: tests <package ...>.
set -u
unformatted="$(gofmt -l go/compiler/build_cache)"; [ -z "$unformatted" ] || { echo "SET FAIL gofmt $unformatted"; exit 1; }
go vet ./go/compiler/build_cache/ || { echo "SET FAIL vet"; exit 1; }
go test -count=1 -v "$@" > "$TMPDIR/set.log" 2>&1; code=$?
grep -E '^(--- FAIL|FAIL|ok)|^    --- FAIL|settings_test.go' "$TMPDIR/set.log" | cut -c1-420
[ "$code" = 0 ] && echo SET PASS || { grep -B2 -A14 -E '^--- FAIL' "$TMPDIR/set.log" | cut -c1-260 | head -80; echo SET FAIL; exit 1; }
