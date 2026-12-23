#!/usr/bin/env bash
# The second audit's dry run: `bash scaffold/proof.sh keys`. It writes the lines this tree's comments make, tests the
# audit and builds the driver, takes the tree back to the traced one under those lines, keys every unit in order and in
# reverse, and reads one made-up trace of two packages for the paths it lists. A scaffold, never landed.
set -u
P=go/command/steward/policy/executors.txt
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
cp scaffold/traced-tree.patch.gz "$TMPDIR/traced.gz"; gzip -dc "$TMPDIR/traced.gz" > "$TMPDIR/traced.patch" || exit 1
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines"; exit 1; }
echo "executors.txt $(sha256sum $P | cut -d' ' -f1), $(grep -c '^reads ' $P) reads lines"; git diff --stat -- $P | cat
unformatted="$(gofmt -l go/command/steward/audit_reads)"; [ -z "$unformatted" ] || { echo "FAIL gofmt $unformatted"; gofmt -d $unformatted | head -40; exit 1; }
go vet ./go/command/steward/audit_reads/... && go test -count=1 ./go/command/steward/audit_reads/ || { echo "FAIL the audit's tests"; exit 1; }
go build -race -o "$TMPDIR/whole-race" ./go/command/steward/audit_reads/cmd/whole || echo "no race build here"
go build -o "$TMPDIR/whole" ./go/command/steward/audit_reads/cmd/whole || { echo "FAIL the driver doesn't build"; exit 1; }
zstd -q scaffold/made-up.trace.txt -o "$TMPDIR/one.trace.zst" && cp "$TMPDIR/one.trace.zst" "$TMPDIR/two.trace.zst" || { echo "FAIL no zstd"; exit 1; }
git apply --index "$TMPDIR/traced.patch" && git add $P && commit "the traced tree with these lines" || { echo "FAIL the traced tree"; exit 1; }
"$TMPDIR/whole" "$(pwd -P)" "$TMPDIR/none" 1 || { echo KIT FAIL; exit 1; }
driver="$TMPDIR/whole"; [ ! -x "$TMPDIR/whole-race" ] || driver="$TMPDIR/whole-race"
"$driver" "$(pwd -P)" "$TMPDIR/answers" 2 "$TMPDIR/one.trace.zst" "$TMPDIR/two.trace.zst" || { echo KIT FAIL; exit 1; }
echo "=== PATHS"; cat "$TMPDIR/answers.paths"
echo "=== ANSWERS"; python3 -I -c 'import json, sys
for line in open(sys.argv[1]):
    said = json.loads(line); print(said["trace"], said.get("error"), said["runs"], said["apart"])' "$TMPDIR/answers"
echo KIT PASS
