#!/usr/bin/env bash
# H1's proof kit for task #0g4eykb: `bash scaffold/h1proof.sh tests|keys|cohere`. A scaffold, never landed.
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
  git rm -q go/command/steward/unit_key/scaffold_reads_test.go
  step vet go vet ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/worker/...
  step tests go test -count=1 ./go/command/steward/... ./go/internal/reads_lines/...
  sites=go/command/steward/unit_key/build_sites
  floor=go/command/steward/unit_key/build_floor
  mutant inputs-always-covered "$floor/unit_judge.go" ./$floor/ '^TestAProductInputTheKeyDoesntReadKeysTheUnitWide$' \
    'if unread := judgment.unreadTracked(named); unread != "" {' 'if unread := judgment.unreadTracked(named); unread == "-" {'
  mutant inputs-not-walked "$sites/walk_group.go" ./$floor/ '^TestAProductInputTheKeyDoesntReadKeysTheUnitWide$' \
    'if site, found := scope.inputsSite(record); found {' 'if site, found := scope.inputsSite(record); found && false {'
  inputClass='^TestAProductInputTheWalkerCantReadIsResidueInItsOwnClass$'
  mutant unread-input-covered "$sites/walk_scope.go" ./$floor/ "$inputClass" \
    'site.Unknown = joinUnknown("", unknown...)' 'site.Unknown = ""'
  mutant input-row-in-sites-shadows "$floor/baseline.go" ./$floor/ "$inputClass" \
    'if productInputSite(site) {\n\t\treturn false' 'if productInputSite(site) {\n\t\treturn baseline.shadowed[name]'
  mutant input-row-in-class-unread "$floor/baseline.go" ./$floor/ "$inputClass" \
    'held.productInputShadowed[site] = true' '_ = site'
  mutant general-row-in-class-held "$floor/baseline.go" ./$floor/ "$inputClass" \
    'return productInputSite(site) && baseline.productInputShadowed[name]' 'return baseline.productInputShadowed[name]'
  mutant class-through-shadowed "$floor/floor.go" ./$floor/ "$inputClass" \
    'verdict.Held = append(verdict.Held, where)' 'verdict.Shadowed = append(verdict.Shadowed, where)'
  mutant held-before-read-whole "$floor/floor.go" ./$floor/ '^TestAProductInputTheFloorReadsIsWideWhateverTheClassHolds$' \
    'case siteReadWhole(site):\n\t\t\t\tverdict.Wide = append(verdict.Wide, where)\n\t\t\tcase floor.baseline.Holds(reading.ImportPath, site):\n\t\t\t\tverdict.Held = append(verdict.Held, where)' \
    'case floor.baseline.Holds(reading.ImportPath, site):\n\t\t\t\tverdict.Held = append(verdict.Held, where)\n\t\t\tcase siteReadWhole(site):\n\t\t\t\tverdict.Wide = append(verdict.Wide, where)'
  mutant reuse-refusal-dropped go/command/steward/whole_suite/verdict_plan.go ./go/command/steward/whole_suite/ \
    '^TestVerdictsReuseNoPassOfAPackageAProductInputHolds$' 'case len(keyed.held) > 0:' 'case len(keyed.held) < 0:'
  mutant append-reads-the-field "$sites/walk_scope.go" ./$sites/ '^TestBuildSiteAProductsInputFilesAreItsTargets$' \
    'appended.Args = append([]ast.Expr{&ast.Ident{Name: "nil"}}, call.Args[1:]...)' 'appended.Args = call.Args'
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  step generators-unchanged git diff --exit-code --stat -- go/command/steward/policy/
elif [ "$mode" = keys ] || [ "$mode" = keys-regenerated ]; then
  if [ "$mode" = keys-regenerated ]; then
    go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL reads_lines"; exit 1; }
    git diff --stat -- go/command/steward/policy/
    commit "the reads lines regenerated" || true
  fi
  # The floor's table and every key at this tree, then the comment-removed mutant: generator_test.go's one
  # declaration of go/internal/worker/wasm/*.mjs removed, and its files leave worker's key.
  go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/keys.jsonl" 2> "$TMPDIR/keys.err" ||
    { echo "FAIL unit_keys"; tail -5 "$TMPDIR/keys.err"; exit 1; }
  tail -1 "$TMPDIR/keys.jsonl"
  python3 -I -c 'import json,sys
for r in map(json.loads, open(sys.argv[1])):
    if "package" in r:
        print("KEY", r["package"], r.get("key") or "refused")
        for site in r.get("held") or []:
            print("HELD", r["package"], site)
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
elif [ "$mode" = same-keys ]; then
  # The head's unit_keys and the prior head's, each built from its own code, key one tree: the prior head's files put
  # back from scaffold/old and committed. Equal keys say the change moved reuse, not what a key holds.
  go build -o "$TMPDIR/keys-new" ./go/command/steward/unit_key/cmd/unit_keys || { echo "FAIL build new"; exit 1; }
  # Each is held as <path>.old, so go lists no package of them.
  (cd scaffold/old && find . -type f -name '*.old') | while read -r file; do
    cp "scaffold/old/$file" "${file%.old}"
  done
  git diff --stat -- go
  commit "the prior head's code put back"
  go build -o "$TMPDIR/keys-old" ./go/command/steward/unit_key/cmd/unit_keys || { echo "FAIL build old"; exit 1; }
  "$TMPDIR/keys-new" -floor none > "$TMPDIR/new.jsonl" 2> "$TMPDIR/new.err" || { echo "FAIL keys new"; tail -5 "$TMPDIR/new.err"; exit 1; }
  "$TMPDIR/keys-old" -floor none > "$TMPDIR/old.jsonl" 2> "$TMPDIR/old.err" || { echo "FAIL keys old"; tail -5 "$TMPDIR/old.err"; exit 1; }
  tail -1 "$TMPDIR/new.jsonl"; tail -1 "$TMPDIR/old.jsonl"
  python3 -I -c 'import json,sys
new = {r["package"]: r.get("key") for r in map(json.loads, open(sys.argv[1])) if "package" in r}
old = {r["package"]: r.get("key") for r in map(json.loads, open(sys.argv[2])) if "package" in r}
moved = sorted(p for p in new if new[p] != old.get(p))
print("SAME", len(new) - len(moved), "of", len(new), "moved", moved)
for r in map(json.loads, open(sys.argv[1])):
    for site in r.get("held") or []:
        print("HELD", r["package"], site)
sys.exit(1 if moved or set(new) != set(old) else 0)' "$TMPDIR/new.jsonl" "$TMPDIR/old.jsonl"
  step keys-equal test $? -eq 0
elif [ "$mode" = format ]; then
  # cohere with its fixes on, then what it rewrote: the house formatting of the files it names.
  git rm -q go/command/steward/unit_key/scaffold_reads_test.go 2>/dev/null
  commit "the scaffold's probe taken out"
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  echo "=== PATCH BEGIN"; git diff -- go; echo "=== PATCH END"
else
  git rm -q go/command/steward/unit_key/scaffold_reads_test.go 2>/dev/null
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
