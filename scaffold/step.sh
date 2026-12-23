#!/usr/bin/env bash
# The merge's own Mutants step over the declarations named, with a stand-in base that lacks them. Never landed.
set -euo pipefail
export GIT_INDEX_FILE="$TMPDIR/base-index"
git read-tree HEAD
for declared in "$@"; do git ls-files --error-unmatch "$declared" > /dev/null; done
git rm -q --cached -- "$@"
base="$(git commit-tree "$(git write-tree)" -m "a stand-in base without the change's declarations")"
unset GIT_INDEX_FILE
head="$(git commit-tree "HEAD^{tree}" -p "$base" -m "the change over its stand-in base")"
git checkout -q --detach "$head"
git diff --name-status "$base" HEAD
code=0; STEWARD_BASE_COMMIT="$base" go tool steward verify --step Mutants > "$TMPDIR/step.log" 2>&1 || code=$?
grep -E '^Mutants:.*(red on|declarations)|^Mutants (Passed|Failed|Skipped|Refused|NotNow)|finding|^verify ' "$TMPDIR/step.log" | cut -c1-300
echo "steward exit $code"
grep -qE '^Mutants Passed' "$TMPDIR/step.log" && [ "$code" = 0 ] || { grep -vE '^steward-report' "$TMPDIR/step.log" | tail -60; echo STEP FAIL; exit 1; }
echo STEP PASS
