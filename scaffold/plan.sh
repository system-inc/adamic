#!/usr/bin/env bash
# How cohere writes the list, then the merge's own Plan step over this change against a base without it. Never landed.
set -u
(cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || exit 1
[ "$1" = rule ] || { cp steward/Verify.jsonc "$TMPDIR/list"; env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --cache-directory "$TMPDIR/cc" steward/Verify.jsonc > "$TMPDIR/fix.log" 2>&1; diff "$TMPDIR/list" steward/Verify.jsonc | head -20; cp "$TMPDIR/list" steward/Verify.jsonc; }
git status --short | head -5
export GIT_INDEX_FILE="$TMPDIR/base-index"; git read-tree HEAD; git rm -rq --cached scaffold; whole="$(git write-tree)"; git apply -R --cached "scaffold/$1.patch" || exit 1; tree="$(git write-tree)"; unset GIT_INDEX_FILE
base="$(git commit-tree "$tree" -m base)"; head="$(git commit-tree "$whole" -p "$base" -m head)"; git checkout -q --detach "$head"; git diff --name-only "$base" HEAD
STEWARD_BASE_COMMIT="$base" go tool steward verify --step Plan > "$TMPDIR/plan.log" 2>&1; code=$?
echo "=== plan exit $code"; grep -v '^steward-report' "$TMPDIR/plan.log" | grep -v 'not asked' | cut -c1-400 | tail -25
exit $code
