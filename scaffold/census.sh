#!/usr/bin/env bash
# The floor's census at a head with Inputs sites, a scaffold for task #0g4eykb, never landed.
set -u
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL reads_lines"; exit 1; }
git diff --stat
git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null \
  commit -q -am "reads lines regenerated" || true
FLOOR_ROOT=$PWD go test -count=1 -run '^TestScaffoldFloorSites$' -v ./go/command/steward/unit_key/ > "$TMPDIR/floor.log" 2>&1
echo "census exit=$?"
grep -v '^FLOOR' "$TMPDIR/floor.log" | tail -15
grep '^FLOOR' "$TMPDIR/floor.log" | sort -u
go run ./go/command/steward/unit_key/cmd/unit_keys -floor exec > "$TMPDIR/keys.jsonl" 2> "$TMPDIR/keys.err"
echo "unit_keys exit=$?"; tail -3 "$TMPDIR/keys.err"; tail -1 "$TMPDIR/keys.jsonl"
