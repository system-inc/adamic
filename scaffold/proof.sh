#!/usr/bin/env bash
# The kit of #4hkjc6b: `bash scaffold/proof.sh <mode>`. tests; step, the merge's own Mutants step over the change;
# cohere; keys, whether any package keys wide; and busy <spinners>, the changed tests and today's versions of
# them on a machine kept busy, the first 500 times. Never landed.
set -u
failed=0
G=go/tests/helpers/child_guard; L=go/progress/lane
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 60 "$TMPDIR/step-$name.log" | cut -c1-500; failed=1; fi
}
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
case "${1:-}" in
tests)
  unformatted="$(gofmt -l $G $L)"; [ -z "$unformatted" ] && echo "PASS gofmt" || { echo "FAIL gofmt $unformatted"; gofmt -d $unformatted | head -60; failed=1; }
  step vet go vet ./$G/ ./$L/
  step guard go test -count=1 -v ./$G/
  grep -E '^--- ' "$TMPDIR/step-guard.log"
  step race go test -race -count=20 -skip "^(TestTheTeardownContextsCancelKillsTheChildsGroup|TestProgress)$" ./$G/
  step race-lane go test -race -count=20 -run "^TestPythonWrapperDeadlineWithInheritedStderr$" ./$L/
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"; git apply -R "$TMPDIR/change.patch" || exit 1
  go test -race -count=20 -run "^TestTheTeardownContextsCancelKillsTheChildsGroup$" ./$G/ > "$TMPDIR/main-race.log" 2>&1; echo "main's own version of the untouched test, raced: exit $?, $(grep -c "WARNING: DATA RACE" "$TMPDIR/main-race.log") races"; git apply "$TMPDIR/change.patch"
  step lane go test -count=1 -v -run '^TestPythonWrapperDeadlineWithInheritedStderr$' ./$L/
  grep -E '^--- ' "$TMPDIR/step-lane.log"
  ;;
step)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git apply -R "$TMPDIR/change.patch" && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify --step Mutants > "$TMPDIR/mutants.log" 2>&1; code=$?
  grep -vE '^steward-report:|Skipped 0.0s' "$TMPDIR/mutants.log" | cut -c1-300 | tail -40
  echo "the Mutants step exits $code"
  [ "$code" = 0 ] && grep -qE '^Mutants Passed' "$TMPDIR/mutants.log" || failed=1
  ;;
cohere)
  . scaffold/cohere.sh
  ;;
keys)
  go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/keys.jsonl" 2> "$TMPDIR/keys.err" || { echo "FAIL unit_keys"; tail -5 "$TMPDIR/keys.err"; failed=1; }
  grep '"summary"' "$TMPDIR/keys.jsonl"
  grep -q '"wide":0,' <(grep '"summary"' "$TMPDIR/keys.jsonl") || { echo "FAIL a package keys wide"; grep '"wide":\[' "$TMPDIR/keys.jsonl" | cut -c1-600; failed=1; }
  ;;
busy)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  go test -c -o "$TMPDIR/new-guard" ./$G/ && go test -c -o "$TMPDIR/new-lane" ./$L/ || { echo "FAIL the new tests don't build"; exit 1; }
  git apply -R "$TMPDIR/change.patch" && go test -c -o "$TMPDIR/old-guard" ./$G/ && go test -c -o "$TMPDIR/old-lane" ./$L/ || { echo "FAIL the old tests don't build"; exit 1; }
  git apply "$TMPDIR/change.patch" || exit 1
  cores=$(nproc); spinners=(); count=${2:?how many spinners}
  for ((index = 0; index < count; index++)); do timeout 2400 sh -c 'while :; do :; done' & spinners+=($!); done
  sleep 5; echo "$cores cores, $count spinners, load $(cut -d' ' -f1-3 /proc/loadavg)"
  # runs <side> <package> <test> <times>: in ten processes at once, each a tenth of the times.
  runs() {
    local side=$1 package=$2 name=$3 times=$4 begun=$SECONDS waits=() binary directory
    binary="$TMPDIR/$side-$package"; directory=$G; [ "$package" = guard ] || directory=$L
    for part in 0 1 2 3 4 5 6 7 8 9; do
      (cd "$directory" && "$binary" -test.count=$((times / 10)) -test.v -test.run "^$name\$" > "$TMPDIR/run-$side-$name-$part" 2>&1) & waits+=($!)
    done
    wait "${waits[@]}"
    passed=$(cat "$TMPDIR/run-$side-$name-"? | grep -c "^--- PASS: $name "); red=$(cat "$TMPDIR/run-$side-$name-"? | grep -c "^--- FAIL: $name ")
    echo "$side $name: $passed passed, $red failed of $times, in $((SECONDS - begun)) s"
    cat "$TMPDIR/run-$side-$name-"? | grep -E '_test.go:[0-9]+:' | sort | uniq -c | sort -rn | head -3 | cut -c1-240
    [ "$side" = old ] || [ "$passed" = "$times" ] || failed=1
  }
  main=TestContextCancellationKillsProcessGroup
  runs new guard $main 500
  runs old guard $main 500
  for name in TestKillsProcessGroup TestStalled TestCeiling TestNoFirstOutput TestCaptureCancelSignalsTheGroupOnlyBeforeTheReap; do
    runs new guard $name 100; runs old guard $name 100
  done
  runs new lane TestPythonWrapperDeadlineWithInheritedStderr 100; runs old lane TestPythonWrapperDeadlineWithInheritedStderr 100
  echo "load at the end $(cut -d' ' -f1-3 /proc/loadavg)"
  # Each is a child of this shell, by the pid its own start gave.
  for spinner in "${spinners[@]}"; do kill "$spinner" 2> /dev/null; done
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
