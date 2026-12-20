#!/usr/bin/env bash
# Proof of the fork lock head: `bash scaffold/proof.sh <tests|stress|mutant|cohere>`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
file=go/command/adamic/command_guards_test.go
# Tests that fork a child of the test binary, run beside the one that copies the binary and runs the copy.
forking='^(TestVersionNamesTheNpmLauncherThatRunsIt|TestUsageExitStatus|TestHelpPrintsUsageToStdout|TestBuildOutputMisplacedNamesTheOrder|TestVersionNamesEveryOtherAdamicOnThePath|TestVersionWithNoOtherAdamicIsUnchanged)$'
# stress <name> <seconds>: runs of 50 counts each at -parallel 64 for about <seconds>, stopping at the first that fails,
# with twice nproc busy loops beside them, so a forked child waits for a core before it execs and holds the copy's
# open file longer. The build goes first, outside the budget. Prints each run's result and how many text file busy
# lines its log holds, and returns 1 if any run failed.
stress() {
  local name="$1" budget="$2" round=0 busy started code burner
  go test -count=1 -run '^$' ./go/command/adamic/ > "$TMPDIR/stress-$name-build.log" 2>&1 || { cat "$TMPDIR/stress-$name-build.log"; return 2; }
  local burners=()
  for _ in $(seq 1 $(( $(nproc) * 2 ))); do
    bash -c 'while :; do :; done' &
    burners+=("$!")
  done
  echo "stress $name: ${#burners[@]} busy loops beside it"
  local begun=$SECONDS
  code=0
  while [ $((SECONDS - begun)) -lt "$budget" ]; do
    round=$((round + 1))
    started=$SECONDS
    go test -count=50 -run "$forking" -parallel 64 ./go/command/adamic/ > "$TMPDIR/stress-$name-$round.log" 2>&1
    code=$?
    busy=$(grep -c "text file busy" "$TMPDIR/stress-$name-$round.log")
    echo "stress $name round $round: exit=$code, text file busy lines=$busy, $((SECONDS - started)) s"
    if [ "$code" != 0 ]; then
      grep -E "^(--- FAIL|FAIL|ok|.*\.go:[0-9]+:)" "$TMPDIR/stress-$name-$round.log" | head -12
      break
    fi
  done
  for burner in "${burners[@]}"; do
    kill "$burner"
  done
  wait "${burners[@]}" 2> /dev/null
  echo "stress $name: $round rounds, $((round * 50)) counts, in $((SECONDS - begun)) s"
  [ "$code" = 0 ]
}
edit() {
  python3 -I - "$file" "$1" "$2" <<'PY'
import sys
path, old, new = sys.argv[1], sys.argv[2].encode().decode("unicode_escape"), sys.argv[3].encode().decode("unicode_escape")
text = open(path).read()
if text.count(old) != 1:
    sys.exit(1)
open(path, "w").write(text.replace(old, new))
PY
}
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/adamic/
  # The job's shell sourced the helpers, but this script is a child of it and has none of its functions.
  source go/setup/sandboxed-job.sh
  step products sandboxed_products ./go/command/adamic/
  step tests go test -count=1 ./go/command/adamic/
elif [ "$mode" = stress ]; then
  go version
  nproc
  step stress-head stress head 360
elif [ "$mode" = mutant ]; then
  go version
  nproc
  cp "$file" "$TMPDIR/guards.keep"
  if edit '\tsyscall.ForkLock.RLock()\n\tdefer syscall.ForkLock.RUnlock()\n' ''; then
    sed -i 's/^\t"syscall"$//' "$file"
    if stress lock-dropped 360; then
      echo "FAIL mutant lock-dropped survived: no text file busy in the stress"; failed=1
    elif grep -q "text file busy" "$TMPDIR"/stress-lock-dropped-*.log; then
      echo "PASS mutant lock-dropped red with text file busy"
    else
      echo "FAIL mutant lock-dropped red, but not with text file busy"; failed=1
    fi
  else
    echo "FAIL mutant lock-dropped: its text isn't in the file once"; failed=1
  fi
  cp "$TMPDIR/guards.keep" "$file"
else
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  tail -c 3000 "$TMPDIR/cohere.err"
  python3 -I - "$TMPDIR/cohere.json" <<'PY'
import json, sys
kinds = {}
findings = []
for line in open(sys.argv[1]):
    line = line.strip()
    if not line:
        continue
    record = json.loads(line)
    kinds[record.get("kind")] = kinds.get(record.get("kind"), 0) + 1
    if record.get("kind") == "finding":
        findings.append(record)
    if record.get("kind") == "summary":
        print("summary:", json.dumps(record)[:1500])
print("kinds:", kinds)
print("findings:", len(findings))
for finding in findings[:40]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings else 0)
PY
  step cohere-zero test $? -eq 0
fi
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
