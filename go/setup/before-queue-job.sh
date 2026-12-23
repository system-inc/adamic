#!/usr/bin/env bash
# Runs every step a merge runs before its tests over one commit, in a Loom job. CLAUDE.md's "How a change reaches main"
# has the lines that ask for it. A box lays a commit without its history, so probe/ comes beside it: change.patch, the
# commit's difference from where it left main, and base-tree and head-tree, the two trees' ids. The patch comes back off
# to make the base, and no step runs unless both trees are those.

# tree_of prints HEAD's tree without probe/, and with the change taken back off when it's told to.
tree_of() {
	local index
	index=$(mktemp -u "$TMPDIR/index.XXXXXX") || return 1
	GIT_INDEX_FILE="$index" git read-tree HEAD || return 1
	GIT_INDEX_FILE="$index" git rm -r -q --cached probe || return 1
	[ "$1" = head ] || GIT_INDEX_FILE="$index" git apply --cached -R --whitespace=nowarn probe/change.patch || return 1
	GIT_INDEX_FILE="$index" git write-tree
}
for side in base head; do
	tree=$(tree_of "$side")
	if [ "$tree" != "$(cat "probe/$side-tree")" ]; then
		echo "before-queue: the $side made here is '$tree', and it has to be $(cat "probe/$side-tree")"
		exit 3
	fi
done
as=(-c user.name=before-queue -c user.email=before-queue@localhost)
base=$(git "${as[@]}" commit-tree "$(cat probe/base-tree)" -m base) || exit 3
change=$(git "${as[@]}" commit-tree "$(cat probe/head-tree)" -p "$base" -m change) || exit 3
git checkout -q --detach "$change" || exit 3

export GOFLAGS="-buildvcs=false -trimpath"
# Every step of a merge but FirstParent, which judges the merge commit itself, Box, which judges the machine, and Tests.
steps=(Plan Renames Records Build Generated GoGenerate Vet DarwinVet Darwin CohereCheck Catalog CatalogApply ACheck
	Workers Mutants AdmissionDelta Adaptation)
named=()
for step in "${steps[@]}"; do named+=(--step "$step"); done
STEWARD_BASE_COMMIT="$base" go tool steward verify "${named[@]}" > "$TMPDIR/steps" 2>&1
code=$?
grep -E '^[A-Za-z]+ (Passed|Failed|Refused|Replayed|NotNow|Skipped)|^verify ' "$TMPDIR/steps" | grep -v 'not asked$' | cut -c1-240
if [ "$code" != 0 ]; then
	echo "== why"
	# The step's own lines say how many findings it has. Which ones is only in its report, whose lines are encoded.
	python3 -I - "$TMPDIR/steps" <<'REPORT'
import base64
import json
import re
import sys

parts = {}
for line in open(sys.argv[1], encoding='utf-8', errors='replace'):
    match = re.match(r'steward-report: (\S+) (\d+)/(\d+) (\S+)$', line)
    if match:
        parts.setdefault(match[1], {})[int(match[2])] = match[4]
for pieces in parts.values():
    said = json.loads(base64.b64decode(''.join(pieces[number] for number in sorted(pieces))))
    if said['type'] in ('Finding', 'Failure'):
        place = ':'.join(str(said[name]) for name in ('file', 'line') if said.get(name))
        print(said['type'], said.get('step', ''), said.get('rule', ''), place, said.get('message', ''))
REPORT
	echo "== its last lines"
	grep -v '^steward-report' "$TMPDIR/steps" | tail -60 | cut -c1-400
fi
# No step holds that every start in a test is one the build floor can read. A merge's Tests do, half an hour in, and any
# test that starts a program can break it, so it's asked here too. It needs no product.
if go test -count=1 -v ./go/command/steward/unit_key/wide_packages/ > "$TMPDIR/wide-packages" 2>&1; then
	echo "wide_packages Passed, no package runs again on every change"
else
	code=1
	echo "wide_packages Failed"
	echo "== why"
	grep -vE '^=== ' "$TMPDIR/wide-packages" | tail -60 | cut -c1-600
fi
echo "before-queue: exit $code"
exit "$code"
