#!/usr/bin/env bash
# Proof of steward audit-reads (#dx89306): `bash scaffold/proof.sh <mode>`, mode tests, cache, mutants, generators,
# live or cohere. A scaffold kit, never landed.
set -u
failed=0
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then
    echo "PASS $name"
  else
    echo "FAIL $name"; tail -n 60 "$TMPDIR/step-$name.log"; failed=1
  fi
}
touched_go="go/command/steward go/compiler/build_cache"
mode="${1:-tests}"
case "$mode" in
tests)
  unformatted="$(gofmt -l $touched_go)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; gofmt -d $touched_go | head -80; failed=1; else echo "PASS gofmt"; fi
  step vet go vet ./go/command/steward/... ./go/compiler/build_cache/...
  step audit-reads go test -count=1 -v ./go/command/steward/audit_reads/
  grep -E "^(=== RUN|--- (PASS|FAIL)|PASS|FAIL|ok)" "$TMPDIR/step-audit-reads.log" | grep -v "=== RUN" | head -40
  step steward go test -count=1 ./go/command/steward/
  step steward-audit-command go test -count=1 -v -run 'AuditReads' ./go/command/steward/
  grep -E "^--- (PASS|FAIL)" "$TMPDIR/step-steward-audit-command.log"
  step build-cache-reader go test -count=1 -v -run 'TestATraceReader|TestATraceCall|TestTheStraceParsers|Settle' ./go/compiler/build_cache/
  grep -E "^--- (PASS|FAIL)" "$TMPDIR/step-build-cache-reader.log" | grep -E "TraceReader|TraceCall|FAIL"
  step unit-key go test -count=1 ./go/command/steward/unit_key/
  step unit-key-holding go test -count=1 -v -run 'TestAUnitKeysMatchersHoldWhatEachPartValuesAndNothingElse' ./go/command/steward/unit_key/
  grep -E "^--- (PASS|FAIL)" "$TMPDIR/step-unit-key-holding.log"
  ;;
cache)
  step build-cache-reader go test -count=1 -v -run 'TestATraceReader|TestTheStraceParsers|Settle' ./go/compiler/build_cache/
  grep -E "^--- (PASS|FAIL)" "$TMPDIR/step-build-cache-reader.log" | head -60
  step build-cache go test -count=1 ./go/compiler/build_cache/
  ;;
mutants)
  # Each row of audit_reads.mutants.md: its patch, then the one test it must turn red.
  python3 -I - go/command/steward/audit_reads/audit_reads.mutants.md > "$TMPDIR/mutants.rows" <<'PY'
import sys
for line in open(sys.argv[1]):
    cells = [cell.strip().strip("`") for cell in line.strip().strip("|").split("|")]
    if len(cells) == 5 and cells[2].endswith(".patch"):
        print(cells[2], cells[3])
PY
  [ "$(wc -l < "$TMPDIR/mutants.rows")" -eq 8 ] || { echo "FAIL the declaration holds $(wc -l < "$TMPDIR/mutants.rows") rows, want 8"; failed=1; }
  while read -r patch test_name; do
    name="$(basename "$patch" .patch)"
    if ! git apply "$patch"; then echo "FAIL mutant $name: its patch doesn't apply"; failed=1; continue; fi
    if go test -count=1 -run "^$test_name\$" ./go/command/steward/audit_reads/ > "$TMPDIR/mutant-$name.log" 2>&1; then
      echo "FAIL mutant $name survived"; failed=1
    elif grep -q -- "--- FAIL: $test_name (" "$TMPDIR/mutant-$name.log"; then
      echo "PASS mutant $name red on $test_name:"; grep -E "_test.go:[0-9]+:" "$TMPDIR/mutant-$name.log" | head -4 | cut -c1-240
    else
      echo "FAIL mutant $name failed some other way"; tail -n 30 "$TMPDIR/mutant-$name.log"; failed=1
    fi
    git apply -R "$patch" || { echo "FAIL mutant $name: its patch doesn't come back out"; failed=1; }
  done < "$TMPDIR/mutants.rows"
  step after-mutants go test -count=1 ./go/command/steward/audit_reads/
  ;;
generators)
  git rev-parse --verify HEAD > /dev/null 2>&1 || { echo "FAIL no git in the laid tree"; exit 1; }
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  if git diff --exit-code --stat -- . ':!scaffold' > "$TMPDIR/generators.diff" 2>&1; then
    echo "PASS generators-unchanged"
  else
    echo "FAIL generators-unchanged"; cat "$TMPDIR/generators.diff"; git diff -- . ':!scaffold' | head -120; failed=1
  fi
  ;;
live)
  git rev-parse --verify HEAD > /dev/null 2>&1 || { echo "FAIL no git in the laid tree"; exit 1; }
  root="$(pwd -P)"
  unit="$root/go/compiler/build_cache/module_graph"
  cat > "$TMPDIR/live-trace.txt" <<TRACE
100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201
201 chdir("$unit") = 0
201 execve("/tmp/go-build1/b001/module_graph.test", 0x0, 0x0) = 0 <executed "/tmp/go-build1/b001/module_graph.test">
201 openat(AT_FDCWD<$unit>, "module_graph.go", O_RDONLY|O_CLOEXEC) = 3<$unit/module_graph.go>
201 newfstatat(AT_FDCWD<$unit>, "$root/go.mod", 0x7ffd, 0) = 0
201 openat(AT_FDCWD<$unit>, "$root/go/compiler/build_cache/settle.go", O_RDONLY|O_CLOEXEC) = 3<$root/go/compiler/build_cache/settle.go>
201 openat(AT_FDCWD<$unit>, "$root/README.md", O_RDONLY|O_CLOEXEC) = 3<$root/README.md>
201 openat(AT_FDCWD<$unit>, "$root/libraries/cohere/README.md", O_RDONLY|O_CLOEXEC) = 3<$root/libraries/cohere/README.md>
201 newfstatat(AT_FDCWD<$unit>, "$root/libraries/cohere/no-such-tracked-file.out", 0x7ffd, 0) = 0
201 openat(AT_FDCWD<$unit>, "/proc/self/maps", O_RDONLY|O_CLOEXEC) = 3</proc/self/maps>
201 +++ exited with 0 +++
TRACE
  go run ./go/command/steward audit-reads "$TMPDIR/live-trace.txt" > "$TMPDIR/live.out" 2> "$TMPDIR/live.err"
  code=$?
  echo "live audit-reads exit=$code"; cat "$TMPDIR/live.out"; tail -n 20 "$TMPDIR/live.err"
  unit_path=github.com/system-inc/adamic/go/compiler/build_cache/module_graph
  why="no part of the key holds it"
  for file in README.md go/compiler/build_cache/settle.go libraries/cohere/README.md; do
    printf '%s\t%s\t201 module_graph.test\t%s\n' "$unit_path" "$file" "$why"
  done > "$TMPDIR/live.want"
  if [ "$code" = 1 ] && head -n 3 "$TMPDIR/live.out" | cmp -s - "$TMPDIR/live.want" && [ "$(wc -l < "$TMPDIR/live.out")" -eq 4 ] &&
    tail -n 1 "$TMPDIR/live.out" | grep -q "submodule 1,"; then
    echo "PASS live: the three reads outside module_graph's key are named, a file cohere tracks among them, its own file and a lookup of go.mod held, and a path cohere doesn't track counted apart"
  else
    echo "FAIL live"; failed=1
  fi
  ;;
cohere)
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
  ;;
*)
  echo "no mode $mode"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
