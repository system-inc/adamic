#!/usr/bin/env bash
# Proof of the KeyTooNarrow head: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
plan=go/command/steward/whole_suite/verdict_plan.go
mutant() {
  local name="$1" old="$2" new="$3" plan="${4:-$plan}"
  cp "$plan" "$TMPDIR/plan.go.keep"
  python3 -I - "$plan" "$old" "$new" <<'PY' || { echo "FAIL mutant $name: its text isn't in the file once"; failed=1; return; }
import sys
path, old, new = sys.argv[1], sys.argv[2].encode().decode("unicode_escape"), sys.argv[3].encode().decode("unicode_escape")
text = open(path).read()
if text.count(old) != 1:
    sys.exit(1)
open(path, "w").write(text.replace(old, new))
PY
  if go test -count=1 ./go/command/steward/whole_suite/ > "$TMPDIR/mutant-$name.log" 2>&1; then
    echo "FAIL mutant $name survived"; failed=1
  else
    echo "PASS mutant $name red:"; grep -E "^(--- FAIL|FAIL|.*\.go:[0-9]+:)" "$TMPDIR/mutant-$name.log" | head -8
  fi
  cp "$TMPDIR/plan.go.keep" "$plan"
}
if [ "$mode" = mutant1 ]; then
  mutant comparison-dropped 'if plan.compared != "" {' 'if false {' go/command/steward/whole_suite/whole_suite.go
elif [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/...
  step tests go test -count=1 ./go/command/steward/...
  mutant comparison-dropped 'if plan.compared != "" {' 'if false {' go/command/steward/whole_suite/whole_suite.go
  mutant compared-when-not-cold 'if replayNone {\n\t\tverdictsSaid(stepContext, "this Integrate is a cold run' 'if !replayNone {\n\t\tverdictsSaid(stepContext, "this Integrate is a cold run'
  mutant passing-compared-too 'if !failedPackages[importPath] {' 'if false {'
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  step generators-unchanged git diff --exit-code --stat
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
