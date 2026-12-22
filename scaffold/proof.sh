#!/usr/bin/env bash
# Proof of the Tests step's reads audit (#mytpbkm): `bash scaffold/proof.sh <mode>`, mode record, tests, mutants,
# floor or cohere. A scaffold kit, never landed.
set -u
failed=0
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then
    echo "PASS $name"
  else
    echo "FAIL $name"; tail -n 120 "$TMPDIR/step-$name.log"; failed=1
  fi
}
audits=go/command/steward/audit_reads
suites=go/command/steward/whole_suite
case "${1:-tests}" in
record)
  # The script's tool runs, said again by the real tools and kept as one tar; then replayed as the tests read them.
  step vet go vet ./$audits/ ./$suites/ ./go/command/steward/
  [ "$failed" = 0 ] || { echo KIT FAIL; exit 1; }
  # The recorded half replays the recordings this run replaces, so only the real half's failures count here; the
  # replay step below judges the new ones.
  env ADAMIC_STEWARD_REAL_TOOLS=1 ADAMIC_STEWARD_RECORD=1 go test -count=1 -v -run '^TestWholeSuite' ./$suites/ > "$TMPDIR/step-real.log" 2>&1
  echo "real passes: $(grep -c -E '^    --- PASS: .*/RealTools' "$TMPDIR/step-real.log")"
  if grep -E '^    --- FAIL: .*/RealTools' "$TMPDIR/step-real.log"; then failed=1; tail -n 120 "$TMPDIR/step-real.log"; fi
  grep -E '^    --- (PASS|FAIL): TestWholeSuiteNamesAReadOutsideAPackagesKey' "$TMPDIR/step-real.log"
  git status --short | grep -v scaffold
  step replay go test -count=1 ./$suites/
  git ls-files -m -o --exclude-standard -- $suites/testdata/tool_runs > "$TMPDIR/recorded.txt"
  wc -l < "$TMPDIR/recorded.txt"
  tar -czf recordings.tgz -T "$TMPDIR/recorded.txt"; ls -l recordings.tgz
  ;;
tests)
  unformatted="$(gofmt -l $audits $suites)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; failed=1; else echo "PASS gofmt"; fi
  step vet go vet ./go/command/steward/...
  step tests go test -count=1 -v ./go/command/steward/... ./go/internal/compiler_census/ ./go/internal/reads_lines/
  grep -E "^(--- FAIL|ok|FAIL)" "$TMPDIR/step-tests.log"
  grep -E "^--- PASS.*(TestLog|Chdir|PackagesKey|OutsideItsKey|LinesOfTheirRoom)" "$TMPDIR/step-tests.log"
  ;;
mutants)
  python3 -I - $audits/audit_reads.mutants.md $suites/test_reads.mutants.md $suites/verdict_plan.mutants.md go/command/steward/unit_key/names.mutants.md > "$TMPDIR/mutants.rows" <<'PY'
import sys
for name in sys.argv[1:]:
    for line in open(name):
        cells = [cell.strip().strip("`") for cell in line.strip().strip("|").split("|")]
        if len(cells) == 5 and cells[2].endswith(".patch"):
            print(cells[2], cells[3], cells[4].split("./")[-1])
PY
  [ "$(wc -l < "$TMPDIR/mutants.rows")" -eq 52 ] || { echo "FAIL the declarations hold $(wc -l < "$TMPDIR/mutants.rows") rows, want 52"; failed=1; }
  while read -r patch test_name package; do
    name="$(basename "$patch" .patch)"
    if ! git apply "$patch"; then echo "FAIL mutant $name: its patch doesn't apply"; failed=1; continue; fi
    if go test -count=1 -run "^$test_name\$" "./$package" > "$TMPDIR/mutant-$name.log" 2>&1; then
      echo "FAIL mutant $name survived $test_name"; failed=1
    elif grep -q -- "--- FAIL: $test_name (" "$TMPDIR/mutant-$name.log"; then
      echo "PASS mutant $name red on $test_name: $(grep -E "_test.go:[0-9]+:" "$TMPDIR/mutant-$name.log" | head -1 | cut -c1-160)"
    else
      echo "FAIL mutant $name failed some other way"; tail -n 30 "$TMPDIR/mutant-$name.log"; failed=1
    fi
    git apply -R "$patch" || { echo "FAIL mutant $name: its patch doesn't come back out"; failed=1; }
  done < "$TMPDIR/mutants.rows"
  ;;
floor)
  root="$(pwd -P)"
  printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/floor_probe/main.go":"%s/scaffold/testdata/floor_probe.go.txt"}}' \
    "$root" "$root" > "$TMPDIR/floor-overlay.json"
  step build-probe go build -overlay "$TMPDIR/floor-overlay.json" -o "$TMPDIR/floor_probe" ./go/command/steward/unit_key/cmd/floor_probe
  "$TMPDIR/floor_probe" > "$TMPDIR/floor.txt" 2>&1; echo "probe exit=$?"
  grep -E "^(WIDE|REFUSED|OPEN|FLOOR)" "$TMPDIR/floor.txt" | head -40
  # main keys go/tests/oracle wide at this one call since #394 (its row lands with #r1dj746); any other is this change's.
  known='WIDE github.com/system-inc/adamic/go/tests/oracle go/tests/oracle/library_node_watch_test.go:409 {"callHash":"f982dfc39b33346edf62ab4168749c5360384935086a757a024b23ec6b9fc776",'
  [ "$(grep -c "^WIDE" "$TMPDIR/floor.txt")" = 1 ] && grep -qF "$known" "$TMPDIR/floor.txt" &&
    grep -q "^FLOOR units [0-9]* wide 1 refused 0" "$TMPDIR/floor.txt" || { echo "FAIL the floor"; failed=1; }
  ;;
cohere)
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  tail -n 15 "$TMPDIR/cohere.err"; grep -v '"kind":"finding"' "$TMPDIR/cohere.json" | cut -c1-600 | tail -n 12
  python3 -I - "$TMPDIR/cohere.json" <<'PY'
import json, sys
findings = []
for line in open(sys.argv[1]):
    line = line.strip()
    if line:
        record = json.loads(line)
        if record.get("kind") == "finding":
            findings.append(record)
print("findings:", len(findings))
for finding in findings[:40]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings else 0)
PY
  step cohere-zero test $? -eq 0
  ;;
cost)
  root="$(pwd -P)"
  export ADAMIC_GATE_UNCACHED=1 GOFLAGS="-buildvcs=false"
  export COST_TREE="$root" COST_PACKAGES="./go/internal/reads_lines ./go/internal/split ./go/internal/regexp ./go/internal/compiler_census ./go/internal/build_log ./go/command/steward/audit_reads ./go/command/steward/plan ./go/command/steward/policy ./go/command/steward/gate"
  # The job's shell read these functions and a child shell doesn't inherit them.
  source go/setup/sandboxed-job.sh || exit 1
  sandboxed_typescript_source || exit 1
  sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  # shellcheck disable=SC2086
  sandboxed_products $COST_PACKAGES > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -20 "$TMPDIR/products.log"; exit 1; }
  printf '{"Replace":{"%s/%s/cost_scaffold_test.go":"%s/scaffold/testdata/cost_test.go.txt"}}' "$root" "$suites" "$root" > "$TMPDIR/cost-overlay.json"
  step cost go test -overlay "$TMPDIR/cost-overlay.json" -count=1 -v -timeout 0 -run '^TestScaffoldCost$' ./$suites/
  grep -A40 'COST round\|SAID' "$TMPDIR/step-cost.log" | cut -c1-420
  ;;
whole)
  root="$(pwd -P)"
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
  export GOFLAGS="-buildvcs=false -trimpath"
  source go/setup/sandboxed-job.sh || exit 1
  printf '{"Replace":{"%s/%s/whole_scaffold_test.go":"%s/scaffold/testdata/whole_test.go.txt"}}' "$root" "$suites" "$root" > "$TMPDIR/whole-overlay.json"
  # Built first, so a mistake in the kit costs a minute and not the suite.
  step whole-build go test -overlay "$TMPDIR/whole-overlay.json" -count=1 -run '^$' ./$suites/
  [ "$failed" = 0 ] || exit 1
  sandboxed_typescript_source || exit 1
  sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  packages=
  for directory in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...); do packages="$packages ./${directory#"$PWD"/}"; done
  export COST_TREE="$root" COST_PACKAGES="$packages"
  # shellcheck disable=SC2086
  sandboxed_products $packages > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -20 "$TMPDIR/products.log"; exit 1; }
  step whole go test -overlay "$TMPDIR/whole-overlay.json" -count=1 -v -timeout 0 -run '^TestScaffoldWhole$' ./$suites/
  grep -A14 'WHOLE' "$TMPDIR/step-whole.log" | cut -c1-430
  ;;
leaves-out)
  # The mutant whose run a recording can't hold, over the real tools: the fill has to skip the package for the test to
  # go red.
  patch=$suites/testdata/mutants/fill-leaves-out-a-laid-pass.patch
  git apply "$patch" || { echo "FAIL its patch doesn't apply"; exit 1; }
  for name in TestWholeSuiteFillNamesAPassItContradicts TestWholeSuiteFillRunsEveryPackageThoughTheSharedViewHoldsItsPass; do
    ADAMIC_STEWARD_REAL_TOOLS=1 go test -count=1 -v -run "^$name\$/^RealTools\$" ./$suites/ > "$TMPDIR/$name.log" 2>&1
    if grep -q "^    --- FAIL: $name/RealTools" "$TMPDIR/$name.log" && grep -q "reuses its pass recorded at" "$TMPDIR/$name.log"; then
      echo "PASS red over the real tools, the package left out: $name"
    else
      echo "FAIL $name"; failed=1
    fi
    grep -E "_test.go:[0-9]+:|reuses its pass" "$TMPDIR/$name.log" | cut -c1-260 | head -4
  done
  ;;
*)
  echo "no mode $1"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
