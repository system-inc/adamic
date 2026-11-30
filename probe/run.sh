#!/usr/bin/env bash
# CLI's copy of Seats' kit (probes/ne169-cut-gates-2320, left as it was): gates 2, 3, 6 and 7 for CLI's builder-state
# head 1cddb5c5 on main c9b9e26f (#qztbxgg), for Compiler's gate 2 before her accept. Only main, the case table and gate
# 6's word moved. The source's header follows.
# Seats, the self-accept tier's gates 2, 3, 6 and 7 for one type-only factory head at its cut (Adamic, Nov 29 on
# #bbssdcy: 13:04:28Z, gates 1 to 6; 13:04:40Z, gate 7; 13:33:42Z, gate 7's wider list), one job a head:
#   bash probe/run.sh ADAPTER
# asked at the head's cut (seats/<adapter>-cut-2320, one signed commit on main 3bdaaaff, unpushed), so HEAD is the cut,
# or HEAD^ with only probe/ added. A copy of probes/factory-typeonly-gates-1410/run.sh (left as it was, its main
# 6929ed40 and its two heads), with main, the case table, gate 6's ruling words and these comments moved to the
# head (Seats, Wave 63 job FM, then Wave 76 job GB); gates.cjs is the source kit's byte for byte. It writes two applied
# tsc trees with stage3/apply.sh, main's and the cut's, each from
# its own `git archive` with its own caches, then:
#   gate 2, stock tsc 0 new diagnostics: stock TypeScript 6.0.3's tsc -p src/compiler --noEmit on both trees (the lane's
#     command), and gates.cjs's one program over every src project's files on both trees; each list compared as a
#     multiset by file, line, code and text, the column dropped (an inserted modifier moves the columns after it);
#   gate 3, JavaScript byte-identical for every file the adaptation touches: the files where the two trees' src differ
#     (diff -rq), each emitted by transpileModule (the lane's form) and by the program's own emit, cmp'd, sha256 printed;
#   gate 6, the adapter's README.md and LEDGER.md at the cut each name the ruling: for this head, Adamic's Nov 29
#     22:23:07Z ruling on #bbssdcy ("169: yes, type-only under Compiler's split"), read as the three strings `Adamic`,
#     `22:23:07Z` and `#yt4k145` in each file (README.md:1 and :18, LEDGER.md:1 at the cut; neither file names
#     `#bbssdcy`, so it isn't read);
#   gate 7, no hatch: gates.cjs counts `as` (with `<T>x`), `!`, `any`, `@ts-` comments, `declare`, overloads, type
#     predicates, `asserts` signatures and method signatures by the AST in each touched file on both trees; no kind goes
#     up, and every head assertion matches a base one in order.
# One VERDICT line a gate, then one for the job. Every node run is bounded by `ulimit -v` and `timeout --signal=KILL`.
# The preamble and the cut check are probes/dynkey-cut-plants-1325/run.sh's; the two sides are
# probes/sites-census-1345/run.sh's side(), each with its own scratch and caches.
# Copied by Seats (Wave 76 job GB) from probes/mapper-cut-gates-1735/run.sh (left as it was), the TypeMapper head's
# kit on main 776b3d36, and moved to family 169's nonempty tuples cut 3c467c77 on main 3bdaaaff: only main, the case
# table, gate 6's words and these lines moved; gates.cjs is that kit's byte for byte.
set -eo pipefail
probe=$(cd -- "$(dirname -- "$0")" && pwd -P)
cd "$(git -C "$probe" rev-parse --show-toplevel)"
repo=$PWD
export TMPDIR="${LOOM_JOB_SCRATCH:-${TMPDIR:-/tmp}}"
source /opt/adamic-block/environment.sh &&
    export TMPDIR="${LOOM_JOB_SCRATCH:-$TMPDIR}" &&
    source cloud/sandboxed-job.sh &&
    sandboxed_repositories &&
    sandboxed_npm stage3/api &&
    sandboxed_typescript_source || exit 1
set -u
shopt -s inherit_errexit

main=c9b9e26fa22555af6508f8c3bf5c0b61b63c2bc8
adapter=${1:-}
# The head: its cut, the files the lane's round found the two applied trees differing in (source-diff.txt), which this
# job measures again, and the words gate 6 reads.
case $adapter in
    99-cli-builder-state-query-fields)
        cut=1cddb5c5db9a46f4128b46590f6e3aa791dd4141
        lane_touched="compiler/builderPublic.ts compiler/types.ts"
        ruling=("#qztbxgg") ;;
    *)
        echo "usage: $0 99-cli-builder-state-query-fields" >&2
        exit 2 ;;
esac
if [[ $(git rev-parse HEAD) != "$cut" ]]; then
    [[ $(git rev-parse --verify HEAD^) == "$cut" ]] &&
        git diff --quiet "$cut" HEAD -- . ':(exclude)probe' || {
        echo "Expected the cut $cut at HEAD or at HEAD^ with only probe/ added" >&2
        exit 2
    }
fi
[[ $(git rev-parse --verify "${cut}^") == "$main" ]] || { echo "FAIL the cut's parent isn't main $main" >&2; exit 2; }
git cat-file -e "${main}^{commit}" || { echo "main $main is not in this clone (ask with --needs History)" >&2; exit 2; }
echo "adapter=$adapter cut=$cut main=$main"

node_minutes=40
node_memory_kib=$((64 * 1024 * 1024))
command -v timeout > /dev/null || { echo "FAIL no timeout command on this box" >&2; exit 2; }
( ulimit -v "$node_memory_kib" ) || { echo "FAIL ulimit -v $node_memory_kib refused on this box" >&2; exit 2; }
# bounded <log> <command...>: the command in its own address space and time, its output whole in the log; its exit.
bounded() {
    local log=$1 rc=0 began=$SECONDS
    shift
    ( ulimit -v "$node_memory_kib" && exec timeout --signal=KILL "${node_minutes}m" "$@" ) > "$log" 2>&1 || rc=$?
    printf '  %s wall_seconds=%s exit=%s\n' "$(basename "$log")" "$((SECONDS - began))" "$rc"
    return "$rc"
}

root=$(mktemp -d "${LOOM_JOB_SCRATCH:-$TMPDIR}/seats-factory-gates.XXXXXX"); root=$(cd "$root" && pwd -P)
modules="$repo/stage3/api/node_modules"
tsc="$modules/typescript/lib/tsc.js"
# side <label> <sha>: that commit's applied tsc tree at $root/<label>/tree, @types/node beside it for its tsconfig.
side() {
    local label=$1 sha=$2 scratch="$root/$1"
    mkdir -p "$scratch/source" "$scratch/tmp"
    git -C "$repo" archive "$sha" | tar -xf - -C "$scratch/source"
    ln -s "$modules" "$scratch/source/stage3/api/node_modules"
    local began=$SECONDS rc=0
    ( cd "$scratch/source" &&
        export TMPDIR="$scratch/tmp" STAGE3_CACHE="$scratch/stage3-cache" ADAMIC_BUILD_CACHE_DIR="$scratch/products" &&
        unset STAGE3_PRODUCT_STORE ADAMIC_BUILD_CACHE_URL GOCACHEPROG &&
        bash stage3/apply.sh "$scratch/tree" ) > "$scratch/apply.log" 2>&1 || rc=$?
    echo "$label apply wall_seconds=$((SECONDS - began)) exit=$rc"
    if (( rc != 0 )); then tail -40 "$scratch/apply.log"; return 1; fi
    ln -s "$modules" "$scratch/tree/node_modules"
}
side base "$main" || { echo "VERDICT FAIL: stage3/apply.sh at main $main"; exit 1; }
side head "$cut" || { echo "VERDICT FAIL: stage3/apply.sh at the cut $cut"; exit 1; }
base_tree="$root/base/tree" head_tree="$root/head/tree"
export GIT_CEILING_DIRECTORIES="$root"
export NODE_PATH="$modules"

# The files the adaptation touches: where the two trees' src differ.
touched=()
while IFS= read -r line; do
    rest=${line#"Files $base_tree/"}
    if [[ $rest != "$line" && $rest == *" and $head_tree/"*" differ" ]]; then
        touched+=("${rest%% and *}")
    else
        echo "FAIL the trees differ by more than file contents: $line"
        touched+=("?")
    fi
done < <(diff -rq "$base_tree/src" "$head_tree/src" || true)
echo "touched: ${touched[*]:-none} (the lane's round: $lane_touched)"
results=()
if (( ${#touched[@]} == 0 )) || [[ " ${touched[*]} " == *" ? "* ]]; then
    echo "VERDICT FAIL: the touched files can't be listed"
    exit 1
fi
[[ ${touched[*]} == "$lane_touched" ]] || echo "NOTE the touched files differ from the lane's round"
for file in "${touched[@]}"; do
    [[ $file == *.ts && $file != *.d.ts ]] || { echo "VERDICT FAIL: $file is not a .ts source"; exit 1; }
done

echo "== gate 2: stock tsc on both trees"
for label in base head; do
    tree="$root/$label/tree"
    rc=0
    ( cd "$tree" && bounded "$root/$label/tsc-compiler.log" node "$tsc" -p src/compiler --noEmit --pretty false ) || rc=$?
    echo "  $label tsc -p src/compiler exit=$rc"
    sed -E 's/\(([0-9]+),[0-9]+\)/(\1)/' "$root/$label/tsc-compiler.log" | grep -E '^[^ ].*error TS[0-9]+' | sort > "$root/$label/tsc-compiler.txt" || true
    bounded "$root/$label/scan.log" node --max-old-space-size=24576 "$probe/gates.cjs" scan "$tree" "$root/$label/out" "${touched[@]}" || {
        cat "$root/$label/scan.log"
        echo "VERDICT FAIL: gates.cjs scan on the $label tree"
        exit 1
    }
    cat "$root/$label/scan.log"
done
gate2=PASS
# comm reads both lists in one byte order, so each is sorted again under LC_ALL=C (gates.cjs sorts in JavaScript's).
for list in tsc-compiler.txt out/src-diagnostics.txt; do
    for label in base head; do LC_ALL=C sort "$root/$label/$list" > "$root/$label/$(basename "$list").sorted"; done
    a="$root/base/$(basename "$list").sorted" b="$root/head/$(basename "$list").sorted"
    new=$(LC_ALL=C comm -13 "$a" "$b" | wc -l | tr -d ' ')
    gone=$(LC_ALL=C comm -23 "$a" "$b" | wc -l | tr -d ' ')
    echo "  $list: base $(wc -l < "$a" | tr -d ' '), head $(wc -l < "$b" | tr -d ' '), new $new, gone $gone"
    if (( new > 0 )); then
        gate2=FAIL
        LC_ALL=C comm -13 "$a" "$b" | head -50 | sed 's/^/  NEW /'
    fi
    (( gone == 0 )) || LC_ALL=C comm -23 "$a" "$b" | head -20 | sed 's/^/  GONE /'
done
results+=("$gate2")
echo "VERDICT gate 2 $gate2: stock tsc 6.0.3 on the applied trees, 0 new diagnostics wanted (tsc -p src/compiler, and every src project in one program)"

echo "== gate 3: the touched files' JavaScript, base against head"
gate3=PASS
for file in "${touched[@]}"; do
    js=${file%.ts}.js
    for form in transpile emit; do
        a="$root/base/out/$form/$js" b="$root/head/out/$form/$js"
        if [[ -f $a && -f $b ]] && cmp -s "$a" "$b"; then state=identical; else state=DIFFERS; gate3=FAIL; fi
        printf '  %s %s %s base %s head %s\n' "$form" "$js" "$state" \
            "$(sha256sum "$a" 2> /dev/null | cut -c1-64)" "$(sha256sum "$b" 2> /dev/null | cut -c1-64)"
        [[ $state == identical ]] || diff "$a" "$b" | head -40 | sed 's/^/    /' || true
    done
done
results+=("$gate3")
echo "VERDICT gate 3 $gate3: JavaScript byte-identical for ${#touched[@]} touched files (transpileModule and the program's emit)"

echo "== gate 6: the README and the ledger line name the ruling"
gate6=PASS
for file in README.md LEDGER.md; do
    for word in "${ruling[@]}"; do
        if grep -qF -e "$word" "$repo/stage3/adapt/$adapter/$file"; then
            echo "  $file names $word"
        else
            echo "  $file MISSING $word"
            gate6=FAIL
        fi
    done
done
results+=("$gate6")
echo "VERDICT gate 6 $gate6: stage3/adapt/$adapter/README.md and LEDGER.md each name ${ruling[*]}"

echo "== gate 7: the hatch kinds by the AST, base against head"
gate7=PASS
bounded "$root/hatches.log" node "$probe/gates.cjs" compare "$root/base/out" "$root/head/out" "${touched[@]}" || gate7=FAIL
cat "$root/hatches.log"
results+=("$gate7")
echo "VERDICT gate 7 $gate7: no hatch kind up and no new or changed assertion in ${#touched[@]} touched files"

passed=0
for result in "${results[@]}"; do
    if [[ $result == PASS ]]; then passed=$((passed + 1)); fi
done
if (( passed == ${#results[@]} )); then
    echo "VERDICT PASS: $adapter cut ${cut:0:8} on main ${main:0:8}, gates 2, 3, 6 and 7, $passed of ${#results[@]}"
    exit 0
fi
echo "VERDICT FAIL: $adapter cut ${cut:0:8} on main ${main:0:8}, gates 2, 3, 6 and 7, $passed of ${#results[@]} passed"
exit 1
