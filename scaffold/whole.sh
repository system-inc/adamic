#!/usr/bin/env bash
# The red message's command, run whole over stand-ins. Never landed.
set -u
root="$(pwd -P)"; at=go/command/steward/product_recipes
printf '{"Replace":{"%s/%s/scaffold_whole_test.go":"%s/scaffold/testdata/whole_command.go.txt"}}' "$root" "$at" "$root" > "$TMPDIR/whole.json"
go test -overlay "$TMPDIR/whole.json" -count=1 -v -run '^TestScaffoldTheCommandRunWhole$' "./$at/" > "$TMPDIR/whole.log" 2>&1; code=$?
grep -E '^ *--- |_test.go:[0-9]+:' "$TMPDIR/whole.log" | cut -c1-260
[ "$code" = 0 ] && echo WHOLE PASS || { tail -20 "$TMPDIR/whole.log"; echo WHOLE FAIL; exit 1; }
