#!/usr/bin/env bash
# The kit of #4hkjc6b under two harder loads: `bash scaffold/starved.sh`. storm starts processes without end on every
# core; starved puts the tests and 300 spinners on one core. Under each, the changed tests and today's versions of them,
# the first 500 times. Never landed.
set -u
failed=0
G=go/tests/helpers/child_guard; L=go/progress/lane
cp scaffold/change.patch.txt "$TMPDIR/change.patch"
go test -c -o "$TMPDIR/new-guard" ./$G/ && go test -c -o "$TMPDIR/new-lane" ./$L/ || { echo "FAIL the new tests don't build"; exit 1; }
git apply -R "$TMPDIR/change.patch" 2> /dev/null && go test -c -o "$TMPDIR/old-guard" ./$G/ && go test -c -o "$TMPDIR/old-lane" ./$L/ || { echo "FAIL the old tests don't build"; exit 1; }
git apply "$TMPDIR/change.patch" 2> /dev/null || exit 1
core=$(taskset -cp $$ | sed 's/.*: *//; s/[-,].*//'); echo "$(nproc) cores, the one core is $core"
# runs <load> <prefix> <side> <package> <test> <times>: in ten processes at once, each a tenth of the times.
runs() {
  local load=$1 prefix=$2 side=$3 package=$4 name=$5 times=$6 begun=$SECONDS waits=() binary directory log
  binary="$TMPDIR/$side-$package"; directory=$G; [ "$package" = guard ] || directory=$L; log="$TMPDIR/run-$load-$side-$name"
  for part in 0 1 2 3 4 5 6 7 8 9; do
    (cd "$directory" && $prefix "$binary" -test.timeout 8m -test.count=$((times / 10)) -test.v -test.run "^$name\$" > "$log-$part" 2>&1) & waits+=($!)
  done
  wait "${waits[@]}"
  passed=$(cat "$log-"? | grep -c "^--- PASS: $name "); red=$(cat "$log-"? | grep -c "^--- FAIL: $name ")
  echo "$load $side $name: $passed passed, $red failed of $times, in $((SECONDS - begun)) s"
  cat "$log-"? | grep -E '^ +[a-z_]+_test.go:[0-9]+:|panic: test timed out' | grep -v 'deadline returned in' | sed -E 's/[0-9.]+(ms|s|µs)/T/g' | sort | uniq -c | sort -rn | head -3 | cut -c1-260
  [ "$side" = old ] || [ "$passed" = "$times" ] || failed=1
}
all() {
  runs "$1" "$2" old guard TestContextCancellationKillsProcessGroup 500
  runs "$1" "$2" new guard TestContextCancellationKillsProcessGroup 500
  for name in TestKillsProcessGroup TestStalled TestCeiling TestNoFirstOutput; do
    runs "$1" "$2" old guard $name 100; runs "$1" "$2" new guard $name 100
  done
  runs "$1" "$2" old lane TestPythonWrapperDeadlineWithInheritedStderr 100
  runs "$1" "$2" new lane TestPythonWrapperDeadlineWithInheritedStderr 100
}
# Each busy process is a child of this shell, stopped by the pid its own start gave.
busy=()
for ((index = 0; index < 256; index++)); do timeout 1200 sh -c 'while :; do /bin/true; done' & busy+=($!); done
sleep 5; all storm ""
for each in "${busy[@]}"; do kill "$each" 2> /dev/null; done; wait "${busy[@]}" 2> /dev/null
busy=()
for ((index = 0; index < 300; index++)); do timeout 2000 taskset -c "$core" sh -c 'while :; do :; done' & busy+=($!); done
sleep 5; all starved "taskset -c $core"
for each in "${busy[@]}"; do kill "$each" 2> /dev/null; done
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
