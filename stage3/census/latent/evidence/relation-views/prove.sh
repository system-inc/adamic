#!/usr/bin/env bash
# Run from a checkout with the pinned cohere and TypeScript submodules initialized.
set -uo pipefail

evidence=$(cd "$(dirname "$0")" && pwd)
cd "$(git rev-parse --show-toplevel)" || exit 1
base=acc5ff958729b5468a5fbcf883ef43f8380556c2
head=$(git rev-parse --verify refs/heads/typescript/census-relation-views-1 2>/dev/null ||
    git rev-parse --verify refs/remotes/origin/typescript/census-relation-views-1) || exit 2
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
failed=0

result() {
    local label=$1 status=$2 log=${3:-}
    if [[ $status == 0 ]]; then
        printf 'PASS %s\n' "$label"
    else
        printf 'FAIL %s\n' "$label"
        failed=1
    fi
    if [[ -n $log ]]; then cat "$log"; fi
}

run_fixture() {
    local mode=$1 tests=$2
    local overlay="$scratch/$mode"
    python3 stage3/census/latent/make_overlay.py "$PWD" "$overlay" --witness-tests || return
    python3 - "$mode" "$overlay" "$evidence" "$base" "$PWD" <<'PY' || return
import json
from pathlib import Path
import subprocess
import sys

mode, overlay, evidence, base, root = sys.argv[1:]
overlay = Path(overlay)
manifest = overlay / "overlay.json"
config = json.loads(manifest.read_text())
paths = config["Replace"]
hook = Path(paths[f"{root}/internal/lower/latent_hook.go"])
source = hook.read_text()
install = "l.relationViews = maps.Clone(relationViews)"
if mode == "base":
    # Production sources are identical at both refs. Use main's exact driver
    # in the generated overlay, with the same test observation as the head.
    original = subprocess.check_output(
        ["git", "show", f"{base}:stage3/census/latent/lower.go.txt"], text=True
    )
    start = "func latentRun("
    end = "// Directory censuses use the union"
    source = source[:source.index(start)] + original[original.index(start):original.index(end)] + source[source.index(end):]
elif mode == "mutant":
    assert source.count(install) == 1
    source = source.replace(install, "_ = relationViews", 1)
if mode != "head":
    assert source.count('"maps"') == 1
    source = source.replace('"maps"', "", 1)
site = "l.latentFinishUnit(&unit, node)"
assert source.count(site) == 1
hook.write_text(source.replace(site, "latentRelationViewEvidence(l, node)\n" + site, 1))
paths[f"{root}/internal/lower/latent_relation_view_evidence_test.go"] = f"{evidence}/fixture_test.go.txt"
manifest.write_text(json.dumps(config))
PY
    LATENT_TAIL=1 LATENT_FULL=0 LATENT_SPECULATIVE=0 go test -count=1 -v \
        -overlay="$overlay/overlay.json" ./internal/lower -run "$tests"
}

fixtures() {
    local test=TestLatentTakesRecordedRelationView sibling=TestLatentOtherUnitRelationViewStaysUntaken
    run_fixture base "^${test}$" > "$scratch/base.log" 2>&1
    [[ $? != 0 ]] && rg -q -- "--- FAIL: $test" "$scratch/base.log" &&
        rg -q 'admit: no relation view installed' "$scratch/base.log"
    result "main lacks the recorded view at the fixture" "$?" "$scratch/base.log"
    rg -q 'which no relation view checks' "$scratch/base.log"
    result "main emits the brief's literal diagnostic" "$?"
    run_fixture head "^($test|$sibling)$" > "$scratch/head.log" 2>&1
    local status=$?
    [[ $status == 0 ]] && rg -q -- "--- PASS: $test" "$scratch/head.log"
    result "positive pin takes the view and reports no finding" "$?"
    [[ $status == 0 ]] && rg -q -- "--- PASS: $sibling" "$scratch/head.log"
    result "two-unit untaken guard with LATENT_TAIL=1" "$?" "$scratch/head.log"
    run_fixture mutant "^${test}$" > "$scratch/mutant.log" 2>&1
    [[ $? != 0 ]] && rg -q -- "--- FAIL: $test" "$scratch/mutant.log" &&
        rg -q 'admit: no relation view installed' "$scratch/mutant.log"
    result "skip-install mutant fails $test" "$?" "$scratch/mutant.log"
}

run() {
    local label=$1
    shift
    "$@" > "$scratch/command.log" 2>&1
    result "$label" "$?" "$scratch/command.log"
}

gates() {
    python3 - "$base" "$head" <<'PY' > "$scratch/map.log" 2>&1
import importlib.util
import sys

spec = importlib.util.spec_from_file_location("submit_gates", "cloud/submit-gates.py")
module = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = module
spec.loader.exec_module(module)
base, head = sys.argv[1:]
repository = module.Repository(".")
gates = module.read_map(repository.show(base, "cloud/gates/diff-to-gates.json").decode())
diff = module.Diff(repository, head, base)
diff.gates_map = gates
fired = module.fire(gates, diff)
required = sorted({gate for rule in gates["rules"] if rule["id"] in fired for gate in rule.get("requires", [])})
print("Rules:", ", ".join(fired))
print("Gates:", ", ".join(required))
assert required == ["compilercensus", "format", "parallelcensus", "touched-packages-whole"], required
PY
    result "diff-to-gates evaluation" "$?" "$scratch/map.log"
    run format bash -c 'set -e; test -z "$(gofmt -l stage3/census/latent/deferred_test.go stage3/census/latent/overlaytext/relation_views_test.go)"; go vet ./stage3/census/latent ./stage3/census/latent/overlaytext'
    run touched-packages-whole go test -count=1 ./stage3/census/latent ./stage3/census/latent/overlaytext
    run compilercensus go test -count=1 ./internal/compilercensus/
    run parallelcensus go test -count=1 ./cmd/adamic-gate/parallelcensus/
}

assumptions() {
    local territory=stage3/census/latent
    local case_dir item test
    for item in tail checker; do
        case_dir="$scratch/$item"
        mkdir -p "$case_dir/overlaytext"
        cp "$territory"/{lower.go.txt,pass_ledger.go.txt,scoped_tail.go.txt} "$case_dir"
        cp "$territory/overlaytext/relation_views_test.go" "$case_dir/overlaytext"
        if [[ $item == tail ]]; then
            test=TestRelationViewUntakenCheckStaysOutOfScopedTail
            sed -i 's/{Name: "checkRelationViewsTaken"}/{Name: "checkRelationViewsTaken", Scoped: true}/' "$case_dir/pass_ledger.go.txt"
        else
            test=TestRelationViewScanAndUnitsShareFileChecker
            sed -i '/l := fresh()/a\                l.checker, _ = program.Checker(ctx, file)' "$case_dir/lower.go.txt"
        fi
        (cd "$case_dir/overlaytext" && GOWORK=off GO111MODULE=off go test -v -run "^${test}$") > "$scratch/$item.log" 2>&1
        [[ $? != 0 ]] && rg -q -- "--- FAIL: $test" "$scratch/$item.log"
        result "$test detects $item drift" "$?" "$scratch/$item.log"
    done
}

case ${1:-all} in
fixtures) fixtures ;;
assumptions) assumptions ;;
latent) run latent-whole go test -count=1 ./stage3/census/latent/... ;;
gates) gates ;;
loom) result "paired tsc entry and directory censuses pending Loom" 1 ;;
all)
    fixtures
    assumptions
    run latent-whole go test -count=1 ./stage3/census/latent/...
    gates
    result "paired tsc entry and directory censuses pending Loom" 1
    ;;
*) printf 'usage: %s [fixtures|assumptions|latent|gates|loom|all]\n' "$0" >&2; exit 2 ;;
esac
exit "$failed"
