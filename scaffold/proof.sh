#!/usr/bin/env bash
# The kit of the Products step (#xb1p5dr): `bash scaffold/proof.sh <mode>`. record, the real tools' runs of every
# whole_suite test written again and kept as one archive, with the old recording's script held to today's suiteScript,
# which every key holds; real, two mutants over the real tools; tests; step, the merge's own Mutants step over the
# change; cohere; and whole <base|head>, one whole verify of the change by that side's steward. Never landed.
set -u
failed=0
root="$(pwd -P)"; W=go/command/steward/whole_suite
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 120 "$TMPDIR/step-$name.log" | cut -c1-700; failed=1; fi
}
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
same_script() {
  cp scaffold/testdata/same_script_test.go.txt "$W/same_script_test.go"
  BASE_RECORDING="$root/scaffold/testdata/base-recording.txt" go test -count=1 -v -run '^TestTheKeysScriptIsTheBases$' ./$W/ | tee "$TMPDIR/same.log" | grep -E 'sha256|^(---|ok|FAIL)'
  grep -q '^--- PASS: TestTheKeysScriptIsTheBases' "$TMPDIR/same.log" || { cat "$TMPDIR/same.log"; failed=1; }
  rm "$W/same_script_test.go"
}
case "${1:-}" in
lines)
  go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines can't be written"; exit 1; }
  git diff --stat | cat; git diff -- go/command/steward/policy/executors.txt | grep '^[+-]' | cut -c1-200
  sha256sum go/command/steward/policy/executors.txt; cp go/command/steward/policy/executors.txt lines.txt
  ;;
record)
  step vet go vet ./go/command/steward/...
  same_script
  export ADAMIC_STEWARD_REAL_TOOLS=1 ADAMIC_STEWARD_RECORD=1
  step record go test -count=1 -timeout 30m -run "${2:-^Test}/^RealTools\$" ./$W/
  unset ADAMIC_STEWARD_REAL_TOOLS ADAMIC_STEWARD_RECORD
  step replayed go test -count=1 -timeout 30m ./$W/
  git status --short -- $W | cut -c1-160
  tar -C $W/testdata -czf tool_runs.tgz tool_runs; ls -l tool_runs.tgz
  ;;
real)
  export ADAMIC_STEWARD_REAL_TOOLS=1
  for name in tests-without-the-products-state reused-tree-unbuilt state-without-its-end settings-never-compared; do
    git apply $W/testdata/mutants/$name.patch || { echo "FAIL $name doesn't apply"; failed=1; continue; }
    case "$name" in tests-*) test=TestTheTestsRunInTheStateTheirProductsSettledIn ;; state-*) test=TestAStateCutShortIsRefused ;; settings-*) test=TestASetupMayChangeNoSettingTheTestsWouldntHave ;; *) test=TestAMergeThatReusesEveryPackageStillBuildsAndVets ;; esac
    go test -count=1 -run "^$test\$/^RealTools\$" ./$W/ > "$TMPDIR/real.log" 2>&1 && { echo "FAIL $name is green over the real tools"; failed=1; } || { echo "RED $name over the real tools"; grep -E '^ +[a-z_]+_test\.go:|the products settled with|the setup unset|exited|taken|want' "$TMPDIR/real.log" | head -8 | cut -c1-300; }
    git apply -R $W/testdata/mutants/$name.patch || exit 1
  done
  ;;
tests)
  unformatted="$(gofmt -l go/command/steward)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; failed=1; else echo "PASS gofmt"; fi
  same_script
  step vet go vet ./go/command/steward/...
  step tests go test -count=1 -timeout 0 ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/compiler_census/ ./go/internal/adamic_lint/... ./go/command/adamic_gate/parallel_census/
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/step-tests.log"
  ran=$(grep -c '^ok' "$TMPDIR/step-tests.log"); [ "$ran" -ge 28 ] || { echo "FAIL only $ran packages passed"; failed=1; }
  for patch in $(git ls-files "go/command/steward/*.patch" | grep /mutants/ | grep -v product-order-args); do git apply --check "$patch" 2> "$TMPDIR/apply.log" || { echo "FAIL $patch doesn't apply"; failed=1; }; done
  ;;
step)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git apply -R "$TMPDIR/change.patch" && git add -A go steward && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go steward && commit "the change" || { echo "FAIL the change"; exit 1; }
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
  git rm -r -q --cached scaffold && git apply -R "$TMPDIR/change.patch" 2> /dev/null && git add -A go steward && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" 2> /dev/null && git add -A go steward && commit "the change" || { echo "FAIL the change"; exit 1; }
  git diff --stat HEAD~1 HEAD | tail -1
  steps=()
  for step in Plan Renames Records Build Generated GoGenerate Vet DarwinVet CohereCheck Mutants; do steps+=(--step "$step"); done
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify "${steps[@]}" --report "$TMPDIR/gate.jsonl" > "$TMPDIR/gate.log" 2>&1; code=$?
  grep -E '^[A-Z][A-Za-z]+ (Passed|Failed|Skipped|Refused)' "$TMPDIR/gate.log" | grep -v 'not asked'
  grep -E '"type":"(Finding|Failure|End)"' "$TMPDIR/gate.jsonl" | cut -c1-900 | head -20
  echo "the steps exit $code"; [ "$code" = 0 ] || { tail -15 "$TMPDIR/gate.log" | cut -c1-300; failed=1; }
  ;;
row)
  python3 -I scaffold/map-probe.py "$root" && git add go && commit "the probe" && go run ./go/command/steward/unit_key/cmd/map_starts > "$TMPDIR/starts.json" || { echo "FAIL the probe"; exit 1; }
  python3 -I - "$TMPDIR/starts.json" <<'PY' || failed=1
import json, sys
found = [each for each in json.load(open(sys.argv[1]))["starts"]["go/command/steward/whole_suite"] if each["function"] == "TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun"]
print("the floor's word on the row's site:", json.dumps(found, indent=1)[:1500])
sys.exit(0 if len(found) == 1 else 1)
PY
  ;;
older)
  count=0
  for document in ${ONLY:-$W/*.mutants.md go/command/steward/whole_run_paths/*.mutants.md}; do
    H="$(dirname "$document")"
    while IFS='|' read -r _ name _ patch red _; do
      name="$(echo $name)"; patch="$(echo $patch | tr -d '`')"; red="$(echo $red | tr -d '`')"
      case "$patch" in *.patch) ;; *) continue ;; esac
      git apply "$patch" || { echo "FAIL $name doesn't apply"; failed=1; continue; }
      go vet ./$H/ > "$TMPDIR/vet.log" 2>&1 || { echo "FAIL $name doesn't build"; head -5 "$TMPDIR/vet.log"; failed=1; }
      if go test -count=1 -run "^$red\$" ./$H/ > "$TMPDIR/older.log" 2>&1; then echo "FAIL $name is green"; failed=1
      else grep -q -- "--- FAIL: $red" "$TMPDIR/older.log" && echo "red $name on $red" || { echo "FAIL $name is red without its test"; failed=1; }; fi
      git apply -R "$patch" || exit 1
      count=$((count + 1))
    done < "$document"
  done
  echo "$count older mutants run"; [ "$count" -ge 30 ] || failed=1
  ;;
whole)
  side="$2"
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git rm -r -q --cached scaffold && git apply -R "$TMPDIR/change.patch" && git add -A go steward && commit "the base" || { echo "FAIL the base"; exit 1; }
  base="$(git rev-parse HEAD)"
  [ "$side" != base ] || go build -o "$TMPDIR/steward" ./go/command/steward || { echo "FAIL the base's steward doesn't build"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go steward && commit "the change" || { echo "FAIL the change"; exit 1; }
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
  steps=(--step Tests); [ "$side" = base ] || steps=(--step Products --step Tests)
  begun=$SECONDS
  ${TRACE:+strace -f -b execve -e trace=openat,open -o "$TMPDIR/steward.trace"} "$TMPDIR/steward" verify "${steps[@]}" --report "$TMPDIR/report.jsonl" > "$TMPDIR/said.log" 2> "$TMPDIR/error.log"; code=$?
  echo "the $side's steward exited $code after $((SECONDS - begun)) s"
  grep -E '"type":"(StepStarted|StepEnded|Count|End|Failure|Finding|TestsEnded)"' "$TMPDIR/report.jsonl" | grep -v "not asked" | cut -c1-6000
  grep -E '^(Products|Tests):? ' "$TMPDIR/said.log" | grep -vE ': (reads|failed): ' | cut -c1-260
  if [ -n "${TRACE:-}" ]; then python3 -I scaffold/opened.py "$TMPDIR/steward.trace" "$root" || failed=1; fi
  echo "=== READS"; grep -E '^Tests: reads: ' "$TMPDIR/said.log"; echo "=== READS END"
  outside="$(grep -oE '[0-9]+ files and [0-9]+ lookups outside .*' "$TMPDIR/said.log")"
  case "$outside" in "0 files and 0 lookups outside "*" 0 doubts") ;; *) echo "FAIL reads outside a key, or a doubt: ${outside:-nothing was said}"; failed=1 ;; esac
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
