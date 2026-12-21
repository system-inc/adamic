#!/usr/bin/env bash
# H3 (a)'s proof kit for task #0g4eykb: `bash scaffold/h3aproof.sh tests|keys|settled|cohere`. A scaffold, never landed.
set -u
failed=0
mode="${1:-tests}"
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -am "$1"; }
# mutant plants new for old in file (each once), runs the named test, which must fail on an assertion, and restores it.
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
    echo "PASS mutant $name red:"; grep -E "^\s*(--- FAIL|.*_test\.go:[0-9]+:)" "$TMPDIR/mutant-$name.log" | head -6
  else
    echo "FAIL mutant $name red without a failing test:"; tail -15 "$TMPDIR/mutant-$name.log"; failed=1
  fi
  cp "$TMPDIR/mutant.keep" "$file"
}
if [ "$mode" = tests ]; then
  git rm -q go/command/steward/unit_key/scaffold_settled_test.go
  step vet go vet ./go/command/steward/...
  step tests go test -count=1 ./go/command/steward/...
  keyer=go/command/steward/unit_key
  mutant derived-join-removed "$keyer/keyer.go" ./$keyer/ '^TestAUnitKeyHoldsThePackagesItsSettleWaitsOn$' \
    'settledPackages(keyer.waits, directory, keyer.compilers[directory], keyer.directories),' 'nil,'
  mutant unwaiting-unit-gains "$keyer/settle_waits.go" ./$keyer/ '^TestAUnitKeyHoldsThePackagesItsSettleWaitsOn$' \
    'if settled[waitPackage(test)] {' 'if true {'
  mutant candidate-wait-unread "$keyer/keyer.go" ./$keyer/ '^TestAWaitTheCandidateAddsMovesTheUnitsThatWaitOnIt$' \
    '{"the candidate'"'"'s " + ProductOrderPath, policy.CandidateProductOrder},' '{"the candidate'"'"'s " + ProductOrderPath, nil},'
  directories='^TestTheDirectoriesAWaitCanNameAreTheTreesPackages$'
  mutant other-packages-kept "$keyer/keyer.go" ./$keyer/ "$directories" \
    'if !keyer.treePackage(listed) {\n\t\t\tcontinue' 'if false {\n\t\t\tcontinue'
  mutant variants-kept "$keyer/keyer.go" ./$keyer/ "$directories" \
    'if !keyer.treePackage(listed) {\n\t\t\tcontinue' 'if !strings.HasPrefix(listed.ImportPath, keyer.listing.module+"/") {\n\t\t\tcontinue'
  mutant scheme-unchanged "$keyer/parts.go" ./$keyer/ '^TestAKeyHashesTheSchemeANewlineAndTheCanonicalText$' \
    'const Scheme = "adamic-unit-v4"' 'const Scheme = "adamic-unit-v3"'
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  step generators-unchanged git diff --exit-code --stat -- go/command/steward/policy/
elif [ "$mode" = settled ]; then
  SETTLED_ROOT=$PWD go test -count=1 -run '^TestScaffoldSettledPackages$' -v ./go/command/steward/unit_key/ 2>&1 |
    grep -o 'SETTLED .*' || { echo "FAIL settled"; failed=1; }
elif [ "$mode" = keys ]; then
  git rm -q go/command/steward/unit_key/scaffold_settled_test.go 2>/dev/null && commit "the scaffold's probe taken out"
  # The floor's table and every key at this tree, then the comment-removed mutant: generator_test.go's one
  # declaration of go/internal/worker/wasm/*.mjs removed, and its files leave worker's key.
  go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/keys.jsonl" 2> "$TMPDIR/keys.err" ||
    { echo "FAIL unit_keys"; tail -5 "$TMPDIR/keys.err"; exit 1; }
  tail -1 "$TMPDIR/keys.jsonl"
  python3 -I -c 'import json,sys
for r in map(json.loads, open(sys.argv[1])):
    if "package" in r:
        print("KEY", r["package"], r.get("key") or "refused")
        for site in r.get("wide") or []:
            print("WIDE", r["package"], site)' "$TMPDIR/keys.jsonl"
  if [ -e go/command/steward/unit_key/scaffold_reads_test.go ]; then
    reads() { READS_ROOT=$PWD READS_PACKAGE=github.com/system-inc/adamic/go/internal/worker go test -count=1 \
      -run '^TestScaffoldUnitReads$' -v ./go/command/steward/unit_key/ 2>&1 | grep '^READ '; }
    before=$(reads | grep -c 'go/internal/worker/wasm/generate.mjs')
    python3 -I - go/internal/worker/generator_test.go <<'PY'
import sys
path = sys.argv[1]
text = open(path).read()
line = "\t// Reads: go/internal/worker/wasm/*.mjs\n"
assert text.count(line) == 1
open(path, "w").write(text.replace(line, ""))
PY
    go run ./go/internal/reads_lines/cmd/reads_lines -write && commit "the comment removed"
    after=$(reads | grep -c 'go/internal/worker/wasm/generate.mjs')
    echo "MUTANT comment-removed: go/internal/worker/wasm/generate.mjs in worker's reads $before before, $after after"
    [ "$before" = 1 ] && [ "$after" = 0 ] && echo "PASS mutant comment-removed red" || { echo "FAIL mutant comment-removed"; failed=1; }
  fi
elif [ "$mode" = format ]; then
  # cohere with its fixes on, then what it rewrote: the house formatting of the files it names.
  git rm -q go/command/steward/unit_key/scaffold_settled_test.go 2>/dev/null
  commit "the scaffold's probe taken out"
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  echo "=== PATCH BEGIN"; git diff -- go; echo "=== PATCH END"
else
  git rm -q go/command/steward/unit_key/scaffold_settled_test.go 2>/dev/null
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  python3 -I - "$TMPDIR/cohere.json" <<'PY'
import json, sys
findings = []
for line in open(sys.argv[1]):
    line = line.strip()
    if line:
        record = json.loads(line)
        if record.get("kind") == "finding":
            findings.append(record)
        if record.get("kind") == "summary":
            print("summary:", record.get("label"), record.get("verdict"), "findings", record.get("findings"))
print("findings:", len(findings))
for finding in findings[:60]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings else 0)
PY
  step cohere-zero test $? -eq 0
fi
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
