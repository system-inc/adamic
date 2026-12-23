#!/usr/bin/env bash
# The merge's own Mutants step over my change, its base rebuilt by taking the change's patch off. Never landed.
set -euo pipefail
export GIT_INDEX_FILE="$TMPDIR/base-index"
git read-tree HEAD
git apply -R --cached scaffold/main.patch
base="$(git commit-tree "$(git write-tree)" -m "main, without the change")"
unset GIT_INDEX_FILE
head="$(git commit-tree "HEAD^{tree}" -p "$base" -m "the change")"
git checkout -q --detach "$head"
git diff --stat "$base" HEAD | tail -1
code=0; STEWARD_BASE_COMMIT="$base" go tool steward verify --step Mutants > "$TMPDIR/step.log" 2>&1 || code=$?
grep -E '^Mutants|finding|^verify ' "$TMPDIR/step.log" | cut -c1-300; echo "steward exit $code"
[ "$code" = 0 ] || { tail -40 "$TMPDIR/step.log" | cut -c1-300; echo STEP FAIL; exit 1; }
echo STEP DONE
