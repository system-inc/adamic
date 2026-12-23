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

. go/setup/steps-before-tests.sh || exit 3
steps_before_tests "$base" Short
code=$?
echo "before-queue: exit $code"
exit "$code"
