#!/usr/bin/env bash
# What a file named in a recipe's Files needs beside it (#c1r6m4h): as it is, named alone, named with a Reads comment, and with the comment's line written. Never landed.
set -u
root="$(pwd -P)"; recipe=go/tests/oracle/record_union_slots_test.go
printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/floor_probe/main.go":"%s/scaffold/testdata/floor_probe.go.txt"}}' "$root" "$root" > "$TMPDIR/o.json"
go build -overlay "$TMPDIR/o.json" -o "$TMPDIR/floor" ./go/command/steward/unit_key/cmd/floor_probe || exit 1
say() {
  git commit -qam "$1" 2>/dev/null; echo "== $1"; "$TMPDIR/floor" > "$TMPDIR/f.txt" 2>&1; grep -E '^(WIDE|FLOOR|OPEN|REFUSED)' "$TMPDIR/f.txt" | cut -c1-230
  go test -count=1 ./go/internal/reads_lines/ ./go/command/steward/product_recipes/ ./go/command/steward/unit_key/build_floor/ > "$TMPDIR/t.txt" 2>&1
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/t.txt"
}
test -f go/command/adamic/README.md || { echo "no such file"; exit 1; }
say "as it is"
sed -i 's|^\t\t\t"go/tests/oracle/testdata/records_union_presence.a",$|&\n\t\t\t"go/command/adamic/README.md",|' $recipe; git diff $recipe | grep '^[+]'
say "named alone"
sed -i 's|^\t// Reads: go/internal/\*$|&\n\t// Reads: go/command/adamic/README.md|' $recipe; git diff $recipe | grep '^[+]'
say "named, with its comment"
go run ./go/internal/reads_lines/cmd/reads_lines -write; git diff --stat -- go/command/steward/policy
say "named, with its comment and the line written"
