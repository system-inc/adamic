#!/usr/bin/env bash
# Usage: bash verify.sh LANDING_REPO MAIN_REPO PINNED_TYPESCRIPT NEW_RESULT_DIR
# Use an output directory outside both checkouts. Install stage3/api in both
# checkouts and stage3/typescript in the landing checkout from their lockfiles.
# Use the gate toolchain and the pinned, recursively initialized submodules.
# Gates with sealed recipes also require the Loom job environment.
set -uo pipefail
repo=$(realpath "$1")
main=$(realpath "$2")
export ADAMIC_TYPESCRIPT_SOURCE=$(realpath "$3")
mkdir -p "$4"
out=$(realpath "$4")
cd "$repo" || exit 1
export NODE_PATH="$repo/stage3/api/node_modules"
stage=stage3/adapt/40-explicit-any
control="$out/main-tree"
head="$out/head-tree"
owner=./$stage/arrow-function-name.cjs
freshness=test_lane_committed_sanction_matches_full_tree_generation
failed=0

check() {
    label=$1
    shift
    if "$@" > "$out/$label.log" 2>&1; then
        echo "PASS $label"
    else
        echo "FAIL $label (see $out/$label.log)"
        failed=1
    fi
}

apply_trees() {
    (cd "$main" && bash stage3/apply.sh "$control") > "$out/main.apply" 2>&1 &
    local control_job=$!
    bash stage3/apply.sh "$head" > "$out/head.apply" 2>&1 &
    local head_job=$!
    local errors=0
    wait "$control_job" || errors=1
    wait "$head_job" || errors=1
    (( errors == 0 )) && member_check "$head"
}

member_check() {
    node -e '
        const assert = require("node:assert/strict");
        const {plan, rule} = require(process.argv[1]);
        const text = require("node:fs").readFileSync(require("node:path").join(process.argv[2], rule.file), "utf8");
        assert.equal(plan(text).state, "after", "ArrowFunction.name must be optional");
        assert.equal(plan(text).files, 0);
    ' "$owner" "$1"
}

stock_build() {
    local tree=$1
    ln -s "$repo/stage3/typescript/node_modules" "$tree/node_modules" || return
    (cd "$tree" && node "$NODE_PATH/typescript/lib/tsc.js" --build src --pretty false)
}

diagnostics() {
    local base_result=0 head_result=0
    stock_build "$control" > "$out/main.tsc" 2>&1 &
    local control_job=$!
    stock_build "$head" > "$out/head.tsc" 2>&1 &
    local head_job=$!
    wait "$control_job" || base_result=$?
    wait "$head_job" || head_result=$?
    python3 - "$out/main.tsc" "$out/head.tsc" "$base_result" "$head_result" <<'PY'
from collections import Counter
from pathlib import Path
import re
import sys

def diagnostics(name):
    return Counter(line for line in Path(name).read_text().splitlines() if re.search(r'\berror TS\d+:', line))

base, head = map(diagnostics, sys.argv[1:3])
added = head - base
print(f"main diagnostics {base.total()}, head diagnostics {head.total()}, new diagnostics {added.total()}")
for line in added.elements():
    print(line)
sys.exit(bool(added) or any(code not in ('0', '1', '2') for code in sys.argv[3:])
         or any(code != '0' and not items for code, items in zip(sys.argv[3:], (base, head))))
PY
}

bundle() {
    (cd "$1" && node "$repo/stage3/typescript/node_modules/hereby/bin/hereby.js" local)
}

proof() {
    node "$stage/brands-undefined-proof.cjs" "$1" "$2" "$out/proof"
}

api() {
    bundle "$control" > "$out/main.bundle" 2>&1 &
    local control_job=$!
    bundle "$head" > "$out/head.bundle" 2>&1 &
    local head_job=$!
    local errors=0
    wait "$control_job" || errors=1
    wait "$head_job" || errors=1
    (( errors == 0 )) || return 1
    proof arrow-before "$control" && proof arrow-after "$head" &&
        python3 -B stage3/lane/generate-api.py "$ADAMIC_TYPESCRIPT_SOURCE" --output "$out/regenerated.json" &&
        cmp stage3/lane/sanctioned-api.json "$out/regenerated.json" &&
        python3 -c 'import json,sys; assert json.load(open(sys.argv[1]))["diff_lines"].count("+        readonly name?: undefined;\n") == 1' "$out/regenerated.json"
}

replay_adaptation() {
    local replay
    replay=$(mktemp -d "$out/replay.XXXXXX") || return
    git -C "$head" archive refs/stage3/40-explicit-any-after src tests/baselines/reference/api/typescript.d.ts |
        tar -x -C "$replay" || return
    find "$replay" -type f -print0 | sort -z | xargs -0 sha256sum > "$out/replay-before.sha" || return
    node "$stage/adapt.cjs" "$replay" || return
    find "$replay" -type f -print0 | sort -z | xargs -0 sha256sum > "$out/replay-after.sha" || return
    cmp "$out/replay-before.sha" "$out/replay-after.sha"
}

resolved_proof() {
    local restored
    restored=$(mktemp -d "$out/resolved-control.XXXXXX") || return
    cp -a "$head/." "$restored/" || return
    node - "./$stage/resolved-config-brand.cjs" "$restored" <<'JS' || return
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {plan, rule} = require(process.argv[2]);
const file = path.join(process.argv[3], rule.file);
const result = plan(fs.readFileSync(file, 'utf8'), rule.file, true);
assert.equal(result.files, 1);
fs.writeFileSync(file, result.text);
JS
    bundle "$restored" && proof resolved-before "$restored" && proof resolved-after "$head"
}

adaptation_checks() {
    node "$stage/path-components-check.cjs" "$head" &&
        node "$stage/brands-undefined-proof.cjs" audit "$head" "$out/audit" &&
        proof arrow-before "$control" && proof arrow-after "$head" && replay_adaptation && resolved_proof
}

mutants() {
    local plant
    plant=$(mktemp -d "$out/plants.XXXXXX") || return
    local copied="$plant/repo"
    local mutant="$plant/required-name"
    git archive HEAD stage3/adapt stage3/lane stage3/source.json | (mkdir -p "$copied" && tar -x -C "$copied") || return
    mkdir -p "$copied/stage3/api" "$mutant/src/compiler" || return
    ln -s "$NODE_PATH" "$copied/stage3/api/node_modules" || return
    cp "$control/src/compiler/types.ts" "$mutant/src/compiler/types.ts" || return
    python3 - "$copied/$stage" <<'PY' || return
import json, sys
from pathlib import Path
stage = Path(sys.argv[1])
adapter = stage / 'arrow-function-name.cjs'
text = adapter.read_text()
assert text.count('+ rule.after +') == 1
adapter.write_text(text.replace('+ rule.after +', '+ "readonly name: undefined;" +'))
sanctions = stage / 'api-sanctions.json'
rows = json.loads(sanctions.read_text())
kept = [row for row in rows if row['path'] != ['ArrowFunction', 'name']]
assert len(kept) == len(rows) - 1
sanctions.write_text(json.dumps(kept, indent=2) + "\n")
PY
    node -e 'require(process.argv[1]).apply(process.argv[2])' "$copied/$stage/arrow-function-name.cjs" "$mutant" || return
    if member_check "$mutant" > "$out/required-name.log" 2>&1; then return 1; fi
    grep -Fq 'ArrowFunction.name member text drift' "$out/required-name.log" || return
    echo 'Required name rejected by member_check'
    if (cd "$copied" && python3 -B -m unittest discover -s stage3/lane -p test_sanctioned_api_freshness.py) > "$out/removed-sanction.log" 2>&1; then
        return 1
    fi
    grep -F "$freshness" "$out/removed-sanction.log" &&
        grep -F 'sanctioned-api.json differs from full tree generation' "$out/removed-sanction.log"
}

stock_js() {
    node - "$owner" "$head" <<'JS'
const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const {createHash} = require('node:crypto');
const ts = require('typescript');
const {plan, rule} = require(process.argv[2]);
const tree = process.argv[3];
assert.equal(ts.version, '6.0.3');
const after = execFileSync('git', ['-C', tree, 'show',
    'refs/stage3/40-explicit-any-after:' + rule.file], {encoding: 'utf8'});
const reverted = after.replace(rule.after, rule.before);
assert.equal(plan(reverted).state, 'before');
assert.equal(plan(reverted).text, after);
function emit(text) {
    return ts.transpileModule(text, {fileName: rule.file,
        compilerOptions: {target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext}}).outputText;
}
const js = emit(after);
assert.equal(emit(reverted), js);
console.log('TypeScript ' + ts.version + ' JavaScript sha256 ' + createHash('sha256').update(js).digest('hex'));
JS
}

gates() {
    local errors=0
    for gate in format touched-packages-whole compilercensus parallelcensus unit-census-entry unit-census-directory lane-whole-sealed declarations-identical; do
        if bash "cloud/gates/$gate.sh" > "$out/gate-$gate.log" 2>&1; then
            echo "PASS $gate"
        else
            echo "FAIL $gate"
            errors=1
        fi
    done
    if stock_js; then echo 'PASS stock-js-identical'; else echo 'FAIL stock-js-identical'; errors=1; fi
    if mutants; then echo 'VERDICT 2 of 2 red'; else echo 'FAIL adapter-plants-red'; errors=1; fi
    return "$errors"
}

check '1-apply' apply_trees
if (( failed )); then
    for label in 2-stock-tsc 3-api 4-lane 5-adaptation 6-mutants 7-gates; do echo "FAIL $label (apply failed)"; done
    exit 1
fi
check '2-stock-tsc' diagnostics
cat "$out/2-stock-tsc.log"
if (( failed )); then
    for label in 3-api 4-lane 5-adaptation 6-mutants 7-gates; do echo "FAIL $label (stock check failed)"; done
    exit 1
fi
check '3-api' api
check '4-lane' go test -count=1 -timeout 60m ./stage3/lane/...
check '5-adaptation' adaptation_checks
check '6-mutants' mutants
check '7-gates' gates
exit "$failed"
