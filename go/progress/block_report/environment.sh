#!/usr/bin/env bash
# go/progress/block_report/environment.sh lays, once and with network, everything a sealed block job needs to build and test
# one Adamic commit with none: the toolchain, every Go module, every npm tarball and the pinned TypeScript source, under
# one fixed prefix, read-only, with a manifest of digests. It runs on the image builder, as root or a builder user, at
# the block's commit. The job (go/progress/block_report/run.sh) runs under PrivateNetwork=yes and sources the
# environment.sh this writes, so anything missing here fails there by name, never by reaching out.
#
#   bash go/progress/block_report/environment.sh <adamic checkout at the block's sha> [<prefix>, default /opt/adamic-block]
#       [--also <adamic checkout at another sha>]...
#
# --also, which may repeat, has the one prefix serve another commit too, so a sealed job at any of them builds and tests
# from it: each --also checkout's Go and npm module sets go into the same caches as the checkout's, each graph proved
# offline before the manifest is written. Each is held to the checkout's own checks, and one at a commit the prefix
# serves already is refused. The tools, the TypeScript source and the npm projects environment.sh names stay the
# checkout's alone, so an --also checkout whose go.mod pins another Go toolchain is refused: one prefix has one Go.
#
# Under the prefix:
#
#   tools/              go/setup/setup.sh --wasi-sdk's tool directory (Go, clang, Node 24, tsc, WASI SDK) and its env.sh
#   gomodcache/         every module adamic's, cohere's and libraries/cohere/libraries/typescript_go's workspaces read,
#                       the checkout's and each --also checkout's, and the Go toolchain if go.work's had to be fetched
#   npmcache/           every tarball each tracked package-lock.json names, the checkout's and each --also checkout's
#   npm/                npm from its pin in go/setup/markdown_width/npm-bootstrap.json, when the toolchain has none
#   typescript-source/  adamic/language/source.json's repository at its tag, for ADAMIC_TYPESCRIPT_SOURCE
#   cycle-ledger-source/
#                       a copy of typescript-source with upstream's generated diagnostics, for ADAMIC_CYCLE_LEDGER_ROOT
#   prettier-fixtures/  Prettier at go/tests/helpers/corpus_files' PrettierCommit, sparse to its CSS, SCSS and Less
#                       format suites, for ADAMIC_CSS_FIXTURES (#xq2ecw6)
#   logs/               each step's whole output, kept on failure
#   manifest.json       each piece's path and digest, the commit, and the tools' versions; with --also, commits, every
#                       commit the prefix serves with its checkout and submodules, the checkout's first
#   environment.sh      what the job sources
#
# Each checkout's submodules must be laid at their gitlinks already; this checks them and never fetches them.
set -euo pipefail

[ "$(uname)" = Linux ] || { echo "block-env: Linux image builders only, never a Mac" >&2; exit 2; }
# --also and its checkout may stand anywhere among the arguments; the rest are the checkout and the prefix, in order.
positional=()
alsoCheckouts=()
while [ $# -gt 0 ]; do
	case "$1" in
		--also)
			[ $# -ge 2 ] || { echo "block-env: --also names no checkout" >&2; exit 2; }
			[ -d "$2" ] || { echo "block-env: --also $2 is no directory" >&2; exit 2; }
			alsoCheckouts+=("$(cd "$2" && pwd)")
			shift 2
			;;
		*)
			positional+=("$1")
			shift
			;;
	esac
done
case ${#positional[@]} in
	1 | 2) ;;
	*) echo "usage: bash go/progress/block_report/environment.sh <adamic checkout> [<prefix>] [--also <adamic checkout>]..." >&2; exit 2 ;;
esac
checkout=$(cd "${positional[0]}" && pwd)
prefix=${positional[1]:-/opt/adamic-block}
case "$prefix" in
	/?*) prefix=${prefix%/} ;;
	*) echo "block-env: the prefix must be an absolute path, not '$prefix'" >&2; exit 2 ;;
esac

# What the builder's own shell holds must not reach the lay: each of these is set below, or by setup.sh's env.sh.
unset GOFLAGS GOWORK GOTOOLCHAIN GOPROXY GOSUMDB GOMODCACHE GOCACHEPROG NPM_CONFIG_CACHE npm_config_cache \
	npm_config_offline ADAMIC_TOOLS ADAMIC_TYPESCRIPT_SOURCE WASI_SYSROOT ADAMIC_CYCLE_LEDGER_ROOT \
	ADAMIC_CYCLE_LEDGER_OUTPUT ADAMIC_CSS_FIXTURES
# setup.sh keeps any Go, Node or clang it finds on PATH, so a builder whose shell already carries a toolchain would lay
# paths outside the prefix into the job's environment, and the job would find them missing. Only the system's own
# directories stay (a trial on Home, Nov 12: clang came from ~/.adamic-tools and the prefix's tsc check failed).
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

started=$EPOCHREALTIME
stepStarted=$started
stepName=start
log=""
scratch=""

# begin <name>: the step a failure is named by, and the log its commands write to.
begin() {
	stepName=$1
	stepStarted=$EPOCHREALTIME
	log="$prefix/logs/$1.log"
	: > "$log"
}

# step <what it did>: one line per step, with the step's own time and the time since the start.
step() {
	local elapsed total
	elapsed=$(awk -v start="$stepStarted" -v now="$EPOCHREALTIME" 'BEGIN {printf "%.3f", now - start}')
	total=$(awk -v start="$started" -v now="$EPOCHREALTIME" 'BEGIN {printf "%.3f", now - start}')
	echo "block-env: $stepName: $1 (${elapsed}s, ${total}s in all)"
}

# Only a directory under this run's own mktemp scratch is ever removed whole.
removeScratch() {
	case "$1" in
		/tmp/block-env.?*) rm -rf -- "$1" ;;
		*) echo "block-env: refusing to remove '$1', which isn't this run's scratch" >&2; return 1 ;;
	esac
}

# A failure names its step and shows the end of the step's log; the whole log stays under the prefix.
finish() {
	local code=$?
	if [ -n "$scratch" ]; then
		removeScratch "$scratch" || true
	fi
	[ "$code" = 0 ] && return 0
	echo "block-env: failed in $stepName (exit $code)" >&2
	if [ -n "$log" ] && [ -s "$log" ]; then
		echo "block-env: the last lines of $log:" >&2
		tail -n 20 "$log" >&2
	fi
}
trap finish EXIT

# The tree's digest is over its files' contents and paths relative to it, sorted bytewise, so it reads the same
# wherever the tree is and whatever the locale. Symbolic links are not followed.
treeDigest() {
	(cd "$1" && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 -r sha256sum | sha256sum | cut -d' ' -f1)
}

# checkCheckout <checkout>: checkedCommit, the checkout's HEAD, refused unless its tracked files are that commit's tree.
checkCheckout() {
	local checkout=$1 dirty
	checkedCommit=$(git -C "$checkout" rev-parse --verify 'HEAD^{commit}')
	dirty=$(git -C "$checkout" status --porcelain --untracked-files=no --ignore-submodules=all)
	[ -z "$dirty" ] || { echo "block-env: $checkout has changes to tracked files, so it isn't the commit's tree: $(printf '%s' "$dirty" | head -n 3 | tr '\n' ' ')" >&2; exit 1; }
}

# checkSubmodules <checkout>: checkedSubmodules, a line of path and commit for each submodule, refused unless every one
# is laid at its gitlink, and checkedTypeScript, where the checkout keeps cohere's TypeScript submodule. git's own words
# go to the step's log.
checkSubmodules() {
	local checkout=$1 line state sha path
	git -C "$checkout" submodule status --recursive > "$log" 2>&1
	checkedSubmodules=""
	while IFS= read -r line; do
		[ -n "$line" ] || continue
		state=${line:0:1}
		read -r sha path _ <<< "${line:1}"
		[ "$state" = " " ] || { echo "block-env: submodule $path isn't laid at its gitlink (git submodule status says '$state')" >&2; exit 1; }
		checkedSubmodules="$checkedSubmodules$path"$'\t'"$sha"$'\n'
	done < "$log"
	[ -n "$checkedSubmodules" ] || { echo "block-env: $checkout has no submodules laid; cohere and cohere's TypeScript submodule are needed" >&2; exit 1; }
	# cohere's TypeScript submodule is wherever cohere's own .gitmodules puts it
	# (libraries/cohere/libraries/typescript_go at cohere's pin), read by the one reader every script under go/
	# shares, as the checkout's own commit spells it.
	# shellcheck disable=SC1091
	. "$checkout/go/setup/cohere-typescript-path.sh"
	checkedTypeScript="libraries/cohere/$(cohere_typescript_path "$checkout")" || { echo "block-env: cohere's TypeScript submodule has no path to read from $checkout/libraries/cohere/.gitmodules, in its words above" >&2; exit 1; }
}

# submodulesSaid <submodules>: each one's path at its commit, for a step's line.
submodulesSaid() {
	printf '%s' "$1" | awk -F'\t' '{printf "%s%s at %s", (NR > 1 ? ", " : ""), $1, $2}'
}

# submodulesUnmoved <checkout> <its submodules, as checkSubmodules read them>: refused if any has moved since.
submodulesUnmoved() {
	[ "$(git -C "$1" submodule status --recursive | awk '{sub(/^[ +U-]/, ""); print $2 "\t" $1}')" = "$(printf '%s' "$2")" ] ||
		{ echo "block-env: a submodule moved while the environment was laid" >&2; exit 1; }
}

# checkAlso <checkout>: an --also checkout held to the checkout's own checks, then refused when its commit is one the
# prefix serves already or its go.mod pins another toolchain than the checkout's: the tools are the checkout's alone,
# and one prefix has one Go. What it read joins alsoCommits, alsoSubmodules and alsoTypeScripts.
checkAlso() {
	local served toolchain wanted
	checkCheckout "$1"
	[ "$checkedCommit" != "$commit" ] || { echo "block-env: --also $1 is at $checkedCommit, the checkout's own commit" >&2; exit 2; }
	for served in "${alsoCommits[@]}"; do
		[ "$checkedCommit" != "$served" ] || { echo "block-env: --also $1 is at $checkedCommit, a commit another --also names already" >&2; exit 2; }
	done
	checkSubmodules "$1"
	toolchain=$(awk '$1 == "toolchain" { print $2 }' "$1/go.mod")
	wanted=$(awk '$1 == "toolchain" { print $2 }' "$checkout/go.mod")
	[ "$toolchain" = "$wanted" ] || { echo "block-env: --also $1's go.mod pins the toolchain ${toolchain:-none}, and the checkout's pins ${wanted:-none}: one prefix has one Go" >&2; exit 1; }
	alsoCommits+=("$checkedCommit")
	alsoSubmodules+=("$checkedSubmodules")
	alsoTypeScripts+=("$checkedTypeScript")
}

mkdir -p "$prefix/logs"
scratch=$(mktemp -d /tmp/block-env.XXXXXX)
gomodcache="$prefix/gomodcache"
npmcache="$prefix/npmcache"
npmHome="$prefix/npm"
typescriptSource="$prefix/typescript-source"
cycleLedgerSource="$prefix/cycle-ledger-source"
prettierFixtures="$prefix/prettier-fixtures"
# A second run writes into what the first left read-only.
for laid in "$gomodcache" "$npmcache" "$npmHome" "$typescriptSource" "$cycleLedgerSource" "$prettierFixtures"; do
	[ ! -e "$laid" ] || chmod -R u+w "$laid"
done

begin checkout
checkCheckout "$checkout"
commit=$checkedCommit
step "$checkout at $commit, clean"

# Submodules, checked before setup.sh runs, since setup.sh would fetch any the caller didn't lay and hide that.
begin submodules
checkSubmodules "$checkout"
submodules=$checkedSubmodules
cohereTypeScript=$checkedTypeScript
step "$(submodulesSaid "$submodules")"

# Each --also checkout, checked and refused or taken before anything is laid, a step each.
alsoCommits=()
alsoSubmodules=()
alsoTypeScripts=()
for alsoIndex in "${!alsoCheckouts[@]}"; do
	begin "also-$((alsoIndex + 1))"
	checkAlso "${alsoCheckouts[$alsoIndex]}"
	step "${alsoCheckouts[$alsoIndex]} at $checkedCommit, clean, on the checkout's toolchain; $(submodulesSaid "$checkedSubmodules")"
done

# The toolchain is setup.sh's own: it puts its tools in ADAMIC_TOOLS when that directory can be made. GOMODCACHE
# points into the prefix already, so a Go toolchain switch to go.work's version, and the modules setup.sh's warming
# build fetches, land where the job reads them.
begin toolchain
tools="$prefix/tools"
environmentScript="$tools/env.sh"
mkdir -p "$tools"
# wasmtime is go/tests/oracle's wasm families' runtime (ADAMIC_ORACLE_WASMTIME=1), and workerd the Worker corpus's
# (ADAMIC_WORKER_WORKERD=1): each found on PATH by its test, so without them those families fail on a rented machine
# (Lower's J-r7yj1xy, Azure for 1.0.12 on #1ndpe51).
ADAMIC_TOOLS="$tools" GOMODCACHE="$gomodcache" bash "$checkout/go/setup/setup.sh" --wasi-sdk --wasmtime --workerd > "$log" 2>&1
# setup.sh falls back to ~/.adamic-tools when ADAMIC_TOOLS can't be made, and the job would never find that one.
grep -qxF "setup: source $environmentScript" "$log" || { echo "block-env: setup.sh didn't lay its tools in $tools" >&2; exit 1; }
[ -r "$environmentScript" ] || { echo "block-env: setup.sh left no env.sh at $environmentScript" >&2; exit 1; }
# shellcheck disable=SC1090
source "$environmentScript"
export GOMODCACHE="$gomodcache"
# The go that answers for go.work may be one GOTOOLCHAIN=auto fetched into the module cache, not the one on PATH; from
# here on it's the only go, and GOTOOLCHAIN=local proves it's new enough for go.work with no fetch.
goRoot=$(cd "$checkout" && GOTOOLCHAIN=auto go env GOROOT)
export PATH="$goRoot/bin:$PATH" GOTOOLCHAIN=local
(cd "$checkout" && go list -m) >> "$log" 2>&1 || { echo "block-env: $goRoot/bin/go can't load go.work at GOTOOLCHAIN=local" >&2; exit 1; }
goVersion=$(go version)
# The image's Go is go.mod's toolchain exactly, never a newer one auto wouldn't switch down from: a sealed job runs it
# offline under GOTOOLCHAIN=local, and the house builds with go.mod's (#zwzer5f, Node's condition for 1.0.11).
goWanted=$(awk '$1 == "toolchain" { print $2 }' "$checkout/go.mod")
[ "$(go env GOVERSION)" = "$goWanted" ] || { echo "block-env: the laid Go is $(go env GOVERSION), and go.mod's toolchain is ${goWanted:-none}" >&2; exit 1; }
nodeVersion=$(node --version)
command -v clang > /dev/null || { echo "block-env: setup.sh's env.sh puts no clang on PATH" >&2; exit 1; }
clangPath=$(readlink -f "$(command -v clang)")
clangVersion=$(clang --version | head -n 1)
# wasmtime and workerd as the tests find them: on PATH, resolving to setup.sh's own install of its pinned version, its
# archive-sha256 one of setup.sh's pins, the record Loom's runner keys a unit by. setup.sh is read for the versions and
# pins, so they live in one place; anything else refuses the image.
pinnedTools=""
for tool in wasmtime workerd; do
	version=$(sed -n "s/^[[:space:]]*${tool}Version=\([0-9.]*\)$/\1/p" "$checkout/go/setup/setup.sh")
	[ -n "$version" ] || { echo "block-env: go/setup/setup.sh names no ${tool}Version" >&2; exit 1; }
	found=$(command -v "$tool") || { echo "block-env: env.sh puts no $tool on PATH" >&2; exit 1; }
	resolved=$(readlink -f "$found")
	[ "$resolved" = "$(readlink -f "$tools/$tool-$version")/$tool" ] || { echo "block-env: $tool resolves to $resolved, not setup.sh's $tools/$tool-$version/$tool" >&2; exit 1; }
	digest=$(cat "$(dirname "$resolved")/archive-sha256" 2> /dev/null)
	grep -qE "^[[:space:]]*${tool}SHA256=${digest:-none}([[:space:]]|;|$)" "$checkout/go/setup/setup.sh" || { echo "block-env: $tool's archive-sha256 (${digest:-none}) isn't one of setup.sh's pins" >&2; exit 1; }
	"$tool" --version >> "$log" 2>&1 || { echo "block-env: $tool --version failed" >&2; exit 1; }
	pinnedTools="$pinnedTools; $tool $version (archive sha256 $digest)"
done
step "env.sh $environmentScript; $goVersion at $goRoot; node $nodeVersion; $clangVersion$pinnedTools"

# Go modules: three graphs a checkout, the checkout's laid first and then each --also checkout's into the same cache,
# all by goGraphs, so no checkout's graphs are laid or proved another way. The proxy is setup.sh's, falling back to the
# module's own source on any error; go.sum and go.work.sum check every hash either way. Every graph is downloaded with
# the one go, at GOTOOLCHAIN=local, and then loaded with the network refused.

# offlineLoad <directory> <where, for the log> <what, for the refusal>: the directory's packages and tests loaded with
# the network refused, as the job will meet it: a module still missing fails here, by name.
offlineLoad() {
	echo "== go list -deps -test ./...$2 with GOPROXY=off" >> "$log"
	(cd "$1" && GOFLAGS="${GOFLAGS:+$GOFLAGS }-mod=readonly" GOPROXY=off GOSUMDB=off go list -deps -test ./... > /dev/null) >> "$log" 2>&1 ||
		{ echo "block-env: $3 doesn't load from $gomodcache alone" >&2; exit 1; }
}

# goGraphs <checkout> <where it keeps cohere's TypeScript submodule> <the steps' name prefix>: the checkout's three
# graphs, each downloaded, then loaded online and with the network refused, a step each.
goGraphs() {
	local checkout=$1 cohereTypeScript=$2 modules typescriptModules module
	# Each workspace module's own graph, read whole from its go.mod with the workspace off, then the workspace's build
	# and tests as the job loads them, so a module only a test imports is here too.
	begin "${3}gomodules"
	modules=$(cd "$checkout" && go work edit -json | python3 -I -c 'import json, sys; print("\n".join(use["DiskPath"] for use in json.load(sys.stdin).get("Use") or []))')
	[ -n "$modules" ] || { echo "block-env: $checkout/go.work uses no modules" >&2; exit 1; }
	while IFS= read -r module; do
		echo "== go mod download all in $module" >> "$log"
		(cd "$checkout/$module" && GOWORK=off go mod download all) >> "$log" 2>&1 ||
			{ echo "block-env: go mod download all failed in $module" >&2; exit 1; }
	done <<< "$modules"
	echo "== go list -deps -test ./..." >> "$log"
	(cd "$checkout" && GOFLAGS="${GOFLAGS:+$GOFLAGS }-mod=readonly" go list -deps -test ./... > /dev/null) >> "$log" 2>&1
	offlineLoad "$checkout" "" "the workspace"
	step "$(printf '%s' "$modules" | tr '\n' ' ')downloaded into $gomodcache, and the workspace's tests load from it offline"

	# cohere's own workspace, which its Go-oracle tests load from inside cohere (go list and go test -c in
	# libraries/cohere/), is a second module graph adamic's go.work never reads: on azure-block-1 they failed on
	# golang.org/x/sys@v0.33.0 (J-z5p8ce2). Its download, then the same load online and with the network refused.
	begin "${3}cohere-gomodules"
	# In cohere's workspace, never module by module with it off: cohere requires
	# github.com/microsoft/TypeScript/tsc@v0.0.0, which only its go.work resolves (GOWORK=off fails it as an unknown
	# revision, Pupa, Nov 12).
	echo "== go mod download in cohere's workspace" >> "$log"
	(cd "$checkout/libraries/cohere" && go mod download) >> "$log" 2>&1 || { echo "block-env: go mod download failed in cohere's workspace" >&2; exit 1; }
	echo "== go list -deps -test ./... in cohere" >> "$log"
	(cd "$checkout/libraries/cohere" && GOFLAGS="${GOFLAGS:+$GOFLAGS }-mod=readonly" go list -deps -test ./... > /dev/null) >> "$log" 2>&1
	offlineLoad "$checkout/libraries/cohere" " in cohere" "cohere's workspace"
	step "cohere's workspace downloaded, and its tests load offline"

	# libraries/cohere/libraries/typescript_go's own workspace (its go.work uses ./tools and ./tsc) is a third graph:
	# the Go oracles of stage1's TypeScript scanner and parser, and lint's jsx parser, build inside
	# libraries/cohere/libraries/typescript_go/tsc under it, so every module tools/go.mod requires has to load too,
	# though tsc reads none of it. On azure-f109-6 they failed on github.com/anchore/quill@v0.7.1, tools' alone, with
	# the network refused (J-mwkyqjb, #1ndpe51). Its download, then the same load online and with the network refused,
	# so a module this graph names and the cache lacks refuses the image.
	begin "${3}typescript-gomodules"
	echo "== go mod download in $cohereTypeScript's workspace" >> "$log"
	(cd "$checkout/$cohereTypeScript" && go mod download) >> "$log" 2>&1 || { echo "block-env: go mod download failed in $cohereTypeScript's workspace" >&2; exit 1; }
	# Its root has a go.work and no go.mod, so `.` there is cohere's module, which the workspace doesn't list, and ./...
	# from the root names no package of tools or tsc (1.0.11's lay on job-builder-1-0-11, Azure's read on #zwzer5f).
	# Each module the go.work uses is listed from its own directory instead, read from go.work as adamic's own graph
	# reads its.
	typescriptModules=$(cd "$checkout/$cohereTypeScript" && go work edit -json | python3 -I -c 'import json, sys; print("\n".join(use["DiskPath"] for use in json.load(sys.stdin).get("Use") or []))')
	[ -n "$typescriptModules" ] || { echo "block-env: $cohereTypeScript/go.work uses no modules" >&2; exit 1; }
	while IFS= read -r module; do
		echo "== go list -deps -test ./... in $cohereTypeScript/$module" >> "$log"
		(cd "$checkout/$cohereTypeScript/$module" && GOFLAGS="${GOFLAGS:+$GOFLAGS }-mod=readonly" go list -deps -test ./... > /dev/null) >> "$log" 2>&1
		offlineLoad "$checkout/$cohereTypeScript/$module" " in $cohereTypeScript/$module" "$cohereTypeScript/$module"
	done <<< "$typescriptModules"
	step "$cohereTypeScript's workspace (tools and tsc) downloaded, and its packages load offline"
}

export GOPROXY="https://proxy.golang.org|direct"
goGraphs "$checkout" "$cohereTypeScript" ""
for alsoIndex in "${!alsoCheckouts[@]}"; do
	goGraphs "${alsoCheckouts[$alsoIndex]}" "${alsoTypeScripts[$alsoIndex]}" "also-$((alsoIndex + 1))-"
done

# npm. setup.sh lays node alone, so npm comes from its pin, checked against its integrity before it unpacks, as
# go/progress/meter_daily/run.sh does it. npm's own logs go beside ours, so the cache holds tarballs and nothing else.
begin npm
export NPM_CONFIG_CACHE="$npmcache" npm_config_logs_dir="$prefix/logs/npm" npm_config_update_notifier=false
npmBin=""
if [ -x "$tools/bin/npm" ]; then
	npmFrom="$tools/bin/npm, the toolchain's"
else
	bootstrap="$checkout/go/setup/markdown_width/npm-bootstrap.json"
	npmVersion=$(python3 -I -c 'import json, sys; print(json.load(open(sys.argv[1]))["version"])' "$bootstrap")
	if [ ! -x "$npmHome/bin/npm" ] || [ "$(cat "$npmHome/version" 2> /dev/null)" != "$npmVersion" ]; then
		[ ! -e "$npmHome" ] || { echo "block-env: $npmHome holds an npm that isn't $npmVersion; remove it by hand" >&2; exit 1; }
		staged="$scratch/npm"
		mkdir -p "$staged/bin"
		curl -fsSL "$(python3 -I -c 'import json, sys; print(json.load(open(sys.argv[1]))["url"])' "$bootstrap")" -o "$scratch/npm.tgz" 2>> "$log"
		python3 -I - "$bootstrap" "$scratch/npm.tgz" << 'PYTHON'
import base64, hashlib, json, sys
algorithm, expected = json.load(open(sys.argv[1]))['integrity'].split('-', 1)
actual = base64.b64encode(hashlib.sha512(open(sys.argv[2], 'rb').read()).digest()).decode()
if algorithm != 'sha512' or actual != expected:
    sys.exit('npm bootstrap integrity mismatch')
PYTHON
		tar --no-same-owner -xzf "$scratch/npm.tgz" -C "$staged"
		printf '#!/bin/sh\nexec node %q "$@"\n' "$npmHome/package/bin/npm-cli.js" > "$staged/bin/npm"
		chmod 755 "$staged/bin/npm"
		printf '%s\n' "$npmVersion" > "$staged/version"
		mv "$staged" "$npmHome"
	fi
	npmBin="$npmHome/bin"
	export PATH="$npmBin:$PATH"
	npmFrom="$npmHome, npm $npmVersion from its pin in go/setup/markdown_width/npm-bootstrap.json"
fi
npmVersion=$(npm --version)
step "$npmFrom"

# A lockfile counts when it's named package-lock.json with a tracked package.json beside it; a fixture that only looks
# like one (an audit's lock, an oracle's renamed one) is no install. Each install runs in a copy of the two files, so
# the checkout never gets a node_modules, then again offline in a fresh copy to prove the cache holds every tarball.
# The checkout's lockfiles are cached first, then each --also checkout's into the same cache, all by npmLocks
# <checkout>, which names the lockfiles it cached and installed offline in lockInstalled and the rest in lockSkipped.
npmLocks() {
	local checkout=$1 locks lock directory mode copy offline
	locks=$(git -C "$checkout" ls-files '*package-lock.json')
	lockInstalled="" lockSkipped=""
	while IFS= read -r lock; do
		[ -n "$lock" ] || continue
		directory=$(dirname "$lock")
		case "/$lock/" in */node_modules/*) continue ;; esac
		if [ "$(basename "$lock")" != package-lock.json ] || ! git -C "$checkout" ls-files --error-unmatch "$directory/package.json" > /dev/null 2>&1; then
			lockSkipped="$lockSkipped $lock"
			continue
		fi
		for mode in online offline; do
			index=$((index + 1))
			copy="$scratch/npm-$index"
			mkdir "$copy"
			cp "$checkout/$directory/package.json" "$checkout/$directory/package-lock.json" "$copy/"
			if git -C "$checkout" ls-files --error-unmatch "$directory/.npmrc" > /dev/null 2>&1; then
				cp "$checkout/$directory/.npmrc" "$copy/"
			fi
			offline=()
			[ "$mode" = online ] || offline=(--offline)
			echo "== npm ci ${offline[*]} for $lock" >> "$log"
			(cd "$copy" && npm ci --ignore-scripts --no-audit --no-fund "${offline[@]}") >> "$log" 2>&1 ||
				{ echo "block-env: npm ci ${offline[*]} failed for $lock" >&2; exit 1; }
			removeScratch "$copy"
		done
		lockInstalled="$lockInstalled $lock"
	done <<< "$locks"
	[ -n "$lockInstalled" ] || { echo "block-env: no tracked package-lock.json to cache" >&2; exit 1; }
}
begin npmcache
index=0
npmLocks "$checkout"
installed=$lockInstalled
step "cached and installed offline:$installed; skipped, not npm projects:${lockSkipped:- none}"
for alsoIndex in "${!alsoCheckouts[@]}"; do
	begin "also-$((alsoIndex + 1))-npmcache"
	npmLocks "${alsoCheckouts[$alsoIndex]}"
	step "cached and installed offline:$lockInstalled; skipped, not npm projects:${lockSkipped:- none}"
done

# The gate's TypeScript corpus. setup.sh lays no gate inputs (write-env.sh only keeps a box's own), so the tag
# adamic/language/source.json pins is cloned here, as go/progress/meter/twice-daily.sh does when none is given, and held to the
# commit the pin records.
begin typescript
sourcePin="$checkout/adamic/language/source.json"
pin=$(python3 -I -c 'import json, sys; pin = json.load(open(sys.argv[1])); print(pin["repository"], pin["tag"], pin["commit"])' "$sourcePin")
read -r typescriptRepository typescriptTag typescriptCommit <<< "$pin"
if [ -e "$typescriptSource" ]; then
	laidCommit=$(git -C "$typescriptSource" rev-parse --verify 'HEAD^{commit}' 2> /dev/null || true)
	[ "$laidCommit" = "$typescriptCommit" ] || { echo "block-env: $typescriptSource is at '$laidCommit', not $typescriptTag's $typescriptCommit; remove it by hand" >&2; exit 1; }
	typescriptFrom="already laid"
else
	git clone --depth 1 --branch "$typescriptTag" "$typescriptRepository" "$scratch/typescript-source" >> "$log" 2>&1
	clonedCommit=$(git -C "$scratch/typescript-source" rev-parse --verify 'HEAD^{commit}')
	[ "$clonedCommit" = "$typescriptCommit" ] || { echo "block-env: $typescriptRepository's $typescriptTag is $clonedCommit, but adamic/language/source.json pins $typescriptCommit" >&2; exit 1; }
	mv "$scratch/typescript-source" "$typescriptSource"
	typescriptFrom="cloned"
fi
step "$typescriptSource $typescriptFrom, $typescriptTag at $typescriptCommit"

# layCycleLedgerSource: go/compiler/lower/cycle_ledger's pristine TypeScript, for ADAMIC_CYCLE_LEDGER_ROOT: a copy of
# typescript-source with the diagnostics upstream's generate-diagnostics writes (scripts/processDiagnosticMessages.mjs,
# which needs Node alone, no install), generated in the scratch and moved in whole, never in place. It is a copy of its
# own, since the generated files would leave typescript-source unclean for every corpus that holds it clean. The ledger
# test pins its own commit and the image lays one TypeScript, so a ledger pin other than source.json's refuses.
# cycleLedgerFrom says how it was laid.
layCycleLedgerSource() {
	local ledgerPin laidCommit staged file
	local generated=(src/compiler/diagnosticInformationMap.generated.ts src/compiler/diagnosticMessages.generated.json)
	ledgerPin=$(sed -n 's/.* != "\([0-9a-f]\{40\}\)" {$/\1/p' "$checkout/go/compiler/lower/cycle_ledger/ledger_test.go")
	[ "$ledgerPin" = "$typescriptCommit" ] || { echo "block-env: go/compiler/lower/cycle_ledger pins TypeScript at '$ledgerPin', and adamic/language/source.json at $typescriptCommit: the image lays one TypeScript" >&2; exit 1; }
	if [ -e "$cycleLedgerSource" ]; then
		laidCommit=$(git -C "$cycleLedgerSource" rev-parse --verify 'HEAD^{commit}' 2> /dev/null || true)
		[ "$laidCommit" = "$typescriptCommit" ] || { echo "block-env: $cycleLedgerSource is at '$laidCommit', not $typescriptCommit; remove it by hand" >&2; exit 1; }
		for file in "${generated[@]}"; do
			[ -f "$cycleLedgerSource/$file" ] || { echo "block-env: $cycleLedgerSource has no $file; remove it by hand" >&2; exit 1; }
		done
		cycleLedgerFrom="already laid"
		return 0
	fi
	staged="$scratch/cycle-ledger-source"
	cp -a "$typescriptSource" "$staged"
	chmod -R u+w "$staged"
	(cd "$staged" && node scripts/processDiagnosticMessages.mjs src/compiler/diagnosticMessages.json) >> "$log" 2>&1 ||
		{ echo "block-env: generating TypeScript's diagnostics failed in $staged" >&2; exit 1; }
	for file in "${generated[@]}"; do
		[ -f "$staged/$file" ] || { echo "block-env: generating TypeScript's diagnostics wrote no $file" >&2; exit 1; }
	done
	[ -z "$(git -C "$staged" status --porcelain --untracked-files=no)" ] || { echo "block-env: generating TypeScript's diagnostics changed a tracked file of $staged" >&2; exit 1; }
	mv "$staged" "$cycleLedgerSource"
	cycleLedgerFrom="copied from typescript-source, its diagnostics generated"
}

begin cycle-ledger
layCycleLedgerSource
step "$cycleLedgerSource $cycleLedgerFrom, $typescriptTag at $typescriptCommit"

# prettierSuites are the Prettier format suites TestProvisionedPrettierFixtures reads, the fixture checkout's sparse
# paths.
prettierSuites=(tests/format/css tests/format/scss tests/format/less)

# layPrettierFixtures: Prettier's CSS, SCSS and Less format suites, for ADAMIC_CSS_FIXTURES (#xq2ecw6), held to
# go/tests/helpers/corpus_files' PrettierCommit: that one commit fetched at depth 1 into a repository of its own in the
# scratch from prettierRepository, checked out sparse to prettierSuites, and moved in whole. prettierFrom says how it
# was laid.
layPrettierFixtures() {
	local laidCommit staged suite
	prettierCommit=$(sed -n 's/^const PrettierCommit = "\([0-9a-f]\{40\}\)"$/\1/p' "$checkout/go/tests/helpers/corpus_files/files.go")
	[ "${#prettierCommit}" = 40 ] || { echo "block-env: go/tests/helpers/corpus_files/files.go names no PrettierCommit" >&2; exit 1; }
	if [ -e "$prettierFixtures" ]; then
		laidCommit=$(git -C "$prettierFixtures" rev-parse --verify 'HEAD^{commit}' 2> /dev/null || true)
		[ "$laidCommit" = "$prettierCommit" ] || { echo "block-env: $prettierFixtures is at '$laidCommit', not $prettierCommit; remove it by hand" >&2; exit 1; }
		prettierFrom="already laid"
		return 0
	fi
	staged="$scratch/prettier-fixtures"
	git init -q "$staged" >> "$log" 2>&1
	git -C "$staged" remote add origin "$prettierRepository"
	git -C "$staged" fetch -q --depth 1 origin "$prettierCommit" >> "$log" 2>&1 ||
		{ echo "block-env: fetching $prettierCommit from $prettierRepository failed" >&2; exit 1; }
	git -C "$staged" config core.sparseCheckout true
	for suite in "${prettierSuites[@]}"; do
		printf '/%s/\n' "$suite"
	done > "$staged/.git/info/sparse-checkout"
	git -C "$staged" checkout -q --detach "$prettierCommit" >> "$log" 2>&1
	laidCommit=$(git -C "$staged" rev-parse --verify 'HEAD^{commit}')
	[ "$laidCommit" = "$prettierCommit" ] || { echo "block-env: $prettierRepository's checkout is at $laidCommit, not $prettierCommit" >&2; exit 1; }
	for suite in "${prettierSuites[@]}"; do
		[ -d "$staged/$suite" ] || { echo "block-env: Prettier at $prettierCommit holds no $suite" >&2; exit 1; }
	done
	mv "$staged" "$prettierFixtures"
	prettierFrom="fetched"
}

begin prettier
prettierRepository=https://github.com/prettier/prettier.git
layPrettierFixtures
step "$prettierFixtures $prettierFrom, $prettierRepository at $prettierCommit, sparse to ${prettierSuites[*]}"

# The environment the job sources, and the manifest. It checks every piece is here before the job runs a thing, and
# keeps env.sh's GOFLAGS (-buildvcs=false -trimpath, the house's) with -mod=readonly added once.
begin manifest
markdownDependencies=${ADAMIC_MARKDOWNWIDTH_DEPS:-}
wasiSysroot=${WASI_SYSROOT:-}
{
	echo "# Written by go/progress/block_report/environment.sh at $commit. Sourced by the sealed block job: everything it reads"
	echo "# is under $prefix, and nothing is fetched."
	for required in "$environmentScript" "$goRoot/bin/go" "$gomodcache" "$npmcache" "$typescriptSource" "$cycleLedgerSource" \
		"$prettierFixtures"; do
		printf '[ -e %q ] || { echo %q >&2; return 1 2> /dev/null || exit 1; }\n' "$required" "block-env: $required is missing from the image"
	done
	# env.sh sets TMPDIR to the gate's directory whatever the job was handed, so jobs sharing a /tmp met each other's
	# leftovers and three failed that way (Jobs on #system_loom_jobs, Nov 22). A TMPDIR the job brought is kept; a job
	# with none gets env.sh's, as before. The fix is here and never in write-env.sh, which is the house's.
	printf '%s\n' 'blockEnvironmentTemporary=${TMPDIR:-}'
	printf 'source %q\n' "$environmentScript"
	printf '%s\n' 'if [ -n "$blockEnvironmentTemporary" ]; then export TMPDIR="$blockEnvironmentTemporary"; fi; unset blockEnvironmentTemporary'
	printf 'export PATH=%q:"$PATH"\n' "$goRoot/bin${npmBin:+:$npmBin}"
	printf 'export GOMODCACHE=%q\n' "$gomodcache"
	printf '%s\n' 'case " ${GOFLAGS:-} " in *" -mod=readonly "*) ;; *) export GOFLAGS="${GOFLAGS:+$GOFLAGS }-mod=readonly" ;; esac'
	printf 'export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local\n'
	printf 'export NPM_CONFIG_CACHE=%q npm_config_offline=true\n' "$npmcache"
	printf 'export ADAMIC_TYPESCRIPT_SOURCE=%q\n' "$typescriptSource"
	# The two gate inputs the line published to each box: the cycle ledger's TypeScript and Prettier's fixtures. Both are
	# root's, so a job reads copies of its own (sandboxed_gate_inputs), which also names the ledger's output.
	printf 'export ADAMIC_CYCLE_LEDGER_ROOT=%q\n' "$cycleLedgerSource"
	printf 'export ADAMIC_CSS_FIXTURES=%q\n' "$prettierFixtures"
	# run.sh installs exactly these from the cache, offline: each a directory holding a tracked lockfile.
	printf 'export BLOCK_REPORT_NPM_PROJECTS=%q\n' "$(for lock in $installed; do dirname "$lock"; done | tr '\n' ' ' | sed 's/ $//')"
} > "$prefix/environment.sh.writing"
mv -f "$prefix/environment.sh.writing" "$prefix/environment.sh"

# The submodules are checked again, each checkout's: nothing between the first look and here may have moved them.
submodulesUnmoved "$checkout" "$submodules"
for alsoIndex in "${!alsoCheckouts[@]}"; do
	submodulesUnmoved "${alsoCheckouts[$alsoIndex]}" "${alsoSubmodules[$alsoIndex]}"
done
pieces="$scratch/pieces.tsv"
: > "$pieces"
# piece <name> <path> <what> <Tree|File>: a digest is taken by assignment, so one that fails stops the step.
piece() {
	local digest
	if [ "$4" = Tree ]; then
		digest=$(treeDigest "$2")
	else
		digest=$(sha256sum "$2" | cut -d' ' -f1)
	fi
	printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$digest" >> "$pieces"
}
piece tools "$tools" "go/setup/setup.sh --wasi-sdk's tool directory: Go unless the image had one, clang links, Node 24, tsc, WASI SDK, markdown-width's dependencies" Tree
piece env.sh "$environmentScript" "setup.sh's env.sh, which environment.sh sources" File
case "$goRoot/" in
	"$tools"/*) ;;
	*) piece go "$goRoot" "the Go toolchain go.work runs on, outside tools" Tree ;;
esac
piece clang "$clangPath" "the clang tools/bin/clang resolves to; this digest is of the binary alone" File
case "$markdownDependencies/" in
	/ | "$tools"/*) ;;
	*) piece markdown-width "$markdownDependencies" "go/setup/markdown_width's installed dependencies, outside tools" Tree ;;
esac
piece gomodcache "$gomodcache" "the Go module cache for the workspace's build and tests" Tree
piece npmcache "$npmcache" "the npm cache holding every tracked package-lock.json's tarballs" Tree
[ -z "$npmBin" ] || piece npm "$npmHome" "npm $npmVersion from its pin" Tree
piece typescript-source "$typescriptSource" "$typescriptRepository at $typescriptTag ($typescriptCommit), for ADAMIC_TYPESCRIPT_SOURCE" Tree
piece cycle-ledger-source "$cycleLedgerSource" "$typescriptTag ($typescriptCommit) with upstream's generated diagnostics, for ADAMIC_CYCLE_LEDGER_ROOT" Tree
piece prettier-fixtures "$prettierFixtures" "$prettierRepository at $prettierCommit, sparse to ${prettierSuites[*]}, for ADAMIC_CSS_FIXTURES" Tree
piece environment.sh "$prefix/environment.sh" "what the sealed job sources" File
printf '%s' "$submodules" > "$scratch/submodules.tsv"
# Every commit the prefix serves, a line each, the checkout's first: the commit, its checkout and its submodules' list.
printf '%s\t%s\t%s\n' "$commit" "$checkout" "$scratch/submodules.tsv" > "$scratch/served.tsv"
for alsoIndex in "${!alsoCommits[@]}"; do
	printf '%s' "${alsoSubmodules[$alsoIndex]}" > "$scratch/submodules-also-$((alsoIndex + 1)).tsv"
	printf '%s\t%s\t%s\n' "${alsoCommits[$alsoIndex]}" "${alsoCheckouts[$alsoIndex]}" "$scratch/submodules-also-$((alsoIndex + 1)).tsv" >> "$scratch/served.tsv"
done
python3 -I - "$prefix/manifest.json.writing" "$pieces" "$commit" "$checkout" "$prefix" "$environmentScript" "$prefix/environment.sh" \
	"$goVersion" "$goRoot" "$nodeVersion" "$clangVersion" "$npmVersion" "$wasiSysroot" "$(date -u +%FT%TZ)" "$scratch/submodules.tsv" \
	"$scratch/served.tsv" << 'PYTHON'
import json, sys
(output, pieces, commit, checkout, prefix, env_sh, environment, go, go_root, node, clang, npm, wasi_sysroot,
 laid, submodule_list, served_list) = sys.argv[1:]
def submodules_in(listed):
    return [dict(zip(('path', 'commit'), line.split('\t'))) for line in open(listed).read().splitlines() if line]
submodules = submodules_in(submodule_list)
served = [{'commit': entry[0], 'checkout': entry[1], 'submodules': submodules_in(entry[2])}
          for entry in (line.split('\t') for line in open(served_list).read().splitlines() if line)]
rows = [dict(zip(('name', 'path', 'what', 'sha256'), line.split('\t'))) for line in open(pieces).read().splitlines()]
fields = {'commit': commit, 'checkout': checkout, 'prefix': prefix, 'laid': laid, 'envSh': env_sh,
          'environment': environment, 'goVersion': go, 'goRoot': go_root, 'nodeVersion': node,
          'clangVersion': clang, 'npmVersion': npm, 'wasiSysroot': wasi_sysroot, 'submodules': submodules}
# commits names every commit the prefix serves, the checkout's first, and is written only when an --also adds one: a
# prefix serving the one commit 'commit' names keeps the form environment-writer-test.sh holds it to byte for byte.
if len(served) > 1:
    fields['commits'] = served
fields['pieces'] = rows
fields['digest'] = 'sha256 of `find . -type f | LC_ALL=C sort | xargs sha256sum` run inside a directory; a file\'s own sha256'
with open(output, 'w') as manifest:
    json.dump(fields, manifest, indent=2)
    manifest.write('\n')
PYTHON
mv -f "$prefix/manifest.json.writing" "$prefix/manifest.json"
step "$prefix/manifest.json and $prefix/environment.sh, $(wc -l < "$pieces" | tr -d ' ') pieces"

# Read-only for everyone, the owner too, so the job can't change what the manifest digested. Go's extracted modules
# are read-only already; its download cache and the rest aren't. tools stays as setup.sh made it.
begin readonly
for laid in "$gomodcache" "$npmcache" "$typescriptSource" "$cycleLedgerSource" "$prettierFixtures"; do
	chmod -R a-w "$laid"
done
[ -z "$npmBin" ] || chmod -R a-w "$npmHome"
chmod a-w "$prefix/manifest.json" "$prefix/environment.sh"
chmod go-w "$prefix"
step "gomodcache, npmcache, typescript-source, cycle-ledger-source, prettier-fixtures${npmBin:+, npm} read-only; source $prefix/environment.sh"
