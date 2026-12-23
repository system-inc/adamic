#!/usr/bin/env bash
# Runs the steps a merge runs before its tests, over one pushed commit, in a Loom job: before-queue.sh <commit> <task>.
# They take about five minutes, and a merge that fails one has held a merge machine and everything queued behind it.
#
# A job's box lays a commit without its history, so the change goes along as a patch, taken from where the commit left
# main. The job takes it back off to make the base, and holds both trees to main's and the commit's own before a step
# runs. The files go beside the commit in probe/, which the job takes out again, since a change can be larger than a
# command may be.
set -euo pipefail

if [ $# -ne 2 ]; then
	echo "usage: bash go/setup/before-queue.sh <commit> <AhraOS task id>" >&2
	exit 2
fi
root=$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)
git -C "$root" fetch -q origin main
commit=$(git -C "$root" rev-parse --verify "$1^{commit}")
base=$(git -C "$root" merge-base "$commit" origin/main)
if [ "$commit" = "$base" ]; then
	echo "before-queue: $commit is on main already" >&2
	exit 2
fi

probe=$(mktemp -d "${TMPDIR:-/tmp}/before-queue.XXXXXX")
trap 'rm -f "${probe:?}/change.patch" "${probe:?}/base-tree" "${probe:?}/head-tree" "${probe:?}/run.sh"; rmdir "${probe:?}"' EXIT
git -C "$root" diff --binary --full-index "$base" "$commit" > "$probe/change.patch"
git -C "$root" rev-parse "$base^{tree}" > "$probe/base-tree"
git -C "$root" rev-parse "$commit^{tree}" > "$probe/head-tree"
cat > "$probe/run.sh" <<'JOB'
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
steps=(Plan Renames Records Build Generated GoGenerate Vet DarwinVet CohereCheck ACheck Catalog Workers Mutants
	AdmissionDelta Adaptation)
named=()
for step in "${steps[@]}"; do named+=(--step "$step"); done
STEWARD_BASE_COMMIT="$base" go tool steward verify "${named[@]}" > "$TMPDIR/steps" 2>&1
code=$?
grep -E '^[A-Za-z]+ (Passed|Failed|Refused|Replayed|NotNow|Skipped)|^verify ' "$TMPDIR/steps" | grep -v 'not asked$' | cut -c1-240
if [ "$code" != 0 ]; then
	echo "== why"
	grep -v '^steward-report' "$TMPDIR/steps" | tail -60 | cut -c1-400
fi
echo "before-queue: exit $code"
exit "$code"
JOB

title="A merge's steps before its tests, over ${commit:0:12}"
ahra loom job 'source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_repositories && bash probe/run.sh' \
	--kind proof --task "$2" --title "$title" --at "adamic@$commit" --probe "$probe" --size F16 --ceiling 45m
