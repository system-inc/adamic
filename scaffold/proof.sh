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
  for name in tests-without-the-products-state reused-tree-unbuilt; do
    git apply $W/testdata/mutants/$name.patch || { echo "FAIL $name doesn't apply"; failed=1; continue; }
    case "$name" in tests-*) test=TestTheTestsRunInTheStateTheirProductsSettledIn ;; *) test=TestAMergeThatReusesEveryPackageStillBuildsAndVets ;; esac
    go test -count=1 -run "^$test\$/^RealTools\$" ./$W/ > "$TMPDIR/real.log" 2>&1 && { echo "FAIL $name is green over the real tools"; failed=1; } || { echo "RED $name over the real tools"; grep -E '^ +[a-z_]+_test\.go:|the products settled with|the setup unset|exited' "$TMPDIR/real.log" | head -8 | cut -c1-300; }
    git apply -R $W/testdata/mutants/$name.patch || exit 1
  done
  ;;
tests)
  unformatted="$(gofmt -l go/command/steward)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; failed=1; else echo "PASS gofmt"; fi
  same_script
  step vet go vet ./go/command/steward/...
  step tests go test -count=1 -timeout 0 ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/compiler_census/ ./go/internal/adamic_lint/...
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/step-tests.log"
  ran=$(grep -c '^ok' "$TMPDIR/step-tests.log"); [ "$ran" -ge 28 ] || { echo "FAIL only $ran packages passed"; failed=1; }
  for patch in $W/testdata/mutants/*.patch; do git apply --check "$patch" 2> "$TMPDIR/apply.log" || { echo "FAIL $patch doesn't apply"; failed=1; }; done
  ;;
step)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git apply -R "$TMPDIR/change.patch" && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  git diff --stat HEAD~1 HEAD | tail -1
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify --step Mutants > "$TMPDIR/mutants.log" 2>&1; code=$?
  grep -E '^Mutants' "$TMPDIR/mutants.log" | cut -c1-300 | tail -60
  echo "the Mutants step exits $code"
  [ "$code" = 0 ] && grep -qE '^Mutants Passed' "$TMPDIR/mutants.log" || { grep -E '"rule"|Mutant[A-Z]' "$TMPDIR/mutants.log" | cut -c1-600 | tail -10; failed=1; }
  ;;
cohere)
  . scaffold/cohere.sh
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
