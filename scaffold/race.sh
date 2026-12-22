#!/usr/bin/env bash
# child_guard under the race detector: `bash scaffold/race.sh`, this tree's version whole, twenty times, then main's
# c6c29916, laid by undoing the change, with the detector's own words for the first race. Never landed.
set -u
failed=0
G=go/tests/helpers/child_guard; L=go/progress/lane
unformatted="$(gofmt -l $G $L)"; [ -z "$unformatted" ] && echo "PASS gofmt" || { echo "FAIL gofmt $unformatted"; failed=1; }
go vet ./$G/ ./$L/ && echo "PASS vet" || failed=1
go test -count=1 -v ./$G/ > "$TMPDIR/once.log" 2>&1 || failed=1
echo "once: $(grep -c '^--- PASS' "$TMPDIR/once.log") passed, $(grep -c '^--- FAIL' "$TMPDIR/once.log") failed"
go test -race -count=20 -v ./$G/ > "$TMPDIR/new.log" 2>&1; code=$?
echo "this version, every test, raced 20 times: exit $code, $(grep -c '^--- PASS' "$TMPDIR/new.log") passed, $(grep -c '^--- FAIL' "$TMPDIR/new.log") failed, $(grep -c 'WARNING: DATA RACE' "$TMPDIR/new.log") races"
[ "$code" = 0 ] || failed=1
cp scaffold/change.patch.txt "$TMPDIR/change.patch"
git apply -R "$TMPDIR/change.patch" 2> /dev/null || { echo "FAIL the change doesn't come off"; exit 1; }
git diff --quiet c6c29916a69 -- $G 2> /dev/null && echo "the tree now holds main's child_guard"
go test -race -count=20 -v ./$G/ > "$TMPDIR/main.log" 2>&1; code=$?
echo "main's version, every test, raced 20 times: exit $code, $(grep -c '^--- FAIL' "$TMPDIR/main.log") failed, $(grep -c 'WARNING: DATA RACE' "$TMPDIR/main.log") races"
echo "tests the races start in:"; grep -oE 'child_guard\.Test[A-Za-z0-9]+' "$TMPDIR/main.log" | sort | uniq -c
echo "=== the first race"; awk '/WARNING: DATA RACE/{on=1} on{print} /^Goroutine/{exit}' "$TMPDIR/main.log" | head -40
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
