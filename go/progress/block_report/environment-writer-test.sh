#!/usr/bin/env bash
# Proves what go/progress/block_report/environment.sh writes and checks. Each block is read out of environment.sh, by its own
# first and last lines or by its function's name, and run in a fresh bash under set -euo pipefail with stand-ins for
# what the steps before it set, git and go among them, in a scratch directory, so nothing is laid or fetched:
#   - the environment.sh it writes for the sealed job to source: a TMPDIR the job was handed outlives setup.sh's
#     env.sh, a job with none still gets env.sh's /tmp/adamic-gate, and sourcing it under set -euo pipefail leaves the
#     shell running with no helper variable behind (Jobs on #system_loom_jobs, Nov 22);
#   - its manifest.json: with no --also, byte for byte what the one-commit writer below writes from the same inputs,
#     and with --also, a commits list naming the checkout's commit and then the --also one;
#   - its --also checks: a distinct --also is taken, and one at a commit already served or on another toolchain refuses;
#   - its Go graphs: each of an --also checkout's three is downloaded and then loaded with GOPROXY=off from its own
#     directories, as the checkout's are;
#   - its gate inputs, with real git over stand-in repositories and a stand-in node: the cycle ledger's TypeScript is a
#     copy of typescript-source at the ledger test's pin with the generated diagnostics, the source left without them,
#     and a ledger pin other than source.json's refuses; Prettier's fixtures are fetched at corpus_files' pin, sparse
#     to the three suites, and a pin the repository doesn't hold refuses; the environment.sh it writes exports both.
# Each mutant is environment.sh with one edit, and must turn its named check red: restore-deleted (the TMPDIR restore
# deleted) fails "(a)", one-commit-writes-commits (a manifest with no --also writing commits) fails "(h)", also-dropped
# (the commits list leaving the --also out) fails "(i)", also-unproved (offlineLoad skipping each --also step) fails
# "(n)", generated-in-place (the diagnostics generated in typescript-source) fails "(q)", and sparse-dropped (the
# fixtures checked out whole) fails "(s)".
# Run it from the repository root on a Linux box, never on a Mac: bash go/progress/block_report/environment-writer-test.sh
set -euo pipefail
repository=$(cd "$(dirname "$0")/../../.." && pwd)
writer="$repository/go/progress/block_report/environment.sh"
work=$(mktemp -d /tmp/environment-writer-test.XXXXXX)
# Only this run's own mktemp scratch is ever removed whole.
trap 'case "$work" in /tmp/environment-writer-test.?*) rm -rf -- "$work" ;; esac' EXIT
failures=0

# The writer block's own first and last lines, as environment.sh spells them.
first='begin manifest'
last='mv -f "$prefix/environment.sh.writing" "$prefix/environment.sh"'

# between <file> <first> <last>: the lines from first to last, and a failure unless both are there.
between() {
	awk -v first="$2" -v last="$3" '$0 == first, $0 == last { print; if ($0 == last) found = 1 } END { exit found ? 0 : 1 }' "$1"
}

# definition <file> <name>: the function's definition, from its own `<name>() {` line to the first line that is `}`
# alone, and a failure unless it's there.
definition() {
	awk -v opening="$2() {" '$0 == opening { inside = 1 } inside { print } inside && $0 == "}" { found = 1; exit } END { exit found ? 0 : 1 }' "$1"
}

# writerBlock <environment.sh>: its writer block, from first to last.
writerBlock() {
	between "$1" "$first" "$last"
}

# produce <environment.sh> <directory>: that file's writer block run in a fresh bash under set -euo pipefail, with
# stand-ins for what the steps before it set, leaving what it wrote at <directory>/prefix/environment.sh. The stand-in
# env.sh does what write-env.sh's does to TMPDIR.
produce() {
	local directory=$2
	mkdir -p "$directory/prefix" "$directory/tools" "$directory/go/bin" "$directory/gomodcache" "$directory/npmcache" \
		"$directory/typescript-source" "$directory/cycle-ledger-source" "$directory/prettier-fixtures" || return 1
	writerBlock "$1" > "$directory/block.sh" || { echo "FAIL: $1 has no writer block from '$first' to '$last'"; return 1; }
	printf '%s\n' 'export TMPDIR=/tmp/adamic-gate' > "$directory/tools/env.sh"
	printf '#!/bin/sh\n' > "$directory/go/bin/go"
	chmod 755 "$directory/go/bin/go"
	env -i PATH="$PATH" commit=0123456789abcdef0123456789abcdef01234567 prefix="$directory/prefix" \
		environmentScript="$directory/tools/env.sh" goRoot="$directory/go" gomodcache="$directory/gomodcache" \
		npmcache="$directory/npmcache" typescriptSource="$directory/typescript-source" installed="" npmBin="" \
		cycleLedgerSource="$directory/cycle-ledger-source" prettierFixtures="$directory/prettier-fixtures" \
		bash -c 'set -euo pipefail; begin() { :; }; source "$0"' "$directory/block.sh" || { echo "FAIL: the writer block in $1 failed"; return 1; }
	[ -r "$directory/prefix/environment.sh" ] || { echo "FAIL: the writer block in $1 wrote no environment.sh"; return 1; }
}

# observe <environment.sh> <script> [<name>=<value> ...]: what a fresh bash holding only PATH and those variables
# prints, stderr too, when it sources the file under set -euo pipefail and then runs the script. A shell the file
# ends prints none of what the script would.
observe() {
	local produced=$1 script=$2
	shift 2
	env -i PATH="$PATH" "$@" bash -c "set -euo pipefail; source \"\$0\"; $script" "$produced" 2>&1
}

# expect <label> <wanted> <got>
expect() {
	if [ "$3" = "$2" ]; then echo "ok: $1"; else echo "FAIL: $1: wanted '$2', got '$3'"; failures=$((failures + 1)); fi
}

real="$work/real"
produce "$writer" "$real" || exit 1
produced="$real/prefix/environment.sh"
tmpdir='printf %s "$TMPDIR"'

expect "(a) a TMPDIR the job was handed stays" /tmp/job-own "$(observe "$produced" "$tmpdir" TMPDIR=/tmp/job-own)"
expect "(b) with no TMPDIR, env.sh's /tmp/adamic-gate stands" /tmp/adamic-gate "$(observe "$produced" "$tmpdir")"
expect "(f) the shell survives sourcing it twice under set -euo pipefail" survived \
	"$(observe "$produced" 'source "$0"; echo survived' TMPDIR=/tmp/job-own)"
expect "(g) no helper variable is left behind" "" "$(observe "$produced" 'compgen -v blockEnvironment || true')"
expect "(u) it exports the cycle ledger's TypeScript and Prettier's fixtures, the prefix's" \
	"$real/cycle-ledger-source $real/prettier-fixtures" \
	"$(observe "$produced" 'printf "%s %s" "$ADAMIC_CYCLE_LEDGER_ROOT" "$ADAMIC_CSS_FIXTURES"')"

# The mutant: a copy of environment.sh with the restore line deleted, its block produced in its own directory. An edit
# that changes nothing fails loudly, so a mutant that no longer applies can't pass as red.
mutant="$work/restore-deleted"
sed '/export TMPDIR="\$blockEnvironmentTemporary"/d' "$writer" > "$mutant.sh"
if cmp -s "$writer" "$mutant.sh"; then
	echo "FAIL: mutant restore-deleted: the edit changed nothing in environment.sh"
	failures=$((failures + 1))
elif produce "$mutant.sh" "$mutant"; then
	# A mutant shell that dies is red too, so its status mustn't end this one.
	got=$(observe "$mutant/prefix/environment.sh" "$tmpdir" TMPDIR=/tmp/job-own) || true
	if [ "$got" != /tmp/job-own ]; then
		echo "ok: mutant restore-deleted fails (a) (got '$got')"
	else
		echo "FAIL: mutant restore-deleted passes (a)"
		failures=$((failures + 1))
	fi
else
	failures=$((failures + 1))
fi

# The manifest block's own first and last lines, as environment.sh spells them.
manifestFirst='printf '\''%s'\'' "$submodules" > "$scratch/submodules.tsv"'
manifestLast='mv -f "$prefix/manifest.json.writing" "$prefix/manifest.json"'

# The one-commit writer: the manifest block as it writes a prefix serving one commit, kept here whole so a prefix laid
# with no --also is held to its form byte for byte. It changes only when that form changes on purpose.
oneCommitWriter="$work/one-commit-writer.sh"
cat > "$oneCommitWriter" << 'WRITER'
printf '%s' "$submodules" > "$scratch/submodules.tsv"
python3 -I - "$prefix/manifest.json.writing" "$pieces" "$commit" "$checkout" "$prefix" "$environmentScript" "$prefix/environment.sh" \
	"$goVersion" "$goRoot" "$nodeVersion" "$clangVersion" "$npmVersion" "$wasiSysroot" "$(date -u +%FT%TZ)" "$scratch/submodules.tsv" << 'PYTHON'
import json, sys
(output, pieces, commit, checkout, prefix, env_sh, environment, go, go_root, node, clang, npm, wasi_sysroot,
 laid, submodule_list) = sys.argv[1:]
submodules = [dict(zip(('path', 'commit'), line.split('\t'))) for line in open(submodule_list).read().splitlines() if line]
rows = [dict(zip(('name', 'path', 'what', 'sha256'), line.split('\t'))) for line in open(pieces).read().splitlines()]
with open(output, 'w') as manifest:
    json.dump({'commit': commit, 'checkout': checkout, 'prefix': prefix, 'laid': laid, 'envSh': env_sh,
               'environment': environment, 'goVersion': go, 'goRoot': go_root, 'nodeVersion': node,
               'clangVersion': clang, 'npmVersion': npm, 'wasiSysroot': wasi_sysroot, 'submodules': submodules,
               'pieces': rows,
               'digest': 'sha256 of `find . -type f | LC_ALL=C sort | xargs sha256sum` run inside a directory; a file\'s own sha256'},
              manifest, indent=2)
    manifest.write('\n')
PYTHON
mv -f "$prefix/manifest.json.writing" "$prefix/manifest.json"
WRITER

primaryCommit=0123456789abcdef0123456789abcdef01234567
alsoCommit=89abcdef0123456789abcdef0123456789abcdef

# manifestOf <script> <directory> [<also commit> ...]: the script's manifest block run in the directory with the same
# stand-ins every time, the clock's among them, and an --also checkout at each commit named, leaving what it wrote at
# <directory>/prefix/manifest.json.
manifestOf() {
	local script=$1 directory=$2
	shift 2
	mkdir -p "$directory/prefix" "$directory/scratch" || return 1
	between "$script" "$manifestFirst" "$manifestLast" > "$directory/block.sh" ||
		{ echo "FAIL: $script has no manifest block from '$manifestFirst' to '$manifestLast'"; return 1; }
	printf 'tools\t/opt/adamic-block/tools\tthe tool directory\t%064d\n' 0 > "$directory/pieces.tsv"
	(
		scratch="$directory/scratch" prefix="$directory/prefix" pieces="$directory/pieces.tsv" commit=$primaryCommit
		checkout=/build/adamic environmentScript=/opt/adamic-block/tools/env.sh goRoot=/opt/adamic-block/tools/go
		goVersion="go version go1.27.1 linux/amd64" nodeVersion=v24.11.1 clangVersion="clang version 20.1.8"
		npmVersion=11.6.2 wasiSysroot=/opt/adamic-block/tools/wasi-sysroot
		submodules=$'libraries/cohere\t1111111111111111111111111111111111111111\nlibraries/cohere/TypeScript\t2222222222222222222222222222222222222222\n'
		alsoCheckouts=()
		alsoCommits=()
		alsoSubmodules=()
		for also in "$@"; do
			alsoCheckouts+=("/build/adamic-$also")
			alsoCommits+=("$also")
			alsoSubmodules+=($'libraries/cohere\t3333333333333333333333333333333333333333\nlibraries/cohere/TypeScript\t4444444444444444444444444444444444444444\n')
		done
		declare -p scratch prefix pieces commit checkout environmentScript goVersion goRoot nodeVersion clangVersion \
			npmVersion wasiSysroot submodules alsoCheckouts alsoCommits alsoSubmodules
	) > "$directory/stand-ins.sh"
	env -i PATH="$PATH" bash -c 'set -euo pipefail; date() { echo 2026-12-04T00:00:00Z; }; source "$1"; source "$2"' manifest \
		"$directory/stand-ins.sh" "$directory/block.sh" > "$directory/output" 2>&1 ||
		{ echo "FAIL: the manifest block in $script failed: $(tail -n 3 "$directory/output" | tr '\n' ' ')"; return 1; }
	[ -r "$directory/prefix/manifest.json" ] || { echo "FAIL: the manifest block in $script wrote no manifest.json"; return 1; }
}

# oneCommitForm <script> <directory>: "same" when the script's manifest block with no --also writes the one-commit
# writer's manifest byte for byte. Each lays into a prefix of its own, which the manifest names, so each one's own
# prefix path is read as one word before the bytes are compared; every other byte must match.
oneCommitForm() {
	manifestOf "$1" "$2/script" && manifestOf "$oneCommitWriter" "$2/one-commit" || return 0
	sed "s#$2/script/prefix#<prefix>#g" "$2/script/prefix/manifest.json" > "$2/script.json"
	sed "s#$2/one-commit/prefix#<prefix>#g" "$2/one-commit/prefix/manifest.json" > "$2/one-commit.json"
	if cmp -s "$2/script.json" "$2/one-commit.json"; then echo same; else echo differs; fi
}

# servedCommits <script> <directory>: the commits the manifest's commits list names, in order, with one --also.
servedCommits() {
	manifestOf "$1" "$2" "$alsoCommit" || return 0
	python3 -I -c 'import json, sys; print(" ".join(entry["commit"] for entry in json.load(open(sys.argv[1])).get("commits", [])))' "$2/prefix/manifest.json"
}

expect "(h) with no --also, the manifest is the one-commit writer's byte for byte" same "$(oneCommitForm "$writer" "$work/form-real")"
expect "(i) with --also, the commits list names the checkout's commit, then the --also one" "$primaryCommit $alsoCommit" \
	"$(servedCommits "$writer" "$work/served-real")"

# The stand-in git, as `git -C <checkout> <verb> ...` asks it: a checkout's HEAD from its head file, a clean tree, and
# cohere and its TypeScript submodule laid at their gitlinks.
cat > "$work/stand-in-git.sh" << 'GIT'
git() {
	case "$3" in
		rev-parse) cat "$2/head" ;;
		status) ;;
		submodule) printf ' %s libraries/cohere (heads/main)\n %s libraries/cohere/TypeScript (v5.9.3)\n' 1111111111111111111111111111111111111111 2222222222222222222222222222222222222222 ;;
		*) echo "stand-in git: no answer for $*" >&2; return 1 ;;
	esac
}
GIT

# standInCheckout <name> <commit> <toolchain>: a stand-in adamic checkout under $work/checkouts, its HEAD in the file the
# stand-in git reads, its go.mod pinning the toolchain, and cohere's TypeScript submodule at
# libraries/cohere/TypeScript.
standInCheckout() {
	local directory="$work/checkouts/$1"
	mkdir -p "$directory/go/setup" "$directory/libraries/cohere/TypeScript"
	printf '%s\n' "$2" > "$directory/head"
	printf 'module github.com/system-inc/adamic\n\ngo 1.27\n\ntoolchain %s\n' "$3" > "$directory/go.mod"
	printf '%s\n' 'cohere_typescript_path() { printf "%s\n" TypeScript; }' > "$directory/go/setup/cohere-typescript-path.sh"
}
standInCheckout primary "$primaryCommit" go1.27.1
standInCheckout also "$alsoCommit" go1.27.1
standInCheckout at-primary "$primaryCommit" go1.27.1
standInCheckout other-go fedcba9876543210fedcba9876543210fedcba98 go1.27.2

# checkedAlsos <script> <directory> <checkout name> ...: what the script's checkAlso says of each stand-in checkout
# named, in turn, beside the stand-in checkout primary: "passed" for each it takes, then the words of one it refuses.
checkedAlsos() {
	local script=$1 directory=$2 name
	shift 2
	mkdir -p "$directory" || return 0
	: > "$directory/checks.sh"
	for name in checkCheckout checkSubmodules checkAlso; do
		definition "$script" "$name" >> "$directory/checks.sh" || { echo "FAIL: $script defines no $name"; return 0; }
	done
	env -i PATH="$PATH" bash -c '
		set -euo pipefail
		source "$1"
		source "$2"
		log="$3/log" checkouts=$4 checkout="$4/primary"
		commit=$(cat "$checkout/head")
		alsoCommits=()
		alsoSubmodules=()
		alsoTypeScripts=()
		shift 4
		for name in "$@"; do
			checkAlso "$checkouts/$name"
			echo passed
		done' checks "$work/stand-in-git.sh" "$directory/checks.sh" "$directory" "$work/checkouts" "$@" 2>&1 |
		tr '\n' ' ' | sed 's/ $//'
}

expect "(j) an --also at another commit on the checkout's toolchain is taken" passed \
	"$(checkedAlsos "$writer" "$work/checks-taken" also)"
expect "(k) a second --also at a commit the first names refuses" \
	"passed block-env: --also $work/checkouts/also is at $alsoCommit, a commit another --also names already" \
	"$(checkedAlsos "$writer" "$work/checks-duplicate" also also)"
expect "(l) an --also at the checkout's own commit refuses" \
	"block-env: --also $work/checkouts/at-primary is at $primaryCommit, the checkout's own commit" \
	"$(checkedAlsos "$writer" "$work/checks-at-primary" at-primary)"
expect "(m) an --also whose go.mod pins another toolchain refuses" \
	"block-env: --also $work/checkouts/other-go's go.mod pins the toolchain go1.27.2, and the checkout's pins go1.27.1: one prefix has one Go" \
	"$(checkedAlsos "$writer" "$work/checks-other-go" other-go)"

# The Go modules steps' own first and last lines, as environment.sh spells them: the checkout's goGraphs and then the
# loop over the --also checkouts.
goFirst='export GOPROXY="https://proxy.golang.org|direct"'
goLast='done'

# The stand-in go: a line to $standInCalls for each call, tab-separated, of its directory under $standInRoots, its
# GOPROXY, its GOWORK and its arguments, and go.work's modules for `go work edit -json`, as each go.work uses them:
# adamic's root for a checkout, and ./tools and ./tsc for libraries/cohere/TypeScript.
cat > "$work/stand-in-go.sh" << 'GO'
go() {
	printf '%s\t%s\t%s\t%s\n' "${PWD#"$standInRoots"/}" "${GOPROXY:-}" "${GOWORK:-}" "$*" >> "$standInCalls"
	case "$*:$PWD" in
		"work edit -json:"*/TypeScript) printf '%s\n' '{"Use": [{"DiskPath": "./tools"}, {"DiskPath": "./tsc"}]}' ;;
		"work edit -json:"*) printf '%s\n' '{"Use": [{"DiskPath": "."}]}' ;;
	esac
}
GO

# goCalls <script> <directory>: the script's Go modules steps, with its offlineLoad and goGraphs, run with the stand-in
# go for a checkout and one --also checkout under <directory>/roots, leaving each call go took in <directory>/calls.
goCalls() {
	local script=$1 directory=$2 root
	for root in primary also; do
		mkdir -p "$directory/roots/$root/libraries/cohere/TypeScript/tools" "$directory/roots/$root/libraries/cohere/TypeScript/tsc" || return 1
	done
	{ definition "$script" offlineLoad && definition "$script" goGraphs && between "$script" "$goFirst" "$goLast"; } > "$directory/graphs.sh" ||
		{ echo "FAIL: $script has no offlineLoad, goGraphs, or Go modules steps from '$goFirst' to '$goLast'"; return 1; }
	: > "$directory/calls"
	env -i PATH="$PATH" standInRoots="$directory/roots" standInCalls="$directory/calls" bash -c '
		set -euo pipefail
		source "$1"
		begin() { stepName=$1; }
		step() { :; }
		log=/dev/null gomodcache=/opt/adamic-block/gomodcache checkout="$standInRoots/primary" cohereTypeScript=libraries/cohere/TypeScript
		alsoCheckouts=("$standInRoots/also")
		alsoTypeScripts=(libraries/cohere/TypeScript)
		source "$2"' graphs "$work/stand-in-go.sh" "$directory/graphs.sh" > "$directory/output" 2>&1 ||
		{ echo "FAIL: the Go modules steps in $script failed: $(tail -n 3 "$directory/output" | tr '\n' ' ')"; return 1; }
}

# loadedOffline <directory> <root>: each directory under the root that go listed with GOPROXY=off, in order.
loadedOffline() {
	awk -F'\t' -v root="$2" '($1 == root || index($1, root "/") == 1) && $2 == "off" && $4 == "list -deps -test ./..." { print $1 }' "$1/calls" |
		tr '\n' ' ' | sed 's/ $//'
}

# downloaded <directory> <root>: each go mod download under the root, in order, and GOWORK=off where it was set.
downloaded() {
	awk -F'\t' -v root="$2" '($1 == root || index($1, root "/") == 1) && $4 ~ /^mod download/ { printf "%s%s: %s%s", separator, $1, ($3 == "off" ? "GOWORK=off " : ""), $4; separator = "; " }' "$1/calls"
}

# alsoLoadedOffline <script> <directory>: the --also checkout's graphs go listed with the network refused.
alsoLoadedOffline() {
	goCalls "$1" "$2" || return 0
	loadedOffline "$2" also
}

# (o) and (p) read the calls (n)'s run left.
expect "(n) each --also graph is loaded with GOPROXY=off from its own directory" \
	"also also/libraries/cohere also/libraries/cohere/TypeScript/tools also/libraries/cohere/TypeScript/tsc" "$(alsoLoadedOffline "$writer" "$work/graphs-real")"
expect "(o) each of the checkout's graphs is loaded with GOPROXY=off from its own directory" \
	"primary primary/libraries/cohere primary/libraries/cohere/TypeScript/tools primary/libraries/cohere/TypeScript/tsc" "$(loadedOffline "$work/graphs-real" primary)"
expect "(p) each --also graph is downloaded as the checkout's are" \
	"also: GOWORK=off mod download all; also/libraries/cohere: mod download; also/libraries/cohere/TypeScript: mod download" \
	"$(downloaded "$work/graphs-real" also)"

# mutantFails <name> <label> <wanted> <check> <edit>: environment.sh through the edit, a function from stdin to stdout,
# must differ from environment.sh and turn the check red: the check, run on the mutant in its own directory, gives
# something other than wanted. An edit that changes nothing fails loudly, so a mutant that no longer applies can't pass
# as red.
mutantFails() {
	local name=$1 label=$2 wanted=$3 check=$4 edit=$5 got
	"$edit" < "$writer" > "$work/$name.sh"
	if cmp -s "$writer" "$work/$name.sh"; then
		echo "FAIL: mutant $name: the edit changed nothing in environment.sh"
		failures=$((failures + 1))
		return 0
	fi
	got=$("$check" "$work/$name.sh" "$work/$name") || true
	if [ "$got" != "$wanted" ]; then
		echo "ok: mutant $name fails $label (got '$got')"
	else
		echo "FAIL: mutant $name passes $label"
		failures=$((failures + 1))
	fi
}

# The mutants' edits, each from environment.sh on stdin to the mutant on stdout.
oneCommitWritesCommits() { sed 's/^if len(served) > 1:$/if served:/'; }
alsoDropped() { grep -vF '"${alsoCommits[$alsoIndex]}"'; }
alsoUnproved() { awk '{ print } $0 == "offlineLoad() {" { print "\tcase \"$stepName\" in also-*) return 0 ;; esac" }'; }
generatedInPlace() { sed 's#(cd "$staged" \&\& node#(cd "$typescriptSource" \&\& node#'; }
sparseDropped() { grep -vF 'config core.sparseCheckout true'; }

# gitStandIn: git with no configuration of the machine's, and an identity and clock of its own.
gitStandIn() {
	env -i PATH="$PATH" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=test \
		GIT_AUTHOR_EMAIL=test@example.invalid GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid \
		GIT_AUTHOR_DATE=2000-01-01T00:00:00Z GIT_COMMITTER_DATE=2000-01-01T00:00:00Z git "$@"
}

# inputsRepository <directory> <file>...: a repository at <directory> holding each file, committed, and its commit.
inputsRepository() {
	local directory=$1 file
	shift
	mkdir -p "$directory"
	gitStandIn init -q "$directory"
	for file in "$@"; do
		mkdir -p "$directory/$(dirname "$file")"
		printf '%s\n' "$file" > "$directory/$file"
	done
	gitStandIn -C "$directory" add -A
	gitStandIn -C "$directory" commit -q -m inputs
	gitStandIn -C "$directory" rev-parse HEAD
}

# pinnedCheckout <name> <file> <line>: a stand-in checkout under $work/inputs/checkouts holding file with the one line,
# as the pin's reader reads it, and its path.
pinnedCheckout() {
	local directory="$work/inputs/checkouts/$1"
	mkdir -p "$directory/$(dirname "$2")"
	printf '%s\n' "$3" > "$directory/$2"
	printf '%s\n' "$directory"
}

typescriptStandIn="$work/inputs/typescript-source"
typescriptPin=$(inputsRepository "$typescriptStandIn" scripts/processDiagnosticMessages.mjs \
	src/compiler/diagnosticMessages.json src/tsc/tsc.ts)
ledgerTest=go/compiler/lower/cycle_ledger/ledger_test.go
ledgerAtPin=$(pinnedCheckout ledger-at-pin "$ledgerTest" \
	"	if outputError != nil || strings.TrimSpace(string(pin)) != \"$typescriptPin\" {")
otherPin=0000000000000000000000000000000000000000
ledgerElsewhere=$(pinnedCheckout ledger-elsewhere "$ledgerTest" \
	"	if outputError != nil || strings.TrimSpace(string(pin)) != \"$otherPin\" {")

# laidLedger <environment.sh> <directory> <checkout>: what the script's layCycleLedgerSource lays from a copy of the
# stand-in TypeScript source for the checkout, with a stand-in node that writes the two generated files where it runs:
# the laid copy's src/compiler, the source's after, and the copy's commit; or the words it refuses with.
laidLedger() {
	local script=$1 directory=$2 checkout=$3
	mkdir -p "$directory/prefix" "$directory/scratch" || return 0
	definition "$script" layCycleLedgerSource > "$directory/lay.sh" || { echo "FAIL: $script defines no layCycleLedgerSource"; return 0; }
	cp -a "$typescriptStandIn" "$directory/typescript-source"
	env -i PATH="$PATH" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 bash -c '
		set -euo pipefail
		node() {
			[ "$1" = scripts/processDiagnosticMessages.mjs ] || return 1
			: > src/compiler/diagnosticInformationMap.generated.ts
			: > src/compiler/diagnosticMessages.generated.json
		}
		source "$1"
		log="$2/log" scratch="$2/scratch" checkout=$3 typescriptSource="$2/typescript-source" typescriptCommit=$4
		cycleLedgerSource="$2/prefix/cycle-ledger-source"
		layCycleLedgerSource
		echo "$(ls "$cycleLedgerSource/src/compiler" | tr "\n" " ")| source: $(ls "$typescriptSource/src/compiler" | tr "\n" " ")| $(git -C "$cycleLedgerSource" rev-parse HEAD)"
	' lay "$directory/lay.sh" "$directory" "$checkout" "$typescriptPin" 2>&1 | tr '\n' ' ' | sed 's/ *$//'
}

ledgerLaid="diagnosticInformationMap.generated.ts diagnosticMessages.generated.json diagnosticMessages.json | source: diagnosticMessages.json | $typescriptPin"
ledgerAtThePin() { laidLedger "$1" "$2" "$ledgerAtPin"; }
expect "(q) the cycle ledger's TypeScript is a copy at the pin with the generated diagnostics, the source left without them" \
	"$ledgerLaid" "$(ledgerAtThePin "$writer" "$work/ledger-real")"
expect "(r) a ledger pin other than source.json's refuses" \
	"block-env: go/compiler/lower/cycle_ledger pins TypeScript at '$otherPin', and adamic/language/source.json at $typescriptPin: the image lays one TypeScript" \
	"$(laidLedger "$writer" "$work/ledger-elsewhere" "$ledgerElsewhere")"

prettierStandIn="$work/inputs/prettier.git"
prettierPin=$(inputsRepository "$work/inputs/prettier" tests/format/css/a.css tests/format/scss/a.scss \
	tests/format/less/a.less tests/format/js/a.js package.json)
gitStandIn clone -q --bare "$work/inputs/prettier" "$prettierStandIn"
gitStandIn -C "$prettierStandIn" config uploadpack.allowReachableSHA1InWant true
corpusFiles=go/tests/helpers/corpus_files/files.go
prettierAtPin=$(pinnedCheckout prettier-at-pin "$corpusFiles" "const PrettierCommit = \"$prettierPin\"")
prettierAbsent=$(pinnedCheckout prettier-absent "$corpusFiles" "const PrettierCommit = \"$otherPin\"")

# laidPrettier <environment.sh> <directory> <checkout>: what the script's layPrettierFixtures lays from the stand-in
# Prettier repository, reached by file:// as a remote is, for the checkout: the laid commit and every file checked out;
# or the words it refuses with.
laidPrettier() {
	local script=$1 directory=$2 checkout=$3
	mkdir -p "$directory/prefix" "$directory/scratch" || return 0
	{ definition "$script" layPrettierFixtures && grep -x 'prettierSuites=(.*)' "$script"; } > "$directory/lay.sh" ||
		{ echo "FAIL: $script defines no layPrettierFixtures or prettierSuites"; return 0; }
	env -i PATH="$PATH" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 bash -c '
		set -euo pipefail
		source "$1"
		log="$2/log" scratch="$2/scratch" checkout=$3 prettierRepository="file://$4"
		prettierFixtures="$2/prefix/prettier-fixtures"
		layPrettierFixtures
		echo "$(git -C "$prettierFixtures" rev-parse HEAD) | $(cd "$prettierFixtures" && find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | tr "\n" " ")"
	' lay "$directory/lay.sh" "$directory" "$checkout" "$prettierStandIn" 2>&1 | tr '\n' ' ' | sed 's/ *$//'
}

prettierLaid="$prettierPin | ./tests/format/css/a.css ./tests/format/less/a.less ./tests/format/scss/a.scss"
prettierAtThePin() { laidPrettier "$1" "$2" "$prettierAtPin"; }
expect "(s) Prettier's fixtures are fetched at the pin, sparse to the three suites" "$prettierLaid" \
	"$(prettierAtThePin "$writer" "$work/prettier-real")"
expect "(t) a pin the repository doesn't hold refuses" \
	"block-env: fetching $otherPin from file://$prettierStandIn failed" \
	"$(laidPrettier "$writer" "$work/prettier-absent" "$prettierAbsent")"

mutantFails one-commit-writes-commits "(h)" same oneCommitForm oneCommitWritesCommits
mutantFails also-dropped "(i)" "$primaryCommit $alsoCommit" servedCommits alsoDropped
mutantFails also-unproved "(n)" "also also/libraries/cohere also/libraries/cohere/TypeScript/tools also/libraries/cohere/TypeScript/tsc" alsoLoadedOffline alsoUnproved
mutantFails generated-in-place "(q)" "$ledgerLaid" ledgerAtThePin generatedInPlace
mutantFails sparse-dropped "(s)" "$prettierLaid" prettierAtThePin sparseDropped

[ "$failures" = 0 ] && echo "environment-writer: all checks passed" || { echo "environment-writer: $failures failed"; exit 1; }
