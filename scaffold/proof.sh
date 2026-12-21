#!/usr/bin/env bash
# Proof of the compiler join reads head (task #0g4eykb): `bash scaffold/proof.sh <mode>`, mode one of generate,
# tests, keys and cohere. A scaffold, never landed.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
compilers="go/compiler/load go/compiler/lower go/compiler/native go/compiler/native_runtime go/compiler/javascript go/compiler/ir go/internal/flow go/command/adamic"

# mutant plants new for old in file, which must hold old once, runs the named test of package, which must fail on an
# assertion (a --- FAIL line, not a build error), and puts the file back.
mutant() {
  local name="$1" file="$2" package="$3" run="$4" old="$5" new="$6"
  cp "$file" "$TMPDIR/mutant.keep"
  if ! python3 -I - "$file" "$old" "$new" <<'PY'
import sys
path, old, new = sys.argv[1], sys.argv[2].encode().decode("unicode_escape"), sys.argv[3].encode().decode("unicode_escape")
text = open(path).read()
if text.count(old) != 1:
    sys.exit(1)
open(path, "w").write(text.replace(old, new))
PY
  then
    echo "FAIL mutant $name: its text isn't in $file once"; failed=1; return
  fi
  if go test -count=1 -run "$run" "$package" > "$TMPDIR/mutant-$name.log" 2>&1; then
    echo "FAIL mutant $name survived"; failed=1
  elif grep -q -- "--- FAIL" "$TMPDIR/mutant-$name.log"; then
    echo "PASS mutant $name red:"; grep -E "^\s*(--- FAIL|.*_test\.go:[0-9]+:)" "$TMPDIR/mutant-$name.log" | head -8
  else
    echo "FAIL mutant $name red without a failing test:"; tail -20 "$TMPDIR/mutant-$name.log"; failed=1
  fi
  cp "$TMPDIR/mutant.keep" "$file"
}

# keys prints every unit's key of the committed tree into $1, and its summary line.
keys() {
  go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$1" 2> "$1.err" || { echo "FAIL unit_keys"; tail -20 "$1.err"; failed=1; return 1; }
  tail -1 "$1"
}

# The inventory isn't the tree's: moved out first, so neither the generators nor cohere read it. keys leaves it, since
# unit_keys keys only a tree that is its commit.
if [ "$mode" != keys ]; then
  mkdir -p "$TMPDIR/inventory" && cp scaffold/inventory/main.go "$TMPDIR/inventory/main.go" &&
    git rm -q scaffold/inventory/main.go
fi
if [ "$mode" = generate ]; then
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  git diff --stat
  echo "=== PATCH BEGIN"
  git diff -- go/command/steward/policy/executors.txt go/command/steward/policy/compiler-dependencies.json
  echo "=== PATCH END"
  # The inventory imports go/internal/reads_lines, so it runs from under go/, copied there after the generators ran.
  mkdir -p go/internal/zz_inventory && cp "$TMPDIR/inventory/main.go" go/internal/zz_inventory/main.go
  go run ./go/internal/zz_inventory $compilers || { echo "FAIL inventory"; failed=1; }
elif [ "$mode" = tests ]; then
  step vet go vet ./go/internal/reads_lines/... ./go/command/steward/...
  step tests go test -count=1 ./go/internal/reads_lines/... ./go/command/steward/...
  class=go/internal/reads_lines/reads_class.go
  lines=go/internal/reads_lines/reads_lines.go
  keyer=go/command/steward/unit_key/keyer_reads.go
  mutant join-put-back "$keyer" ./go/command/steward/unit_key/ '^TestAUnitKeyLeavesOutAReadItsCompilersGuardTestsAloneDeclare$' \
    'if !joined || !keyer.unjoined(directory, readsMark{path: each, kind: kind}) {' 'if true {'
  mutant candidate-mark-alone "$keyer" ./go/command/steward/unit_key/ '^TestAUnitKeyLeavesOutAReadItsCompilersGuardTestsAloneDeclare$' \
    'for _, source := range keyer.executors {\n\t\tif !source.entries[directory].guardOnly[mark] {' \
    'for _, source := range keyer.executors[len(keyer.executors)-1:] {\n\t\tif !source.entries[directory].guardOnly[mark] {'
  mutant inventory-ignored "$keyer" ./go/command/steward/unit_key/ '^TestAUnitKeyLeavesOutAReadItsCompilersGuardTestsAloneDeclare$' \
    'if !keyer.inventoried[directory] || len(keyer.executors) == 0 {' 'if len(keyer.executors) == 0 {'
  mutant call-graph "$class" ./go/internal/reads_lines/ '^TestEachReadsCommentsClassIsWhatReachesItsDeclaration$' \
    'if identifier, isIdentifier := each.(*ast.Ident); isIdentifier {\n\t\t\t\treferences[identifier.Name] = true\n\t\t\t}' \
    'if call, isCall := each.(*ast.CallExpr); isCall {\n\t\t\t\tif identifier, isIdentifier := call.Fun.(*ast.Ident); isIdentifier {\n\t\t\t\t\treferences[identifier.Name] = true\n\t\t\t\t}\n\t\t\t}'
  mutant product-as-guard "$class" ./go/internal/reads_lines/ '^TestEachReadsCommentsClassIsWhatReachesItsDeclaration$' \
    'case testFile && runsAs(name, productPrefix):\n\t\treturn productRoot' 'case testFile && runsAs(name, productPrefix):\n\t\treturn guardRoot'
  mutant nontest-as-guard go/internal/reads_lines/reads_classifier.go ./go/internal/reads_lines/ '^TestAGuardOnlyLineMarksALineOnlyGuardTestsDeclare$' \
    'return NonTest, nil' 'return Guard, nil'
  mutant render-drops-marks "$lines" ./go/internal/reads_lines/ '^TestRenderWritesEachGuardOnlyLineAfterTheReadsLinesInPlaceOfTheOldOnes$' \
    'if line.GuardOnly {' 'if false {'
  mutant parse-reads-mark-as-rule go/command/steward/gate/executors/policy.go ./go/command/steward/gate/executors/ '^TestExecutorsParseReadsTheGatesRulesInFileOrder$' \
    '|| reads_lines.IsReadsLine(line) ||\n\t\t\treads_lines.IsGuardOnlyLine(line):' '|| reads_lines.IsReadsLine(line):'
  mutant drift-ignores-marks go/command/steward/plan/reads.go ./go/command/steward/plan/ '^TestReadsNamesAGuardOnlyLineTheCommentsDontMake$' \
    'if reads_lines.IsReadsLine(line) || reads_lines.IsGuardOnlyLine(line) {' 'if reads_lines.IsReadsLine(line) {'
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  step generators-unchanged git diff --exit-code --stat -- go/command/steward/policy/
elif [ "$mode" = keys ]; then
  keys "$TMPDIR/before.jsonl"
  python3 -I -c 'import json,sys
for line in open(sys.argv[1]):
    record = json.loads(line)
    if "package" in record:
        print("KEY", record["package"], record.get("key") or "refused")' "$TMPDIR/before.jsonl"
  printf '\n// An edit no test reads, made by the proof to see which keys it moves.\n' >> go/command/steward/whole_suite/verdicts_test.go
  git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false commit -q -am "proof: edit verdicts_test.go" || { echo "FAIL commit"; failed=1; }
  keys "$TMPDIR/after.jsonl"
  python3 -I -c 'import json,sys
def read(name):
    return {r["package"]: r.get("key") or r.get("refusal") for r in map(json.loads, open(name)) if "package" in r}
before, after = read(sys.argv[1]), read(sys.argv[2])
moved = sorted(name for name in after if before.get(name) != after[name])
print("EDIT MOVED", len(moved), "of", len(after))
for name in moved:
    print("MOVED", name)' "$TMPDIR/before.jsonl" "$TMPDIR/after.jsonl"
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
for finding in findings[:60]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings else 0)
PY
  step cohere-zero test $? -eq 0
fi
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
