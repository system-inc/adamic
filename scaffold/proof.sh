#!/usr/bin/env bash
# The second audit's dry run: `bash scaffold/proof.sh keys`. It writes the lines this tree's comments make, builds the
# driver, takes the tree back to the traced one under those lines, and keys every unit in order and in reverse, reading
# no trace. A scaffold, never landed.
set -u
P=go/command/steward/policy/executors.txt
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
cp scaffold/traced-tree.patch.gz "$TMPDIR/traced.gz"; gzip -dc "$TMPDIR/traced.gz" > "$TMPDIR/traced.patch" || exit 1
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines"; exit 1; }
echo "executors.txt $(sha256sum $P | cut -d' ' -f1), $(grep -c '^reads ' $P) reads lines"; git diff --stat -- $P | cat
echo "=== LINES BEGIN"; gzip -9c $P | base64 -w 0; echo; echo "=== LINES END"
go vet ./go/command/steward/audit_reads/cmd/whole && go build -o "$TMPDIR/whole" ./go/command/steward/audit_reads/cmd/whole || { echo "FAIL the driver doesn't build"; exit 1; }
git apply --index "$TMPDIR/traced.patch" && git add $P && commit "the traced tree with these lines" || { echo "FAIL the traced tree"; exit 1; }
"$TMPDIR/whole" "$(pwd -P)" "$TMPDIR/none" 1 && echo KIT PASS || { echo KIT FAIL; exit 1; }
