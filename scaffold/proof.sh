#!/usr/bin/env bash
# The kit of the narrowing as v7 (#0g4eykb), on the package folders rule: `bash scaffold/proof.sh <mode>`. lines, the
# executors.txt this tree's comments make; tests; step, the merge's own Mutants step over the change; cohere; orders,
# every key in order, in reverse and alone; and edits <head|control> <rows>, a package folder and then a file added
# under each folder of the rows given, "package=folder package=folder". Every mode but lines is red when the lines the
# tree holds aren't the ones its comments make. Never landed.
set -u
failed=0
root="$(pwd -P)"; K=go/command/steward/unit_key; P=go/command/steward/policy/executors.txt
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 80 "$TMPDIR/step-$name.log" | cut -c1-600; failed=1; fi
}
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines can't be written"; exit 1; }
echo "executors.txt $(sha256sum $P | cut -d' ' -f1), $(grep -c '^reads ' $P) reads lines, $(grep -c '^guard-only ' $P) guard-only"
if [ "${1:-}" = lines ]; then
  git diff --stat -- $P | cat; git diff -- $P | grep '^[+-]' | cut -c1-200
  echo "=== LINES BEGIN"; gzip -9c $P | base64 -w 0; echo; echo "=== LINES END"; echo KIT PASS; exit 0
fi
git diff --quiet || { echo "FAIL the tree's lines aren't the ones its comments make"; git diff --stat | cat; exit 1; }
case "${1:-}" in
tests)
  unformatted="$(gofmt -l $K go/internal/reads_lines go/command/steward)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; failed=1; else echo "PASS gofmt"; fi
  step vet go vet ./go/command/steward/... ./go/internal/reads_lines/...
  step tests go test -count=1 -timeout 0 ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/compiler_census/ ./go/internal/adamic_lint/...
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/step-tests.log"
  ran=$(grep -c '^ok' "$TMPDIR/step-tests.log"); [ "$ran" -ge 28 ] || { echo "FAIL only $ran packages passed"; failed=1; }
  for patch in $K/testdata/mutants/*.patch go/command/steward/audit_reads/testdata/mutants/*.patch; do
    git apply --check "$patch" 2> "$TMPDIR/apply.log" || { echo "FAIL $patch doesn't apply: $(head -2 "$TMPDIR/apply.log")"; failed=1; }
  done
  echo "patches checked: $(ls $K/testdata/mutants/*.patch go/command/steward/audit_reads/testdata/mutants/*.patch | wc -l)"
  ;;
step)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git apply -R "$TMPDIR/change.patch" 2> /dev/null && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" 2> /dev/null && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  git diff --stat HEAD~1 HEAD | tail -1
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify --step Mutants > "$TMPDIR/mutants.log" 2>&1; code=$?
  grep -E '^Mutants' "$TMPDIR/mutants.log" | cut -c1-300 | tail -60
  echo "the Mutants step exits $code"
  [ "$code" = 0 ] && grep -qE '^Mutants Passed' "$TMPDIR/mutants.log" || { grep -E '"rule"|Mutant[A-Z]' "$TMPDIR/mutants.log" | cut -c1-600 | tail -10; failed=1; }
  ;;
cohere)
  . scaffold/cohere.sh
  ;;
gate)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git rm -r -q --cached scaffold && git apply -R "$TMPDIR/change.patch" 2> /dev/null && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" 2> /dev/null && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  git diff --stat HEAD~1 HEAD | tail -1
  steps=()
  for step in Plan Renames Records Build Generated GoGenerate Vet DarwinVet CohereCheck Mutants; do steps+=(--step "$step"); done
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify "${steps[@]}" --report "$TMPDIR/gate.jsonl" > "$TMPDIR/gate.log" 2>&1; code=$?
  grep -E '^[A-Z][A-Za-z]+ (Passed|Failed|Skipped|Refused)' "$TMPDIR/gate.log" | grep -v 'not asked'
  grep -E '"type":"(Finding|Failure|End)"' "$TMPDIR/gate.jsonl" | cut -c1-900 | head -20
  echo "the steps exit $code"; [ "$code" = 0 ] || { tail -15 "$TMPDIR/gate.log" | cut -c1-300; failed=1; }
  ;;
orders)
  printf '{"Replace":{"%s/%s/cmd/order_check/main.go":"%s/scaffold/testdata/order_check.go.txt"}}' "$root" "$K" "$root" > "$TMPDIR/check.json"
  go build -overlay "$TMPDIR/check.json" -o "$TMPDIR/check" ./$K/cmd/order_check || { echo "FAIL the probe doesn't build"; exit 1; }
  for run in order reverse alone; do "$TMPDIR/check" $run > "$TMPDIR/$run.jsonl" || { echo "FAIL $run"; failed=1; }; done
  python3 -I - "$TMPDIR" <<'PY' || failed=1
import json, sys
def read(name): return {row["package"]: row for row in map(json.loads, open(sys.argv[1] + "/" + name + ".jsonl"))}
runs = {name: read(name) for name in ("order", "reverse", "alone")}
bad = 0
for other in ("reverse", "alone"):
    apart = [name for name in runs["order"] if runs["order"][name] != runs[other].get(name)]
    bad += len(apart) + abs(len(runs["order"]) - len(runs[other]))
    print("order against", other + ":", len(runs["order"]), "packages, keys, parts and whole verdicts,", len(apart), "apart", apart)
wide = {name: sorted(package for package in run if run[package]["wide"]) for name, run in runs.items()}
print("wide:", wide)
sys.exit(1 if bad or any(wide.values()) or len(runs["order"]) < 120 else 0)
PY
  ;;
edits)
  printf "%s" "${3:-}" | tr " =" "\n\t" > "$TMPDIR/rows.tsv"; echo >> "$TMPDIR/rows.tsv"; cp scaffold/testdata/folder_edits.go.txt "$TMPDIR/folder_edits.go"
  [ "$2" != control ] || git apply $K/testdata/mutants/subfolder-left-out.patch || { echo "FAIL the control's mutant"; exit 1; }
  printf '{"Replace":{"%s/%s/cmd/folder_edits/main.go":"%s/folder_edits.go"}}' "$root" "$K" "$TMPDIR" > "$TMPDIR/edits.json"
  go build -overlay "$TMPDIR/edits.json" -o "$TMPDIR/folder_edits" ./$K/cmd/folder_edits || { echo "FAIL the probe doesn't build"; exit 1; }
  if [ "$2" = control ]; then git apply -R $K/testdata/mutants/subfolder-left-out.patch || exit 1; fi
  "$TMPDIR/folder_edits" "$2" whole < "$TMPDIR/rows.tsv" || failed=1
  ;;
reads)
  side=head
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git rm -r -q --cached scaffold && git apply -R "$TMPDIR/change.patch" && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  base="$(git rev-parse HEAD)"
  [ "$side" != base ] || go build -o "$TMPDIR/steward" ./go/command/steward || { echo "FAIL the base's steward doesn't build"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  change="$(git rev-parse HEAD)"
  [ "$side" != head ] || go build -o "$TMPDIR/steward" ./go/command/steward || { echo "FAIL the change's steward doesn't build"; exit 1; }
  echo "judging tree $(git rev-parse 'HEAD^{tree}')"
  modules() {
    local repository="$1" name path key
    [ -f "$repository/.gitmodules" ] || return 0
    git -C "$repository" config --no-includes --file .gitmodules --get-regexp '^submodule\..*\.path$' | while read -r key path; do
      name="${key#submodule.}"; name="${name%.path}"
      [ -e "$repository/$path/.git" ] || { echo "no repository at $path"; exit 1; }
      mkdir -p "$repository/.git/modules/$(dirname "$name")" && ln -s "$(cd "$repository/$path/.git" && pwd -P)" "$repository/.git/modules/$name" || exit 1
      modules "$repository/$path" || exit 1
    done
  }
  modules "$root" || { echo "FAIL the history's modules"; exit 1; }
  mkdir "$TMPDIR/passes-shared" "$TMPDIR/passes-layer"
  export LOOM_CACHE_VERDICTS_SHARED="$TMPDIR/passes-shared" LOOM_CACHE_VERDICTS_LAYER="$TMPDIR/passes-layer"
  export STEWARD_RUN_REASON=Integrate STEWARD_BASE_COMMIT="$base" STEWARD_CHANGE_COMMIT="$change" STEWARD_GIT_REPOSITORY="$root/.git"
  steps=(--step Tests)
  begun=$SECONDS
  "$TMPDIR/steward" verify "${steps[@]}" --report "$TMPDIR/report.jsonl" > "$TMPDIR/said.log" 2> "$TMPDIR/error.log"; code=$?
  echo "the $side's steward exited $code after $((SECONDS - begun)) s"
  grep -E '"type":"(StepStarted|StepEnded|Count|End|Failure|Finding|TestsEnded)"' "$TMPDIR/report.jsonl" | grep -v "not asked" | cut -c1-6000
  grep -E '^(Products|Tests):? ' "$TMPDIR/said.log" | grep -vE ': (reads|failed): ' | cut -c1-260
  echo "=== READS"; grep -E '^Tests: reads: ' "$TMPDIR/said.log"; echo "=== READS END"
  outside="$(grep -oE '[0-9]+ files and [0-9]+ lookups outside' "$TMPDIR/said.log")"
  [ "$outside" = "0 files and 0 lookups outside" ] || { echo "FAIL reads outside a key: ${outside:-nothing was said}"; failed=1; }
  [ "$code" = 0 ] || { tail -40 "$TMPDIR/error.log" | cut -c1-400; failed=1; }
  python3 -I - "$TMPDIR/passes-layer" <<'PY' || failed=1
import hashlib, json, os, sys
passes = sorted((json.load(open(os.path.join(sys.argv[1], name)))["package"], name[:-5]) for name in os.listdir(sys.argv[1]) if name.endswith(".pass"))
summed = lambda rows: hashlib.sha256("\n".join(rows).encode()).hexdigest()
print("passes written:", len(passes), "packages", summed([package for package, _ in passes]), "with their keys", summed([package + " " + key for package, key in passes]))
sys.exit(0 if len(passes) >= 100 else 1)
PY
  ls -d "${LOOM_JOB_SCRATCH:-/nowhere}"/adamic-tests-* 2> /dev/null && { echo "FAIL a scratch is left"; failed=1; }
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
