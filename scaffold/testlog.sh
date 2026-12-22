#!/usr/bin/env bash
# Round one of #mytpbkm: which road writes go's test log under -count=1, and what the log hears. A scaffold kit, never
# landed: `bash scaffold/testlog.sh roads` or `real`.
set -u
failed=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1: $2"; else echo "FAIL $1: $2, want $3"; failed=1; fi; }
holds() { grep -c -- "$2" "$1" 2> /dev/null || true; }
root="$(pwd -P)"
probes="./scaffold/heard ./scaffold/second"
real="./go/internal/reads_lines ./go/internal/split ./go/internal/regexp ./go/internal/compiler_census ./go/internal/build_log ./go/command/steward/audit_reads ./go/command/steward/plan ./go/command/steward/policy ./go/command/steward/gate"
execRoad() { local logs="$1"; shift; go test -exec "bash $root/scaffold/test-log-exec.sh $logs $root" -json -count=1 -timeout 0 "$@"; }
go version
case "${1:-roads}" in
roads)
  echo "== plain -count=1, as the step runs today"
  go test -work -json -count=1 $probes > "$TMPDIR/plain.json" 2> "$TMPDIR/plain.err"; check plain-exit $? 0
  work="$(cat "$TMPDIR/plain.json" "$TMPDIR/plain.err" | grep -o 'WORK=[^"\\]*' | head -1 | cut -c6-)"
  echo "work: $work"
  check plain-logs "$(find "$work" -name testlog.txt | wc -l | tr -d ' ')" 0
  echo "== -args with one absolute path"
  go test -json -count=1 $probes -args "-test.testlogfile=$TMPDIR/shared.txt" > "$TMPDIR/shared.json" 2>&1; echo "exit $?"
  echo "heard's planted read in it: $(holds "$TMPDIR/shared.txt" 'README.md'); second's: $(holds "$TMPDIR/shared.txt" 'Adamic.md')"
  grep -avE '^(getenv|stat /|open /)' "$TMPDIR/shared.txt" | head -20 | cat -v
  echo "== -exec"
  execRoad "$TMPDIR/logs" $probes > "$TMPDIR/exec.json" 2> "$TMPDIR/exec.err"; check exec-exit $? 0
  cat "$TMPDIR/exec.err"
  find "$TMPDIR/logs" -name testlog.txt | sort
  heard="$TMPDIR/logs/scaffold/heard/testlog.txt"; second="$TMPDIR/logs/scaffold/second/testlog.txt"
  echo "-- heard"; cat "$heard"; echo "-- second"; cat "$second"
  check own-file "$(holds "$heard" '^open testdata/own.txt$')" 1
  check planted "$(holds "$heard" '^open ../../README.md$')" 1
  check after-chdir "$(holds "$heard" '^open tsconfig.json$')" 1
  check second-read "$(holds "$second" '^open ../../Adamic.md$')" 1
  check child-unheard "$(holds "$heard" 'LICENSE-MIT')" 0
  check raw-unheard "$(holds "$heard" 'LICENSE-APACHE')" 0
  check init-unheard "$(holds "$heard" 'THIRD_PARTY')" 0
  check before-run-unheard "$(holds "$second" 'CLAUDE.md')" 0
  check passed-tests "$(grep -c '"Action":"pass".*"Test"' "$TMPDIR/exec.json")" "$(grep -c '"Action":"pass".*"Test"' "$TMPDIR/plain.json")"
  check tree-clean "$(git status --porcelain --ignore-submodules | wc -l | tr -d ' ')" 0
  echo "== a binary still held open for writing"
  cp /bin/true "$TMPDIR/busy.test"
  ( exec 9>> "$TMPDIR/busy.test"; sleep 1 ) &
  sleep 0.2
  bash scaffold/test-log-exec.sh "$TMPDIR/busy-logs" "$root" "$TMPDIR/busy.test"; check busy-binary-runs $? 0
  wait
  echo "== the reads held to the tree's keys"
  go run ./scaffold/readlogs "$TMPDIR/logs" "$root" > "$TMPDIR/read.txt" 2>&1; check read-exit $? 0
  cat "$TMPDIR/read.txt"
  check planted-named "$(holds "$TMPDIR/read.txt" '^FINDING .*/scaffold/heard README.md:')" 1
  check own-unnamed "$(holds "$TMPDIR/read.txt" '^FINDING .*own.txt')" 0
  ;;
real)
  # shellcheck disable=SC1091
  source go/setup/sandboxed-job.sh || exit 1
  sandboxed_products $real > "$TMPDIR/products.log" 2>&1 || { echo "products didn't settle"; tail -20 "$TMPDIR/products.log"; }
  go test -json -count=1 -timeout 0 $real > "$TMPDIR/warm.json" 2>&1; echo "warm exit $?"
  grep '"Action":"fail"' "$TMPDIR/warm.json" | head
  for round in 1 2 3; do
    start=$(date +%s%N); go test -json -count=1 -timeout 0 $real > "$TMPDIR/p.json" 2>&1; code=$?
    middle=$(date +%s%N); execRoad "$TMPDIR/logs-$round" $real > "$TMPDIR/e.json" 2>&1; execCode=$?
    end=$(date +%s%N)
    echo "round $round: plain $(( (middle - start) / 1000000 )) ms exit $code, logged $(( (end - middle) / 1000000 )) ms exit $execCode"
  done
  du -sh "$TMPDIR/logs-1"
  go run ./scaffold/readlogs "$TMPDIR/logs-1" "$root" > "$TMPDIR/read.txt" 2>&1; check read-exit $? 0
  cat "$TMPDIR/read.txt"
  ;;
*) echo "no mode"; exit 2 ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
