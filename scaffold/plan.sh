#!/usr/bin/env bash
# The merge's own Plan step over this commit, against main as its base. Never landed.
set -u
base="$(git commit-tree "$(git rev-parse HEAD~1^{tree})" -m base)"; head="$(git commit-tree "HEAD^{tree}" -p "$base" -m head)"; git checkout -q --detach "$head"
git diff --name-only "$base" HEAD | head -30
STEWARD_BASE_COMMIT="$base" go tool steward verify --step Plan > "$TMPDIR/plan.log" 2>&1; code=$?
grep -v '^steward-report' "$TMPDIR/plan.log" | grep -v 'not asked' | cut -c1-400 | tail -40; echo "plan exit $code"; exit $code
