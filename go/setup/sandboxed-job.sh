# go/setup/sandboxed-job.sh: the preamble a sandboxed proof sources on a rented machine, right after the image's own
# environment, so each gap the sandboxed road shows is one small landing here rather than a line every mind relearns
# (Loom's suggestion, taken by Adamic, #t2fbrq3):
#
#   source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && <command>
#
# Sourced, never run: it changes only the caller's environment, never its shell options, and returns nonzero on any
# step that fails, so the `&&` stops the job before its command. One step exits instead: sandboxed_repositories on a
# tree the runner's lay didn't lay is the box's gap, and ends the job with 3 however the caller chained it. A rented
# machine runs the job in a laid tree with no .git, an empty HOME at /tmp/home and a read-only /opt/adamic-block, so:
#   - TMPDIR is made, since the job's tools write there first. Where the runner names a scratch it is the scratch's
#     own tmp, made 0700 and the job's, so every temporary directory a job makes lands on the scratch's disk, never a
#     house box's 16 GB /tmp held in memory: go/compiler/native's adamic-build-*, adamic-units-* and
#     adamic-runtime-headers-* filled Lunatic's while its 73 GB scratch sat nearly empty (J-54dascs; Adamic Loom's road
#     on #7k79mkn). A path that doesn't read, isn't the job's or resolves inside the tree keeps the caller's TMPDIR and
#     says so on stderr. It is set outright, never built from TMPDIR, so a job that sources this twice gets one value.
#     SANDBOXED_JOB_TMPDIR names another directory in its place, for a caller that removes it when its command ends, as
#     verify's Mutants step does a row's.
#     XDG_CACHE_HOME goes there too unless the caller set it, since the job's HOME is /tmp/home and Go's build cache
#     defaults under it (J-t31ak6z);
#   - the build cache (ADAMIC_BUILD_CACHE_DIR) and the TypeScript copy live outside the tree, in LOOM_JOB_SCRATCH where
#     the runner names one (the job's own directory on the tree's data disk) and in TMPDIR where it doesn't: a walker
#     that reads every file under $PWD never meets the kit's own files (go/internal/acheck read the cache's runtime.a as
#     programs, CLI's J-0pmqbfg; Adamic's rule on #qee4r6g), and go/compiler/native's debug products refuse the home cache
#     (Apple's J-7me59b7 and J-8xkd55x);
#   - Go's work directory goes there too where the runner names a scratch (GOTMPDIR): go makes it under GOTMPDIR, else
#     TMPDIR, and a house box's TMPDIR is a 16 GB /tmp held in memory, which a port's Go oracle builds filled while
#     the scratch sat empty (J-3y63xbt, J-ramwydp; #7k79mkn). Where the runner names none, GOTMPDIR
#     stays the caller's;
#   - npm's logs go under it, since /opt/adamic-block/npmcache/_logs is read-only (WebAssembly);
#   - sandboxed_git gives the job a one-commit git of the tree as laid, for a mutant script that restores a file with
#     `git show HEAD:<file>` or reads `git status`. It costs about 27 s over adamic's tree (Loom's J-a5zgp8d), so only a
#     script that needs it calls it. HEAD has no history, no parent and no remote, so a job that reads `git log` or a
#     remote still wants a house box. A tree the runner laid with a .git keeps it. A submodule's own repository, one
#     commit deep at its pin, is sandboxed_repositories', which says a tree with no runner's manifest (.tracked) is the
#     box's gap, a keeper's worktree, and exits 3.
#   - GOMODCACHE is the node's laid cache when loom-node's cache proxy laid this very commit whole, and the image's
#     otherwise (#nodecache). The proxy's word is a lay file it writes only once every module the commit names is in
#     its cache. The node's cache is taken only when that file names this repository and commit, names the cache at
#     its one path, and lists the tree's go.sum and go.work.sum files exactly as laid here, each with the same sha256.
#     Anything else, a failed read included, keeps the image's cache, and one line on stderr says which and why.
#     GOPROXY, GOSUMDB and GOFLAGS stay the image's either way.
#   - cohere_typescript_path, from go/setup/cohere-typescript-path.sh beside this file, prints where cohere keeps its
#     TypeScript submodule as cohere's .gitmodules in the tree names it, for a command that lays or names it.
# Loom folds what's settled here into the image's environment.sh at its next build, so this file shrinks over time.

sandboxedJobFail() {
	echo "sandboxed-job: $*" >&2
	return 1
}

[ -n "${TMPDIR:-}" ] || export TMPDIR=/tmp/sandboxed-job
mkdir -p "$TMPDIR" || sandboxedJobFail "couldn't make TMPDIR $TMPDIR" || return 1
# Outside the tree, on the tree's disk where the runner names a place (adamic-loom on #1ndpe51: not the small private /tmp),
# else the job's TMPDIR, one rule with lay.sh's (Adamic on #qee4r6g). A scratch the runner put inside the tree is refused,
# never used: the cache would be back where a walker reads it.
sandboxedJobScratch="${LOOM_JOB_SCRATCH:-$TMPDIR}"
mkdir -p "$sandboxedJobScratch" || sandboxedJobFail "couldn't make the job's scratch $sandboxedJobScratch" || return 1
case "$(cd "$sandboxedJobScratch" && pwd -P)/" in
	"$(pwd -P)"/*) sandboxedJobFail "the job's scratch $sandboxedJobScratch is inside the tree $PWD" || return 1 ;;
esac
# Every temporary directory on the scratch's disk where the runner names one (#7k79mkn): the scratch's own tmp, made
# 0700 and owned by the job, and refused like the scratch itself when it resolves inside the tree. Anything that doesn't
# hold keeps the caller's TMPDIR, and stderr says which and why.
if [ -n "${LOOM_JOB_SCRATCH:-}" ]; then
	sandboxedJobTemporary="${SANDBOXED_JOB_TMPDIR:-$sandboxedJobScratch/tmp}"
	# This shell's alone, so sourcing twice still gets one value and no program it starts takes the name for its own.
	export -n SANDBOXED_JOB_TMPDIR
	# Resolved before anything is changed on it, so a tmp that links into the tree is never chmodded there.
	if ! mkdir -p "$sandboxedJobTemporary" 2> /dev/null; then
		echo "sandboxed-job: TMPDIR stays $TMPDIR: couldn't make $sandboxedJobTemporary" >&2
	else
		case "$(cd "$sandboxedJobTemporary" && pwd -P)/" in
			"$(pwd -P)"/*) echo "sandboxed-job: TMPDIR stays $TMPDIR: $sandboxedJobTemporary resolves inside the tree $PWD" >&2 ;;
			*)
				if [ ! -O "$sandboxedJobTemporary" ] || ! chmod 0700 "$sandboxedJobTemporary" 2> /dev/null || [ ! -w "$sandboxedJobTemporary" ]; then
					echo "sandboxed-job: TMPDIR stays $TMPDIR: $sandboxedJobTemporary isn't the job's own, 0700" >&2
				else
					export TMPDIR="$sandboxedJobTemporary"
				fi
				;;
		esac
	fi
fi
# The user cache too, Go's build cache among it: a sandboxed job's HOME is /tmp/home, so `go env GOCACHE` read
# /tmp/home/.cache/go-build and filled Lunatic's /tmp quietly, since go never fails a build on a cache it can't write
# (J-t31ak6z after J-3hwgeyb; #7k79mkn). Only where the runner names a scratch, and never over the caller's own.
if [ -n "${LOOM_JOB_SCRATCH:-}" ] && [ -z "${XDG_CACHE_HOME:-}" ]; then
	export XDG_CACHE_HOME="$sandboxedJobScratch/cache"
	mkdir -p "$XDG_CACHE_HOME" || sandboxedJobFail "couldn't make the user cache $XDG_CACHE_HOME" || return 1
fi
export ADAMIC_BUILD_CACHE_DIR="$sandboxedJobScratch/adamic-build"
mkdir -p "$ADAMIC_BUILD_CACHE_DIR" || sandboxedJobFail "couldn't make the build cache $ADAMIC_BUILD_CACHE_DIR" || return 1
# Go's $WORK on the scratch's disk, never the memory-backed /tmp a house box's TMPDIR sits on (#7k79mkn). Only where the
# runner names a scratch: else it would be TMPDIR again, and the caller's GOTMPDIR is left as it was.
if [ -n "${LOOM_JOB_SCRATCH:-}" ]; then
	export GOTMPDIR="$sandboxedJobScratch/go-tmp"
	mkdir -p "$GOTMPDIR" || sandboxedJobFail "couldn't make Go's work directory $GOTMPDIR" || return 1
fi
export npm_config_logs_dir="$TMPDIR/npm-logs"
mkdir -p "$npm_config_logs_dir" || sandboxedJobFail "couldn't make npm's log directory $npm_config_logs_dir" || return 1
# A git identity for any commit the job makes itself (the meter commits its run; adamic-loom on #zwzer5f), since HOME is
# empty and git refuses a commit with no name. A house box's own identity is never overridden.
export GIT_AUTHOR_NAME="${GIT_AUTHOR_NAME:-sandboxed-job}" GIT_AUTHOR_EMAIL="${GIT_AUTHOR_EMAIL:-sandboxed-job@loom.invalid}"
export GIT_COMMITTER_NAME="${GIT_COMMITTER_NAME:-sandboxed-job}" GIT_COMMITTER_EMAIL="${GIT_COMMITTER_EMAIL:-sandboxed-job@loom.invalid}"
# The one reader of cohere's TypeScript submodule's path, from beside this file however the caller named it.
# shellcheck disable=SC1091
. "$(dirname -- "${BASH_SOURCE[0]}")/cohere-typescript-path.sh" ||
	sandboxedJobFail "couldn't source cohere-typescript-path.sh from beside ${BASH_SOURCE[0]}" || return 1

# The runner's module store, the node's laid Go module cache, or the image's. With Loom's module road on (#n971r38), the
# runner fetches every module the commit's go.sum files name through the server's proxy, holds each file to those sums,
# and hands the whole set to the job read-only as LOOM_JOB_GOMODCACHE (loom-node job_wrapper/unit_linux.go); a module
# it can't fetch is the runner's refusal before the job starts, so the store is never half laid. When it names a
# directory it is GOMODCACHE, ahead of the lay and the image, and isn't checked again here. A name that isn't a
# directory falls through to the lay and the image unchanged.
#
# The node's laid Go module cache, or the image's. The lay file is the proxy's contract with Loom (#nodecache): one JSON
# object, written atomically and only once the commit's modules are all laid, naming the repository, the commit, the
# cache (one exact path, never a path the file chooses, so a lay can't point a job at another directory) and every
# go.sum and go.work.sum in the commit's tree, submodules included, by path from the root with the sha256 of its bytes
# (both names, the proxy's owner on #nodecache: go checks a workspace's modules against its go.work.sum too). The tree's
# own are found by walking it from the root, skipping every .git, a submodule's included. A miss, a mismatch or
# a failed read keeps the image's GOMODCACHE: none of it ever fails the preamble. SANDBOXED_JOB_LAYS and
# SANDBOXED_JOB_LAID_GOMODCACHE are the test's stand-ins.
sandboxedJobLays="${SANDBOXED_JOB_LAYS:-/var/cache/loom-node-cache/go/lays}"
sandboxedJobLaidGoModuleCache="${SANDBOXED_JOB_LAID_GOMODCACHE:-/var/cache/loom-node-cache/go/mod}"
if [ -n "${LOOM_JOB_GOMODCACHE:-}" ] && [ -d "$LOOM_JOB_GOMODCACHE" ]; then
	sandboxedJobGoModules=runner
else
	sandboxedJobGoModules=$(python3 -I - "$sandboxedJobLays" "$sandboxedJobLaidGoModuleCache" "${LOOM_JOB_REPOSITORY:-}" "${LOOM_JOB_COMMIT:-}" 2> /dev/null << 'PYTHON'
import hashlib, json, os, sys
lays, laid, repository, commit = sys.argv[1:5]
def image(why):
    print('image ' + why)
    sys.exit(0)
try:
    if not repository or not commit:
        image('the runner names no LOOM_JOB_REPOSITORY and LOOM_JOB_COMMIT')
    # The cache names a commit's lay by the hex sha256 of its repository, a newline and its commit (loom-node's
    # WholeFileName, Loom's must on #nodecache), in a lays/ no job can list, so a job opens only its own commit's lay
    path = os.path.join(lays, hashlib.sha256((repository + '\n' + commit).encode()).hexdigest() + '.json')
    if not os.path.exists(path):
        image('no lay for this commit')
    try:
        with open(path) as file:
            lay = json.load(file)
    except (OSError, ValueError) as error:
        image("the lay doesn't parse: %s" % error)
    if not isinstance(lay, dict):
        image('the lay is no object')
    if lay.get('repository') != repository:
        image('the lay names another repository')
    if lay.get('commit') != commit:
        image('the lay names another commit')
    if lay.get('gomodcache') != laid:
        image('the lay names the cache %r, not %s' % (lay.get('gomodcache'), laid))
    if not (os.path.isdir(laid) and os.access(laid, os.R_OK | os.X_OK)):
        image('the laid cache %s is no readable directory' % laid)
    sums = lay.get('goSums')
    if not isinstance(sums, list) or not all(
            isinstance(entry, dict) and isinstance(entry.get('path'), str) and isinstance(entry.get('sha256'), str)
            for entry in sums):
        image("the lay's goSums don't parse")
    named = {entry['path']: entry['sha256'].lower() for entry in sums}
    found = set()
    for directory, directories, files in os.walk('.'):
        directories[:] = [name for name in directories if name != '.git']
        for name in files:
            if name in ('go.sum', 'go.work.sum'):
                found.add(os.path.relpath(os.path.join(directory, name), '.'))
    for path in sorted(found ^ set(named)):
        image('%s is in the %s alone' % (path, 'tree' if path in found else 'lay'))
    for path in sorted(named):
        with open(path, 'rb') as file:
            if hashlib.sha256(file.read()).hexdigest() != named[path]:
                image('%s differs' % path)
    print('laid %s' % lay.get('modules'))
except Exception as error:
    image("the lay couldn't be checked: %s" % error)
PYTHON
	) || sandboxedJobGoModules="image the lay couldn't be checked: python3 failed"
fi
case "$sandboxedJobGoModules" in
	runner)
		export GOMODCACHE="$LOOM_JOB_GOMODCACHE"
		echo "sandboxed-job: go modules: the runner's store ($LOOM_JOB_GOMODCACHE)" >&2
		;;
	"laid "*)
		export GOMODCACHE="$sandboxedJobLaidGoModuleCache"
		echo "sandboxed-job: go modules: the node's laid cache for ${LOOM_JOB_COMMIT:0:12} (${sandboxedJobGoModules#laid } modules)" >&2
		;;
	*) echo "sandboxed-job: go modules: the image's cache (${sandboxedJobGoModules#image })" >&2 ;;
esac

# sandboxed_typescript_source: the image's TypeScript source becomes the job's own copy, in the job's scratch, and
# ADAMIC_TYPESCRIPT_SOURCE names it. The image's copy is root's and the job runs as its own user, so git calls it dubious
# and the corpus can't read its pin (J-hstk35n, J-6nnj4ys: go/compiler/lower's census products). go/compiler/toolchain's
# git names safe.directory for the image's checkouts, but the source has readers that run git with an environment of
# their own (go/progress/firstlink/run.sh, go/progress/lane's and go/progress/verdict's Python), so a copy the job owns
# stays the road, as it is block-report's (go/progress/block_report/run.sh). sandboxed_products calls it; a command that
# reads the source some other way can too.
#
# Commands of one job share its scratch, each in a shell that names the image's source again, as a mutant's rows do, so a
# whole copy this job made is used again. The copy is made under another name and renamed once it's whole, so one cut off
# halfway is never found at $copy. That name is beside $copy, since the image's source is a read-only directory and so is
# its copy, which only a rename within one directory moves. Its mark is written before the rename and names the copy's
# directory by its inode, which a rename keeps, so a directory anyone else puts there has none, and is refused and left as
# it is. Commands that ask at once wait for the first one's copy, under a lock its end lets go however it ends: each copy
# is 84,000 files, and a job's scratch may hold a million.
sandboxed_typescript_source() {
	local source="${ADAMIC_TYPESCRIPT_SOURCE:-}" copy="$sandboxedJobScratch/typescript-source" begun=$SECONDS
	local holds
	[ -n "$source" ] || sandboxedJobFail "ADAMIC_TYPESCRIPT_SOURCE is unset: source the image's environment.sh first" || return 1
	[ "$source" != "$copy" ] || return 0
	holds="$source $(sandboxedJobInode "$source/.") ${LOOM_JOB_STARTED:-}"
	(
		flock 9 || sandboxedJobFail "couldn't wait for another command's copy of $source" || exit 1
		if [ -e "$copy" ] || [ -L "$copy" ]; then
			exit 0
		fi
		partial=$(mktemp -u "$copy.partial.XXXXXX") || sandboxedJobFail "couldn't name a copy beside $copy" || exit 1
		cp -a "$source" "$partial" || sandboxedJobFail "copying $source to $partial failed" || exit 1
		echo "$holds" > "$copy.made-$(sandboxedJobInode "$partial")" ||
			sandboxedJobFail "couldn't mark the copy at $partial as whole" || exit 1
		mv -T "$partial" "$copy" || sandboxedJobFail "couldn't rename the copy at $partial to $copy" || exit 1
		echo "sandboxed-job: the image's TypeScript source copied in $((SECONDS - begun)) s"
	) 9> "$copy.lock" || return 1
	[ "$(cat "$copy.made-$(sandboxedJobInode "$copy")" 2> /dev/null)" = "$holds" ] ||
		sandboxedJobFail "$copy is already there, and isn't a whole copy of $source this job made" || return 1
	export ADAMIC_TYPESCRIPT_SOURCE="$copy"
	echo "sandboxed-job: $copy is this job's own copy of the TypeScript source"
}

# sandboxedJobInode prints the inode of the directory at a path, which stays its own through a rename.
sandboxedJobInode() {
	local inode
	read -r inode _ < <(ls -di -- "$1") && echo "$inode"
}

# sandboxed_gate_inputs: what the image's other gate inputs need of the job, read in place. The cycle ledger's
# TypeScript (ADAMIC_CYCLE_LEDGER_ROOT) and Prettier's fixtures (ADAMIC_CSS_FIXTURES), both laid by
# go/progress/block_report/environment.sh, are root's and read-only, and their tests read them with git through
# go/compiler/toolchain, which names safe.directory for each such checkout of the image, so neither is copied. The ledger's
# test writes its output, and the image is read-only, so with the ledger's root named and no ADAMIC_CYCLE_LEDGER_OUTPUT the
# output is a file in the job's scratch. sandboxed_products calls it; a command that runs the ledger's test some other way
# can too.
sandboxed_gate_inputs() {
	if [ -n "${ADAMIC_CYCLE_LEDGER_ROOT:-}" ] && [ -z "${ADAMIC_CYCLE_LEDGER_OUTPUT:-}" ]; then
		export ADAMIC_CYCLE_LEDGER_OUTPUT="$sandboxedJobScratch/cycle-ledger.json"
	fi
}

# sandboxed_git: the tree as laid becomes one commit, HEAD, in a .git of the job's own, read back clean. Run from the tree's
# root. A tree that is already a repository (the runner lays sandboxed trees with a .git since Nov 16) is left as it is,
# its history never covered over, and sandboxed_git says so and returns 0, so an `&&` chain goes on to the command (Emit's
# finding, #6zvxhjq). A .git with no HEAD to read still refuses.
sandboxed_git() {
	[ -f go.work ] || [ -f go.mod ] || sandboxedJobFail "sandboxed_git runs from the tree's root" || return 1
	if [ -e .git ]; then
		local head
		head=$(git rev-parse --verify -q HEAD) || sandboxedJobFail "this tree has a .git with no HEAD to read" || return 1
		echo "sandboxed-job: the tree is already a repository at ${head:0:12}; sandboxed_git leaves its history as it is"
		return 0
	fi
	git init -q || sandboxedJobFail "git init failed" || return 1
	git add -A || sandboxedJobFail "git add failed" || return 1
	git -c user.name=sandboxed-job -c user.email=sandboxed-job@loom.invalid -c commit.gpgsign=false commit -q --no-verify \
		-m "the tree as laid" || sandboxedJobFail "git commit failed" || return 1
	[ -z "$(git status --porcelain)" ] || sandboxedJobFail "the tree doesn't read clean after its commit" || return 1
	echo "sandboxed-job: one commit $(git rev-parse --short HEAD) holds the tree as laid"
}

# sandboxed_repositories [path...]: run from the tree's root before anything writes under a submodule, a sandboxed_npm
# of a project under cohere included, since a file added there writes a tree that isn't the pin's and refuses.
# Each submodule laid as a repository of its own holding exactly its pin, one commit deep, as the lay kit's
# --repositories lays one on a house box (loom's contract/proof/lay.sh, layRepository), for a tool that reads a
# submodule's directory as a repository: adamic's admission delta runs `git -C cohere worktree add --detach <path>
# <pin>` (go/command/adamic_admission_delta, checkoutPinnedFrom). A sandboxed job reaches no submodule's mirror, so the
# repository is built from what the job holds, the files laid at the pin and the runner's manifest of them,
# .tracked/<path>/{HEAD,commit,files} (adamic-loom's jobwrapper, writeManifest), and the pin is proved, never taken on
# the manifest's word (Operations on #52cxm6c):
#   - the pin is the gitlink at <path> in its parent's own index: the tree's .git, which the runner reads from the job's
#     commit, or the repository made here for the submodule it's inside. .tracked/<path>/HEAD must name it;
#   - .tracked/<path>/commit, `git cat-file commit`'s bytes, must hash as a commit to the pin, so its tree line is the
#     pin's tree;
#   - every file laid under <path>, with the gitlinks .tracked/<path>/files lists, must write that tree.
# A byte, a mode, a file more or fewer, or a commit or gitlink that differs breaks a hash and refuses, so a forged
# .tracked can't name another pin. The repository is made by `git init --template=`, so it holds no hook; its HEAD is
# the pin, detached, its .git/shallow names the pin when it has parents, since none is held, and git status reads it
# clean. Its .git/info/attributes unsets text, filter, ident and working-tree-encoding for every path, so each file is
# hashed as the bytes git archive laid: under cohere's `* text=auto eol=lf`, git add would turn the CRLF four of its
# blobs hold into LF, and the tree would never be the pin's. A checkout from it writes each blob's bytes as they are.
# With no path named, every submodule the tree's .gitmodules lists, and inside each, every gitlink its pin holds, depth
# first. A submodule that is already a repository at its pin is left as it is, as lay.sh leaves one, and one at another
# commit refuses. It hashes every file each submodule holds, about 77,000 over cohere's and TypeScript's pins, so only a
# script that reads a submodule's git calls it.
# A submodule to lay in a tree with no .tracked at its root (or a .tracked that is a link, no manifest either) is one the
# runner's lay didn't lay: a house box's keeper laid it, a git worktree with no submodules, because the command didn't
# open with the sealed `source /opt/adamic-block/environment.sh && ...` and the placer read it as house form. Its pin
# can't be proved there, and that's the box's gap, not the head's red: one `GAP sandboxed:` line naming the sealed
# opening as the fix, and the job exits 3 before anything under the submodule is written. A tree whose submodules are
# already repositories at their pins, as lay.sh's --repositories leaves one, needs no manifest and still passes.
sandboxed_repositories() {
	[ -f go.work ] || [ -f go.mod ] || sandboxedJobFail "sandboxed_repositories runs from the tree's root" || return 1
	# laid and kept are counted by sandboxedJobRepository, which sees them as bash's locals of its caller
	local paths=("$@") key laid=0 kept=0 begun=$SECONDS path
	if [ ${#paths[@]} -eq 0 ]; then
		while IFS= read -r key; do
			paths+=("${key#* }")
		done < <(sandboxedJobGit config --no-includes --file .gitmodules --get-regexp '^submodule\..*\.path$' 2> /dev/null)
		[ ${#paths[@]} -gt 0 ] || sandboxedJobFail "sandboxed_repositories names no path and the tree's .gitmodules lists none" || return 1
	fi
	for path in "${paths[@]}"; do
		sandboxedJobRepository "${path%/}" || return 1
	done
	echo "sandboxed-job: submodules at their pins: $laid laid as repositories from their files, $kept already one, in $((SECONDS - begun)) s"
}

# sandboxedJobGit is git as sandboxed_repositories runs it, in lay.sh's pinned environment: no replace object, global
# or system config, and no GIT_DIR or kin of the caller's steering which repository it reads.
sandboxedJobGit() {
	env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE -u GIT_OBJECT_DIRECTORY -u GIT_COMMON_DIR \
		GIT_NO_REPLACE_OBJECTS=1 GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git "$@"
}

# sandboxedJobRepository <path>: the submodule at <path> under the tree's root laid as a repository at its pin, as
# sandboxed_repositories says, then each gitlink its index holds, inside it.
sandboxedJobRepository() {
	local path=$1 manifest=.tracked/$1 begun=$SECONDS fresh=no
	case "/$path/" in
		//* | */../* | */./* | *//*) sandboxedJobFail "$path is no submodule path inside the tree" || return 1 ;;
	esac
	[ -d "$path" ] && [ ! -L "$path" ] || sandboxedJobFail "$path is no directory of the tree's" || return 1
	# The pin: the parent's index's one entry at <path>, a gitlink at stage 0. Read from inside a submodule not yet laid
	# as a repository, the index is the tree's, which holds no entry under a gitlink, so its submodules come first.
	local base gitlink="" entry entries=() gitlinkEntry=$'^160000 ([0-9a-f]{40}) 0\t(.*)$'
	base=$(basename -- "$path")
	while IFS= read -r -d '' entry; do
		entries+=("$entry")
	done < <(sandboxedJobGit --literal-pathspecs -C "$(dirname -- "$path")" ls-files -s -z -- "$base" 2> /dev/null)
	if [ ${#entries[@]} -eq 1 ] && [[ ${entries[0]} =~ $gitlinkEntry ]] && [ "${BASH_REMATCH[2]}" = "$base" ]; then
		gitlink=${BASH_REMATCH[1]}
	fi
	[ -n "$gitlink" ] || sandboxedJobFail "$path is no gitlink in its parent's index, so there's no pin to prove it at" || return 1

	if [ -e "$path/.git" ]; then
		local current
		current=$(sandboxedJobGit -C "$path" rev-parse --verify -q 'HEAD^{commit}') ||
			sandboxedJobFail "$path has a .git with no HEAD to read" || return 1
		[ "$current" = "$gitlink" ] ||
			sandboxedJobFail "$path is its own repository at ${current:0:12}, not its pin ${gitlink:0:12}; left alone" || return 1
		echo "sandboxed-job: $path ${gitlink:0:12} is its own repository at the pin, left as it is" >&2
		kept=$((kept + 1))
	else
		# No runner's manifest at the root: a keeper's worktree, the box's gap (sandboxed_repositories says why). It exits
		# rather than returns, so the job ends with 3 however its caller chained this (a `|| exit 1` after a return would
		# turn the box's gap into the head's red), as the lay kit's GAP lines exit 3 (loom's contract/proof/lay.sh, gap).
		if [ ! -d .tracked ] || [ -L .tracked ]; then
			echo "GAP sandboxed: this tree carries no runner's manifest (.tracked), so the runner's lay didn't lay it (a keeper laid it: a git worktree with no submodules) and $path's pin can't be proved here; the fix: ask the command with its sealed opening, 'source /opt/adamic-block/environment.sh && ...', so the placer sends it to a box whose runner lays the tree" >&2
			exit 3
		fi
		[ -f "$manifest/HEAD" ] && [ -f "$manifest/commit" ] && [ -f "$manifest/files" ] ||
			sandboxedJobFail "$manifest doesn't hold the runner's HEAD, commit and files for $path" || return 1
		local named made tree built
		named=$(head -c 64 "$manifest/HEAD")
		[ "$named" = "$gitlink" ] ||
			sandboxedJobFail "$manifest/HEAD names ${named:0:12}, not $path's gitlink ${gitlink:0:12}" || return 1
		made=$(sandboxedJobGit hash-object -t commit --stdin < "$manifest/commit") ||
			sandboxedJobFail "$manifest/commit doesn't hash as a commit" || return 1
		[ "$made" = "$gitlink" ] ||
			sandboxedJobFail "$manifest/commit hashes to ${made:0:12}, not $path's gitlink ${gitlink:0:12}: it isn't the pin's commit" || return 1
		tree=$(sed -n '1s/^tree \([0-9a-f]\{40\}\)$/\1/p' "$manifest/commit")
		[ -n "$tree" ] || sandboxedJobFail "$manifest/commit names no tree on its first line" || return 1
		# From here a refusal leaves $path/.git with no HEAD, which a second call refuses too
		sandboxedJobGit init -q --template= --initial-branch=laying "$path" > /dev/null ||
			sandboxedJobFail "git init of $path failed" || return 1
		mkdir -p "$path/.git/info" && printf '* -text -filter -ident -working-tree-encoding\n' > "$path/.git/info/attributes" ||
			sandboxedJobFail "couldn't write $path/.git/info/attributes" || return 1
		sandboxedJobGit -C "$path" hash-object -t commit -w --stdin < "$manifest/commit" > /dev/null ||
			sandboxedJobFail "the pin's commit wouldn't be written in $path" || return 1
		# The gitlinks go in the index first, so git add takes each one's directory as a submodule's and adds none of
		# its files; then every file laid, whatever a .gitignore says (-f)
		while IFS= read -r -d '' entry; do
			case "$entry" in
				'160000 commit '*) printf '%s\0' "$entry" ;;
			esac
		done < "$manifest/files" | sandboxedJobGit -C "$path" update-index -z --index-info ||
			sandboxedJobFail "the gitlinks $manifest/files lists wouldn't go in $path's index" || return 1
		sandboxedJobGit -C "$path" add -A -f -- . || sandboxedJobFail "git add of the files laid under $path failed" || return 1
		built=$(sandboxedJobGit -C "$path" write-tree) || sandboxedJobFail "git write-tree in $path failed" || return 1
		[ "$built" = "$tree" ] ||
			sandboxedJobFail "the files laid under $path write the tree ${built:0:12}, not its pin's ${tree:0:12}: a file under it isn't the pin's" || return 1
		if sed '/^$/q' "$manifest/commit" | grep -q '^parent '; then
			printf '%s\n' "$gitlink" > "$path/.git/shallow" || sandboxedJobFail "couldn't write $path/.git/shallow" || return 1
		fi
		printf '%s\n' "$gitlink" > "$path/.git/HEAD" || sandboxedJobFail "couldn't write $path/.git/HEAD" || return 1
		[ "$(sandboxedJobGit -C "$path" rev-parse --verify -q 'HEAD^{commit}')" = "$gitlink" ] ||
			sandboxedJobFail "$path's HEAD doesn't read as its pin ${gitlink:0:12}" || return 1
		echo "sandboxed-job: $path ${gitlink:0:12} laid as a repository from its laid files, its pin proved, in $((SECONDS - begun)) s" >&2
		laid=$((laid + 1)) fresh=yes
	fi

	# Each gitlink in its index, read whole before any is laid; the paths are the index's own, relative to <path>
	local children=() child
	while IFS= read -r -d '' entry; do
		case "$entry" in
			160000\ *) [[ $entry =~ $gitlinkEntry ]] && children+=("${BASH_REMATCH[2]}") ;;
		esac
	done < <(sandboxedJobGit -C "$path" ls-files -s -z)
	for child in ${children[@]+"${children[@]}"}; do
		sandboxedJobRepository "$path/$child" || return 1
	done
	# One laid here reads clean once its own submodules are laid too, by a git status that ran whole; one left as it is
	# is its own
	[ "$fresh" = no ] && return 0
	local status
	status=$(sandboxedJobGit -C "$path" status --porcelain) && [ -z "$status" ] ||
		sandboxedJobFail "$path doesn't read clean as a repository at its pin ${gitlink:0:12}" || return 1
}

# sandboxed_npm [project...]: each npm project installed offline from the image's cache, as Loom's J-47wmdte proved:
# --offline, since the machine has no network, and --ignore-scripts, since an install script would fetch. With no project
# named, it takes the image's own list, BLOCK_REPORT_NPM_PROJECTS. Run from the tree's root.
sandboxed_npm() {
	local projects="${*:-${BLOCK_REPORT_NPM_PROJECTS:-}}" project count=0
	[ -n "$projects" ] || sandboxedJobFail "sandboxed_npm names no project and the image's BLOCK_REPORT_NPM_PROJECTS is empty" || return 1
	for project in $projects; do
		(cd "$project" && npm ci --offline --ignore-scripts --no-audit --no-fund) ||
			sandboxedJobFail "npm ci --offline failed in $project" || return 1
		count=$((count + 1))
	done
	echo "sandboxed-job: npm installed offline in $count projects"
}

# sandboxed_products <package>...: settles an adamic tree's products before a command reads them, as the lay kit's
# --products does on a house box (loom's contract/proof/lay.sh): a unit test reads only products built ahead and never
# builds one, and a sandboxed job's build cache starts empty. Each package (./<path> or github.com/system-inc/adamic/<path>)
# brings every package go/command/steward/policy/compiler-dependencies.json lists under its path, and each package's product tests
# are listed with go test -list. go/command/steward/policy/product-order.json's waits put them in waves, a go test a package
# with -run '^(<test>|...)$' into ADAMIC_BUILD_CACHE_DIR. One go test over the whole union ran every test at once, so
# go/internal/worker's TestProduct_WorkerWasm_005 got there before TestProduct_WorkerWasmTransform had built what it
# reads: a wave starts only once every wave before it has settled, so a test runs only after all it waits on.
# Within a wave no test waits on another, so a wave's packages run together, up to SANDBOXED_PRODUCTS_AT_ONCE at a
# time, the longest first, since the wave lasts as long as its slowest. Longest is by each package's settle seconds in
# go/command/steward/policy/product-times.json, overlaid package by package with ADAMIC_BUILD_CACHE_DIR's
# product-times.json where that was measured later; a package neither names goes before every one they do, most
# product tests first, since it might be the longest. Every settle writes what it measured, a passed run's seconds a
# package (the longest of its runs), to the cache's record, and to SANDBOXED_PRODUCTS_TIMES where the caller names a
# file: the tree's record is written that way by a settle one package at a time, never typed. Where
# ADAMIC_BUILD_OUTPUT_DIR names a directory, go/compiler/build_cache only reads the cache and writes every product
# there, and so does the record: the cache's is read, and the record with this settle's times laid over it is written
# to the output directory's product-times.json, never the cache's. A stale record costs speed, never correctness,
# since the waves still order every wait, so no check holds it to the tree. Two packages
# that build one product at once are safe: go/compiler/build_cache builds each in a directory of its own and places it
# under its key's lock by rename (filled, placeSettled), so the second finds the first's product whole. Unset, the
# bound is 2, and 1 on a machine with fewer than 16 cores or 58 GiB (one package for each 8 cores and each 29 GiB):
# each package's go test already spreads its own tests and builds over every core, so more slots share the cores
# rather than add to them. One at a time, wave 1 took 694 s, 322 s of it go/progress/adapted_tree (J-m7ax7av), which
# keeps under 2 cores busy (J-qhatbye: 320 s real against 539 s of user and system time), while the other 24 packages
# need the whole box for about 300 to 372 s between them. Two slots overlap the one with the rest, the longest started
# first, and a third adds nothing. Eight at once slowed each package 2.5 to 4 times, loaded the box until a test's
# fixed timer failed, and held 168 GiB at the peak against 131 GiB one at a time (J-6nbpy2v and J-m7ax7av on a 252 GiB
# rented D64, its scratch on disk, never tmpfs: J-4eatp6c); once that timer was gone, eight at once settled the whole
# suite cold in 939 s, wave 1 in 528 s (J-q0w4z70), and two at once in 972 s with the longest started late (J-3cp0h09),
# against 1164 s one at a time. 29 GiB a package keeps a quarter of the machine free at eight's peak.
# Every package a wave starts after its first runs under `nice -n 10`, so the first, its longest, keeps the cores it
# asks for: go/progress/adapted_tree, 317 s alone on a rented D64, took 702 to 715 s in wave 1 on Cloud while the other
# slot's go test runs filled every core (J-evn17cg, J-reb16vr).
# Each package's output goes to a file of its own in a directory of the job's TMPDIR, kept there, and is said whole on
# stderr when its run ends. A run that fails lets the wave's runs already going end, starts none after it, and refuses
# naming every package of the wave that failed.
# A wait on a test in a package outside the union brings that test and whatever it waits on in turn, though not the rest
# of its package's product tests (go/tests/oracle has over a hundred, and go/command/adamic's and go/compiler/lower's wait on
# seven): a package's product tests can wait on its oracles package's, which compiler-dependencies.json doesn't list
# under it. Here it parts from the kit, whose waits stop at the union. A wait on a test its package doesn't
# list is dropped, as the kit drops it, and waits that hold a cycle refuse. Nothing of either file is ever run: each is
# read as JSON, and a test's name is held to Go's identifier characters before it reaches -run.
# It runs with -timeout 0, so the job's own ceiling is the only clock: go's default 10 minutes killed go/tests/oracle's
# products before they settled on Lunatic's 8 cores (Library's J-1xphvcc, routed by Runtime on #jobs), where a 64-core
# rented machine settles them inside it.
# The kit runs its products under the gate's variables (ADAMIC_GATE_UNCACHED and the rest); this runs without them, as
# the job's command does, since products keyed under them might not be the ones the command's tests read.
# Before any wave, a find pass asks every product test whether its products are already in place for this tree: one go
# test -json over all the packages listed in a round, each test under ADAMIC_BUILD_CACHE=find (go/compiler/build_cache's
# findOnly), which keys its products as the test always does and finds them or fails, never building or writing
# anything. The pass is the listing too: the product tests it ran are the package's. Only a test that passed, logged
# at least one find hit and no miss is skipped, so a miss, a panic, an assertion, a pass that found nothing through
# build_cache (it built nothing there, or reached its products some other way) or anything else settles for real,
# and so does every test that waits, however far, on one that settles, since it reads what that one makes. A wait into
# a test that was found needs nothing run. A warm settle with nothing moved used to run all 740 product tests to find
# each product already there (232 s, J-7404rmh). The pass is trusted only whole: a package that didn't build, never ended, crashed, failed outside
# its product tests or left a test unended, or no events at all, and the settle runs every product test as it did
# before the pass, saying why in one line, with each package listed by go test -list. A caller's ADAMIC_BUILD_CACHE
# other than unset or empty (off, read) runs no pass, and a caller's find is refused, since it would reach the waves:
# find is set on the pass's own go test alone, never exported, so no wave and no command after the settle carries it.
# A cold settle runs no pass either: where no place the settle reads holds a product (sandboxedJobHoldsProducts), the
# pass could find none, and over 117 packages it spent 141 s finding nothing on a road with no cache laid (J-3hcxqpk),
# so every product test settles, each package listed with go test -list, and one line says so.
# Each pass's events and its verdicts, a test a line (found, unproved, missing, failed or skipped), stay in the
# products' directory beside the runs' output.
sandboxed_products() {
	[ $# -gt 0 ] || sandboxedJobFail "sandboxed_products names no package" || return 1
	[ "${ADAMIC_BUILD_CACHE-}" != find ] ||
		sandboxedJobFail "ADAMIC_BUILD_CACHE=find is the settle's own find pass, never a caller's: the waves would build nothing" ||
		return 1
	# MemTotal is in kB, so 29 GiB is 30,408,704 of them; a machine that says neither runs one package at a time.
	local atOnce="${SANDBOXED_PRODUCTS_AT_ONCE:-}" cores memory
	if [ -z "$atOnce" ]; then
		cores=$(getconf _NPROCESSORS_ONLN 2> /dev/null)
		[[ $cores =~ ^[0-9]+$ ]] || cores=0
		memory=$(sed -n 's/^MemTotal: *\([0-9]*\) kB$/\1/p' /proc/meminfo 2> /dev/null)
		[[ $memory =~ ^[0-9]+$ ]] || memory=0
		atOnce=2
		[ $((cores / 8)) -ge "$atOnce" ] || atOnce=$((cores / 8))
		[ $((memory / 30408704)) -ge "$atOnce" ] || atOnce=$((memory / 30408704))
		[ "$atOnce" -ge 1 ] || atOnce=1
	fi
	[[ $atOnce =~ ^[1-9][0-9]{0,3}$ ]] ||
		sandboxedJobFail "SANDBOXED_PRODUCTS_AT_ONCE is $(printf '%q' "$atOnce"), not a count of packages from 1" ||
		return 1
	local union
	union=$(python3 -I - go/command/steward/policy/compiler-dependencies.json "$@" << 'PYTHON'
import json, os, re, sys
part = re.compile(r'^[A-Za-z0-9_][A-Za-z0-9_.-]*$')
def path_of(name):
    for prefix in ('./', 'github.com/system-inc/adamic/'):
        if name.startswith(prefix):
            name = name[len(prefix):]
    name = name.rstrip('/')
    if not name or not all(part.match(piece) for piece in name.split('/')):
        sys.exit('sandboxed-job: %r is no adamic package path' % name)
    return name
listed = {}
if os.path.exists(sys.argv[1]):
    listed = json.load(open(sys.argv[1])).get('packages')
    if not isinstance(listed, dict):
        sys.exit('sandboxed-job: %s holds no packages object' % sys.argv[1])
union = set()
for name in sys.argv[2:]:
    path = path_of(name)
    union.add(path)
    for dependency in listed.get(path, []):
        union.add(path_of(dependency))
print(' '.join(sorted(union)))
PYTHON
	) || sandboxedJobFail "couldn't read the products to settle" || return 1
	sandboxed_typescript_source || return 1
	sandboxed_gate_inputs || return 1
	local work finished
	work=$(mktemp -d "$TMPDIR/sandboxed-products-XXXXXX") ||
		sandboxedJobFail "couldn't make the products' directory in $TMPDIR" || return 1
	# found holds each product test the find pass passed, `<path> <test>` a line; emptied, every test settles.
	: > "$work/found" || sandboxedJobFail "couldn't write $work/found" || return 1
	local finding=yes round=0 findings kind
	if [ -n "${ADAMIC_BUILD_CACHE:-}" ]; then
		finding=no
		echo "sandboxed-job: products: no find pass under ADAMIC_BUILD_CACHE=$ADAMIC_BUILD_CACHE, so every product test settles" >&2
	elif ! sandboxedJobHoldsProducts; then
		finding=no
		echo "sandboxed-job: products: no find pass, since no place the settle reads holds a product" \
			"(${ADAMIC_BUILD_OUTPUT_DIR:+$ADAMIC_BUILD_OUTPUT_DIR and }$ADAMIC_BUILD_CACHE_DIR)," \
			"so every product test settles, each package listed with go test -list" >&2
	fi
	# The union's packages are listed first, then each package a wait reaches outside what's listed, until no wait does,
	# one go test -list a round (sandboxedJobList). Every path is held to plain parts, by the reader above or the one
	# below, so the lists split as words here.
	local unlisted="$union" listed="" package listing line tests=() plan
	while [ -n "$unlisted" ]; do
		round=$((round + 1))
		if [ "$finding" = yes ]; then
			# shellcheck disable=SC2086
			if findings=$(sandboxedJobFind "$work/find-$round" $unlisted); then
				while read -r kind package line; do
					case "$kind" in
						listed) tests+=("$package $line") ;;
						found) printf '%s %s\n' "$package" "$line" >> "$work/found" ;;
					esac
				done <<< "$findings"
				listed="$listed $unlisted"
				unlisted=""
			else
				finding=no
				: > "$work/found" || sandboxedJobFail "couldn't empty $work/found" || return 1
			fi
		fi
		if [ -n "$unlisted" ]; then
			# shellcheck disable=SC2086
			listing=$(sandboxedJobList "$work/list-$round" $unlisted) || return 1
			while read -r package line; do
				[ -z "$package" ] || tests+=("$package $line")
			done <<< "$listing"
			listed="$listed $unlisted"
		fi
		# The plan is either `list <path>` lines, the packages the waits reach that aren't listed yet, or one
		# `settle <waves> <tests> <found>` line and a `wave <wave> <path> <expression>` line a package a wave, in order,
		# each wave's packages in the order they start.
		plan=$(python3 -I - go/command/steward/policy/product-order.json go/command/steward/policy/product-times.json \
			"$ADAMIC_BUILD_CACHE_DIR/product-times.json" "$union" "$listed" "$work/found" "${tests[@]}" << 'PYTHON'
import json, os, re, sys
order, times, cached = sys.argv[1:4]
union, listed, present = set(sys.argv[4].split()), set(sys.argv[5].split()), set(sys.argv[7:])
# The tests the find pass passed, whose products are in place for this tree; any other settles.
with open(sys.argv[6]) as file:
    found = set(line.strip() for line in file if line.strip())
part = '[A-Za-z0-9_][A-Za-z0-9_.-]*'
shape = re.compile('^%s(/%s)* TestProduct_[A-Za-z0-9_]*$' % (part, part))
waits = {}
if os.path.exists(order):
    waits = json.load(open(order)).get('waits')
    if not isinstance(waits, dict):
        sys.exit('sandboxed-job: %s holds no waits object' % order)
def waits_of(test):
    named = waits.get(test, [])
    if not isinstance(named, list) or not all(isinstance(wait, str) and shape.match(wait) for wait in named):
        sys.exit('sandboxed-job: %s waits[%s] is no list of <path> TestProduct_<name>' % (order, json.dumps(test)))
    return named
# Every product test of the union, then each test one of them waits on, however far. A wait into a package not yet
# listed asks for its listing; a wait on a test its package doesn't list, or into a directory the tree lacks, is dropped.
chosen = set(test for test in present if test.split(' ')[0] in union)
reaching = sorted(chosen)
unlisted = set()
while reaching:
    for wait in waits_of(reaching.pop()):
        package = wait.split(' ')[0]
        if package not in listed:
            if os.path.isdir(package):
                unlisted.add(package)
        elif wait in present and wait not in chosen:
            chosen.add(wait)
            reaching.append(wait)
if unlisted:
    for package in sorted(unlisted):
        print('list ' + package)
    sys.exit(0)
needs = {test: set(wait for wait in waits_of(test) if wait in chosen) for test in chosen}
def waves_of(tests):
    placed, left, waves = set(), sorted(tests), []
    while left:
        wave = [test for test in left if needs[test] & tests <= placed]
        if not wave:
            sys.exit('sandboxed-job: %s waits hold a cycle, %d tests never free to run (%s)' % (order, len(left), ', '.join(left[:6]) + (', ...' if len(left) > 6 else '')))
        byPackage = {}
        for test in wave:
            package, name = test.split(' ', 1)
            byPackage.setdefault(package, []).append(name)
        waves.append(byPackage)
        placed.update(wave)
        left = [test for test in left if test not in placed]
    return waves
# A cycle refuses whatever the find pass passed, so a wait that can never be met is said on every tree.
waves_of(chosen)
# Each chosen test the find pass didn't pass settles, then every test that waits on one that settles, however far, since
# it reads what that one makes. A wait on a test that passed is already met.
settling = set(test for test in chosen if test not in found)
grew = True
while grew:
    grew = False
    for test in sorted(chosen - settling):
        if needs[test] & settling:
            settling.add(test)
            grew = True
waves = waves_of(settling)
# Each package's settle seconds, the tree's record overlaid with the cache's where the cache's was measured later. A
# record that doesn't read is no record: it orders a wave, never what runs in it.
def record(path):
    try:
        with open(path) as file:
            read = json.load(file)
        measured, seconds = read.get('measured'), read.get('seconds')
        if isinstance(measured, str) and isinstance(seconds, dict):
            return measured, {package: value for package, value in seconds.items()
                              if isinstance(value, int) and not isinstance(value, bool) and value >= 0}
    except (OSError, ValueError, AttributeError):
        pass
    return '', {}
treeMeasured, seconds = record(times)
cacheMeasured, cacheSeconds = record(cached)
if cacheMeasured > treeMeasured:
    seconds.update(cacheSeconds)
def starting(package, byPackage):
    if package in seconds:
        return (1, -seconds[package], package)
    return (0, -len(byPackage[package]), package)
print('settle %d %d %d' % (len(waves), len(settling), len(chosen) - len(settling)))
for number, byPackage in enumerate(waves, 1):
    for package in sorted(byPackage, key=lambda package: starting(package, byPackage)):
        print('wave %d %s ^(%s)$' % (number, package, '|'.join(sorted(byPackage[package]))))
PYTHON
		) || sandboxedJobFail "couldn't put the products in waves" || return 1
		unlisted=$(sed -n 's/^list //p' <<< "$plan")
	done
	local first second third waves=0 settled=0 inPlace=0 waveOf=() packageOf=() expressionOf=()
	while read -r kind first second third; do
		case "$kind" in
			settle) waves=$first settled=$second inPlace=$third ;;
			wave) waveOf+=("$first") packageOf+=("$second") expressionOf+=("$third") ;;
		esac
	done <<< "$plan"
	# The waves build: find mode, which builds nothing, is the find pass's own go test's, and never reaches them.
	[ "${ADAMIC_BUILD_CACHE-}" != find ] ||
		sandboxedJobFail "the waves would run under ADAMIC_BUILD_CACHE=find, which builds nothing" || return 1
	# Each run writes `<index> <exit>` to the fifo as it ends, a line shorter than a pipe's atomic write, so the loop
	# reads which run ended, in the order they end, from one descriptor it holds open both ways and never sees closed.
	mkfifo "$work/ended" && exec {finished}<> "$work/ended" ||
		sandboxedJobFail "couldn't open a fifo in $work" || return 1
	echo "sandboxed-job: products: $waves waves, up to $atOnce packages at once" >&2
	local wave index status next running begun indexes yielding
	local pids=() starts=() failed=() measured=() unstarted=0 refusal=""
	for ((wave = 1; wave <= waves; wave++)); do
		indexes=() next=0 running=0 begun=$SECONDS
		for index in "${!waveOf[@]}"; do
			[ "${waveOf[index]}" != "$wave" ] || indexes+=("$index")
		done
		while [ "$running" -gt 0 ] || { [ "$next" -lt ${#indexes[@]} ] && [ ${#failed[@]} -eq 0 ]; }; do
			if [ "$next" -lt ${#indexes[@]} ] && [ ${#failed[@]} -eq 0 ] && [ "$running" -lt "$atOnce" ]; then
				# The wave's first-started package, its longest, keeps the caller's priority; each after it yields the
				# cores to it.
				yielding=()
				[ "$next" -eq 0 ] || yielding=(nice -n 10)
				index=${indexes[next]} next=$((next + 1)) running=$((running + 1))
				echo "sandboxed-job: products: wave $wave of $waves:${yielding[*]+ ${yielding[*]}} go test -count=1" \
					"-timeout 0 -run '${expressionOf[index]}' ./${packageOf[index]}/" >&2
				starts[index]=$SECONDS
				{
					${yielding[@]+"${yielding[@]}"} go test -count=1 -timeout 0 -run "${expressionOf[index]}" \
						"./${packageOf[index]}/" < /dev/null > "$work/$index" 2>&1 {finished}>&-
					echo "$index $?" >&"$finished"
				} &
				pids[index]=$!
				continue
			fi
			read -r -u "$finished" index status || {
				refusal="couldn't read which run of wave $wave of $waves ended"
				break 2
			}
			# Ignored: the exit is the line's, written before the run's shell ends; wait only reaps it
			wait "${pids[index]}"
			running=$((running - 1))
			if [ "$status" = 0 ]; then
				echo "sandboxed-job: products: ./${packageOf[index]}/ passed in $((SECONDS - starts[index])) s:" >&2
				measured+=("${packageOf[index]} $((SECONDS - starts[index]))")
			else
				echo "sandboxed-job: products: ./${packageOf[index]}/ failed in $((SECONDS - starts[index])) s:" >&2
				failed+=("./${packageOf[index]}/")
			fi
			cat "$work/$index" >&2
		done
		if [ ${#failed[@]} -gt 0 ]; then
			unstarted=$((${#indexes[@]} - next))
			refusal="the products didn't settle: wave $wave of $waves failed in ${failed[*]}, and nothing after it ran"
			[ "$unstarted" -eq 0 ] || refusal="$refusal ($unstarted of its ${#indexes[@]} packages never started)"
			break
		fi
		echo "sandboxed-job: products: wave $wave of $waves settled in $((SECONDS - begun)) s," \
			"${#indexes[@]} packages" >&2
	done
	exec {finished}>&-
	# What this settle measured goes to the cache's record, the output directory's where ADAMIC_BUILD_OUTPUT_DIR names
	# one, and to the file SANDBOXED_PRODUCTS_TIMES names, each written whole by rename. The output directory is made
	# when it isn't there yet: a settle whose find pass found every product builds nothing, so nothing else made it, and
	# the cache it reads may be a shared view it can't write. A record that can't be written is said and passed by: it
	# orders waves, never what settles.
	python3 -I - "$ADAMIC_BUILD_CACHE_DIR/product-times.json" \
		"${ADAMIC_BUILD_OUTPUT_DIR:-$ADAMIC_BUILD_CACHE_DIR}/product-times.json" "${SANDBOXED_PRODUCTS_TIMES:-}" \
		${measured[@]+"${measured[@]}"} << 'PYTHON' || echo "sandboxed-job: products: no times recorded" >&2
import datetime, json, os, sys, tempfile
cached, kept, asked, runs = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4:]
seconds = {}
try:
    with open(cached) as file:
        read = json.load(file).get('seconds')
    if isinstance(read, dict):
        seconds = {package: value for package, value in read.items()
                   if isinstance(value, int) and not isinstance(value, bool) and value >= 0}
except (OSError, ValueError, AttributeError):
    pass
measured = {}
for run in runs:
    package, value = run.rsplit(' ', 1)
    measured[package] = max(measured.get(package, 0), int(value))
seconds.update(measured)
written = json.dumps({
    'version': 1,
    'measured': datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ'),
    'seconds': dict(sorted(seconds.items())),
}, indent=4) + '\n'
for path in [kept] + ([asked] if asked else []):
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    descriptor, temporary = tempfile.mkstemp(dir=os.path.dirname(os.path.abspath(path)), prefix='.product-times-')
    with os.fdopen(descriptor, 'w') as file:
        file.write(written)
    os.replace(temporary, path)
if asked:
    print("sandboxed-job: products: the settle's times written to %s" % asked, file=sys.stderr)
PYTHON
	[ -z "$refusal" ] || sandboxedJobFail "$refusal" || return 1
	# shellcheck disable=SC2086
	echo "sandboxed-job: products settled for $(echo $listed | wc -w | tr -d ' ') packages in $waves waves, $settled product tests$([ "$inPlace" -eq 0 ] || echo ", $inPlace found in place")"
}

# sandboxedJobHoldsProducts: whether a place sandboxed_products' find pass reads holds a product, as
# go/compiler/build_cache places one: an entry named by a key, 64 hex digits, in ADAMIC_BUILD_OUTPUT_DIR where it is set
# or in ADAMIC_BUILD_CACHE_DIR, either at its top (a traced, fetched or resolved product) or in its local directory (one
# built for this machine alone). Find mode logs a hit only for such an entry, so where none is, the pass finds nothing
# and every product test settles anyway. A local directory's <name key>.json pointers and the read sets are no product.
sandboxedJobHoldsProducts() {
	local root place entry productKey='^[0-9a-f]{64}$'
	for root in ${ADAMIC_BUILD_OUTPUT_DIR:+"$ADAMIC_BUILD_OUTPUT_DIR"} "$ADAMIC_BUILD_CACHE_DIR"; do
		for place in "$root" "$root/local"; do
			# A place that isn't there leaves the pattern itself, which names no key.
			for entry in "$place"/*; do
				[[ ${entry##*/} =~ $productKey ]] && [ -e "$entry" ] && return 0
			done
		done
	done
	return 1
}

# sandboxedJobList <events> <path>...: every product test of the packages at <path>..., listed by one go test -json
# -list, so go builds their test binaries side by side: one go test -list a package, each building its binary in turn,
# took about 175 s over 117 packages cold (#4vy86dv). Its events go to <events> and its standard error to
# <events>.stderr. Each name is its package's by the event's Package, the module's import path read back to <path>, and
# prints as a `<path> <test>` line; go's own lines (ok, no test files) are left, so a package with no product test
# prints nothing. A name that starts TestProduct_ but isn't Go's identifier characters refuses naming its package, and
# so does a package that didn't build, failed or never ended, with go's own output for it on stderr, so no package's
# tests are ever left out unsaid. A go test that failed with no package to blame refuses too, with its standard error.
sandboxedJobList() {
	local events=$1 package arguments=() status
	shift
	for package; do
		arguments+=("./$package/")
	done
	go test -json -timeout 0 -list '^TestProduct_' "${arguments[@]}" < /dev/null > "$events" 2> "$events.stderr"
	status=$?
	# The refusal stays on the opening's line: the heredoc's lines begin on the next.
	python3 -I - "$events" "$status" "$@" << 'PYTHON' || sandboxedJobFail "the product tests of $# packages weren't listed; go's events are in $events"
import json, re, sys
events, status, packages = sys.argv[1], int(sys.argv[2]), sys.argv[3:]
module = 'github.com/system-inc/adamic/'
productTest = re.compile(r'^TestProduct_[A-Za-z0-9_]*$')
packageOf = {module + package: package for package in packages}
def placed(importPath):
    # A build's ImportPath is `<package>`, `<package> [<package>.test]` or `<package>_test [<package>.test]`.
    first, _, bracket = str(importPath or '').partition(' [')
    for candidate in (first, first.removesuffix('_test'), bracket.removesuffix(']').removesuffix('.test')):
        if candidate in packageOf:
            return packageOf[candidate]
    return None
said = {package: [] for package in packages}
names = {package: [] for package in packages}
ended, broken, unplaced = {}, set(), []
with open(events, errors='replace') as file:
    for line in file:
        try:
            event = json.loads(line)
        except ValueError:
            continue
        if not isinstance(event, dict):
            continue
        action = event.get('Action')
        if action in ('build-output', 'build-fail'):
            package = placed(event.get('ImportPath'))
            if package is None:
                if action == 'build-fail':
                    unplaced.append(str(event.get('ImportPath')))
            elif action == 'build-fail':
                broken.add(package)
            else:
                said[package].append(event.get('Output') or '')
            continue
        package = packageOf.get(event.get('Package'))
        if package is None:
            continue
        if action == 'output':
            text = event.get('Output') or ''
            said[package].append(text)
            name = text[:-1] if text.endswith('\n') else text
            if name.startswith('TestProduct_'):
                names[package].append(name)
        elif action in ('pass', 'fail', 'skip') and not event.get('Test'):
            ended[package] = action
            if event.get('FailedBuild'):
                broken.add(package)
refusals, blamed = [], []
for path in unplaced:
    refusals.append("%s didn't build" % path)
for package in packages:
    for name in names[package]:
        if not productTest.fullmatch(name):
            refusals.append('./%s/ lists a product test named %r' % (package, name))
    if package in broken or ended.get(package) not in ('pass', 'skip'):
        why = "didn't build" if package in broken else 'failed' if package in ended else 'never ended'
        refusals.append("./%s/ %s in go test -list '^TestProduct_', so its product tests can't be listed" % (
            package, why))
        blamed.append(package)
if status != 0 and not refusals:
    refusals.append("go test -list '^TestProduct_' over %d packages exited %d, and no package says why" % (
        len(packages), status))
if refusals:
    for package in blamed:
        sys.stderr.write(''.join(said[package]))
    with open(events + '.stderr', errors='replace') as file:
        sys.stderr.write(file.read())
    for refusal in refusals:
        print('sandboxed-job: ' + refusal, file=sys.stderr)
    sys.exit(1)
for package in packages:
    for name in names[package]:
        print('%s %s' % (package, name))
PYTHON
}

# sandboxedJobFind <events> <path>...: sandboxed_products' find pass over the packages at <path>..., one go test -json
# with ADAMIC_BUILD_CACHE=find on its own command line, its events at <events>, its standard error at <events>.stderr
# and a verdict a product test at <events>.verdicts: found (it passed, said go/compiler/build_cache/location's
# FindHitMarker at least once and its FindMissingMarker never), unproved (it passed some other way: with no hit it
# found nothing through build_cache, so its pass proves no product of its in place), missing (it failed saying
# FindMissingMarker, which every native cache's miss says too), failed (it failed any other way) or skipped. It prints a `listed <path> <test>` line for every product test each package ran and
# a `found <path> <test>` line for each found, and says the counts on stderr. A pass it can't trust whole prints
# nothing, says why in one line and returns 1.
sandboxedJobFind() {
	local events=$1 begun=$SECONDS package arguments=() answer
	shift
	for package; do
		arguments+=("./$package/")
	done
	# Ignored: the pass fails whenever a product is missing, so its exit says nothing; its events say what happened.
	ADAMIC_BUILD_CACHE=find go test -json -count=1 -timeout 0 -run '^TestProduct_' "${arguments[@]}" \
		< /dev/null > "$events" 2> "$events.stderr"
	answer=$(python3 -I - "$events" "$@" << 'PYTHON'
import json, re, sys
events, packages = sys.argv[1], sys.argv[2:]
module = 'github.com/system-inc/adamic/'
productTest = re.compile(r'^TestProduct_[A-Za-z0-9_]*$')
marker, hitMarker = 'build_cache find: ', 'build_cache find hit: '
packageOf = {module + package: package for package in packages}
ended, crashed, built, marked, hits, read = {}, {}, set(), set(), {}, 0
ran = {package: {} for package in packages}
with open(events, errors='replace') as file:
    for line in file:
        try:
            event = json.loads(line)
        except ValueError:
            continue
        if not isinstance(event, dict):
            continue
        read += 1
        action, test = event.get('Action'), event.get('Test') or ''
        if action == 'build-fail':
            built.add(str(event.get('ImportPath')))
            continue
        package = packageOf.get(event.get('Package'))
        if package is None:
            continue
        top = test.split('/')[0]
        if action == 'output':
            text = event.get('Output') or ''
            if text.startswith(('panic: ', 'fatal error: ')):
                crashed.setdefault(package, text.strip())
            if top and marker in text:
                marked.add((package, top))
            if top and hitMarker in text:
                hits[(package, top)] = hits.get((package, top), 0) + 1
        elif not test:
            if action in ('pass', 'fail', 'skip'):
                ended[package] = action
                if event.get('FailedBuild'):
                    built.add(package)
        elif test == top:
            if action == 'run':
                ran[package].setdefault(test, None)
            elif action in ('pass', 'fail', 'skip'):
                ran[package][test] = action
def untrusted(why):
    print('untrusted ' + why)
    sys.exit(0)
if read == 0:
    untrusted('go test -json gave no events')
if built:
    untrusted("%s didn't build" % ', '.join(sorted(built)))
for package in packages:
    if package not in ended:
        untrusted('./%s/ never ended' % package)
    if package in crashed:
        untrusted('./%s/ crashed (%s)' % (package, crashed[package]))
    for test, outcome in sorted(ran[package].items()):
        if not productTest.match(test):
            untrusted('./%s/ ran %r, no product test' % (package, test))
        if outcome is None:
            untrusted('./%s/ never ended %s' % (package, test))
    if ended[package] == 'fail' and 'fail' not in ran[package].values():
        untrusted('./%s/ failed outside its product tests' % package)
counts = {'found': 0, 'unproved': 0, 'missing': 0, 'failed': 0, 'skipped': 0}
with open(events + '.verdicts', 'w') as verdicts:
    for package in packages:
        for test, outcome in sorted(ran[package].items()):
            print('listed %s %s' % (package, test))
            # Found only on a pass that found something and missed nothing: anything else settles for real.
            if outcome == 'pass' and hits.get((package, test), 0) > 0 and (package, test) not in marked:
                verdict = 'found'
                print('found %s %s' % (package, test))
            elif outcome == 'pass':
                verdict = 'unproved'
            elif outcome == 'skip':
                verdict = 'skipped'
            elif (package, test) in marked:
                verdict = 'missing'
            else:
                verdict = 'failed'
            counts[verdict] += 1
            verdicts.write('%s %s %s\n' % (package, test, verdict))
print('counted %d found, %d missing, %d failed otherwise, %d skipped, %d passed with no hit' % (
    counts['found'], counts['missing'], counts['failed'], counts['skipped'], counts['unproved']))
PYTHON
	) || answer="untrusted its events couldn't be read"
	case "$answer" in
		untrusted\ *)
			echo "sandboxed-job: products: the find pass over $# packages can't be trusted whole (${answer#untrusted }), so every product test settles, each package listed with go test -list; its events are in $events" >&2
			return 1
			;;
	esac
	echo "sandboxed-job: products: the find pass over $# packages in $((SECONDS - begun)) s: $(sed -n 's/^counted //p' <<< "$answer"), each named in $events.verdicts" >&2
	grep -E '^(listed|found) ' <<< "$answer"
	return 0
}
