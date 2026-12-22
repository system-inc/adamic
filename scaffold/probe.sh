#!/usr/bin/env bash
# The reads the whole-suite test log found, declared (#0g4eykb). A scaffold kit, never landed.
source scaffold/common.sh
listed="go/command/adamic go/command/adamic/tree_walk go/command/adamic_gate/parallel_census go/command/adamic_meter go/command/adamic_performance go/command/adamic_performance/no_reader go/command/adamic_test262 go/compiler/build_cache go/compiler/ir go/compiler/load go/compiler/lower go/compiler/lower/first_link_phases go/compiler/native go/compiler/native/runtime_products go/internal/acheck go/internal/apple/generate go/internal/compiler_census go/internal/conformance go/internal/dry go/internal/flow go/internal/fresh go/internal/reads_lines go/internal/regexp go/internal/split go/internal/unicode_properties go/internal/worker go/internal/worker/wasm go/performance go/progress/adapted_tree/census go/progress/census/latent go/progress/census/latent/import_clean go/progress/census/latent/overlay_text go/progress/census/latent/state_copy go/progress/census/scan-all go/tests/cohere_settings go/tests/oracle go/tests/oracle/count_products"
root="$(pwd -P)"
overlaid() { printf '{"Replace":{"%s/%s":"%s/scaffold/%s"}}' "$root" "$1" "$root" "$2"; }
case "$mode" in
generate)
  go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo FAIL generate; exit 1; }
  echo "=== LINES BEGIN"; git diff -- go/command/steward/policy/executors.txt; echo "=== LINES END" ;;
tests)
  [ -f scaffold/generate-first ] && { go run ./go/internal/reads_lines/cmd/reads_lines -write && commit "the generated lines" || exit 1; }
  # shellcheck disable=SC2046
  formatted $(git diff --name-only --diff-filter=AM HEAD -- '*.go'; grep '^+++ b/.*\.go$' scaffold/reads.patch | cut -c7-)
  step vet go vet ./go/...
  step generated go test -count=1 -v -run '^TestTheReadsLinesAreGenerated$' ./go/internal/reads_lines/
  grep -E "lines, as generated|^--- " "$TMPDIR/step-generated.log"
  step steward go test -count=1 -timeout 0 ./go/command/steward/... ./go/internal/reads_lines/... ./go/internal/compiler_census/... ./go/internal/adamic_lint/...
  grep -E "^(FAIL|---)" "$TMPDIR/step-steward.log"; grep -c "^ok" "$TMPDIR/step-steward.log" ;;
census)
  python3 -I scaffold/run-tools.py.txt --reads-census --tree . --tools . > "$TMPDIR/census.txt" 2> "$TMPDIR/census.err"; code=$?
  echo "reads census exit $code, $(wc -l < "$TMPDIR/census.txt") findings"; head -20 "$TMPDIR/census.txt"; tail -3 "$TMPDIR/census.err"
  [ "$code" = 0 ] || failed=1
  # The control: the same census over a comment naming no path must find it.
  cp go/internal/split/typed_arrays_test.go "$TMPDIR/control.keep"
  printf '\n// Reads: go/no/such/file.txt\n' >> go/internal/split/typed_arrays_test.go
  python3 -I scaffold/run-tools.py.txt --reads-census --tree . --tools . > "$TMPDIR/census-control.txt" 2>&1 && { echo "FAIL the census control found nothing"; failed=1; }
  echo "control:"; head -3 "$TMPDIR/census-control.txt" | cut -c1-240
  cp "$TMPDIR/control.keep" go/internal/split/typed_arrays_test.go
  git apply -R scaffold/reads.patch || { echo FAIL base; exit 1; }
  commit "the base" && git apply scaffold/reads.patch && commit "the change"
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify --step Plan > "$TMPDIR/plan.log" 2>&1; echo "plan exit $?"
  tail -40 "$TMPDIR/plan.log" | cut -c1-300 ;;
keys)
  overlaid go/command/steward/unit_key/cmd/holds/main.go holds.go.txt > "$TMPDIR/holds.json"
  step build-holds go build -overlay "$TMPDIR/holds.json" -o "$TMPDIR/holds" ./go/command/steward/unit_key/cmd/holds
  step build-keys go build -o "$TMPDIR/unit_keys" ./go/command/steward/unit_key/cmd/unit_keys
  [ "$failed" = 0 ] || { ending; }
  policy=go/command/steward/policy
  sides() { cp $policy/executors.txt "$TMPDIR/executors-$1.txt"
    "$TMPDIR/holds" > "$TMPDIR/holds-$1.jsonl" || { echo "FAIL holds $1"; tail -3 "$TMPDIR/holds-$1.jsonl" | cut -c1-300; failed=1; }
    "$TMPDIR/unit_keys" -floor none > "$TMPDIR/keys-$1.jsonl" 2>&1; echo "$1: $(tail -1 "$TMPDIR/keys-$1.jsonl")"; }
  sides after
  git apply -R scaffold/reads.patch && commit "the base" || { echo FAIL base; exit 1; }
  sides before
  grep '^+++ b/' scaffold/reads.patch | cut -c7- > "$TMPDIR/changed.txt"
  git ls-files -s | awk '$1=="160000"{print $4}' > "$TMPDIR/gitlinks.txt"
  python3 -I scaffold/compare.py.txt "$TMPDIR/holds-before.jsonl" "$TMPDIR/holds-after.jsonl" "$TMPDIR/executors-before.txt" "$TMPDIR/executors-after.txt" \
    $policy/compiler-dependencies.json "$TMPDIR/changed.txt" "$TMPDIR/gitlinks.txt" scaffold/history.json.txt || { echo "FAIL compare"; failed=1; }
  # The control: a line hidden from the comparison leaves its files gained by no line.
  grep -v '^reads go/tests/oracle Adamic.md' "$TMPDIR/executors-after.txt" > "$TMPDIR/executors-control.txt"
  python3 -I scaffold/compare.py.txt "$TMPDIR/holds-before.jsonl" "$TMPDIR/holds-after.jsonl" "$TMPDIR/executors-before.txt" "$TMPDIR/executors-control.txt" \
    $policy/compiler-dependencies.json "$TMPDIR/changed.txt" "$TMPDIR/gitlinks.txt" scaffold/history.json.txt > "$TMPDIR/control.txt" && { echo "FAIL the control found nothing"; failed=1; }
  grep BROKEN "$TMPDIR/control.txt" | head -2 | sed 's/^/control: /' ;;
probe)
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
  source go/setup/sandboxed-job.sh || exit 1
  goroot="$(go env GOROOT)"; deps=testing/internal/testdeps/deps.go
  python3 -I scaffold/testdeps_patch.py.txt "$goroot/src/$deps" "$TMPDIR/deps.go" || exit 1
  printf '{"Replace":{"%s":"%s"}}' "$goroot/src/$deps" "$TMPDIR/deps.go" > "$TMPDIR/sites.json"
  overlaid go/command/steward/audit_reads/cmd/readlogs/main.go readlogs.go.txt > "$TMPDIR/readlogs.json"
  go build -overlay "$TMPDIR/readlogs.json" -o "$TMPDIR/readlogs" ./go/command/steward/audit_reads/cmd/readlogs || exit 1
  sandboxed_typescript_source || exit 1
  sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  [ $# -gt 1 ] && listed="${*:2}"
  if [ -f scaffold/generate-first ]; then
    go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo FAIL generate; exit 1; }
    echo "=== LINES"; git diff -- go/command/steward/policy/executors.txt | grep '^[-+]reads'; commit "the generated lines" || exit 1
  fi
  if [ "${listed#allbut }" != "$listed" ]; then left="${listed#allbut }"; listed="$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./... | sed "s|^$root/||" | grep -vxF "$left" | tr '\n' ' ')"; fi
  [ "$listed" = all ] && listed="$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./... | sed "s|^$root/||" | tr '\n' ' ')"
  echo "packages $(echo $listed | wc -w)"; packages="$(printf './%s ' $listed)"
  sandboxed_products $packages > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -40 "$TMPDIR/products.log"; failed=1; }
  go test -overlay "$TMPDIR/sites.json" -exec "bash $root/scaffold/test-log-exec.sh $TMPDIR/logs $root" -json -count=1 -timeout 0 $packages > "$TMPDIR/suite.json" 2> "$TMPDIR/suite.err"; code=$?; echo "suite exit $code"; [ "$code" = 0 ] || failed=1
  tail -5 "$TMPDIR/suite.err"
  python3 -I - "$TMPDIR/suite.json" <<'PY'
import json, sys
said, ended = {}, {}
for line in open(sys.argv[1], errors="replace"):
    try: event = json.loads(line)
    except ValueError: continue
    key = (event.get("Package"), event.get("Test"))
    if event.get("Action") == "output": said.setdefault(key, []).append(event["Output"])
    if event.get("Action") in ("pass", "fail", "skip"):
        if not event.get("Test"): print("PACKAGE", event["Action"], key[0])
        elif "TestFileSystemWatchMutant" in key[1]: print("WATCH", event["Action"], key[1], event.get("Elapsed"))
        if event["Action"] == "fail": print("FAILED", key, "".join(said.get(key, []))[-900:])
        said.pop(key, None)
PY
  "$TMPDIR/readlogs" "$TMPDIR/logs" "$root" > "$TMPDIR/read.txt" || { echo "FAIL the audit found something or the reader broke"; failed=1; }
  grep -E "^(LOG|READ|AUDITED|KIND|DOUBT|KEYED)" "$TMPDIR/read.txt" | cut -c1-260
  grep -E "^(FILE|LOOKUP|NAMEONLY|WHOLETREE|MODULES|LISTINGS|FINDINGS|  LISTSITE) " "$TMPDIR/read.txt" > "$TMPDIR/found.txt"; grep "^FINDINGS" "$TMPDIR/found.txt" || { echo "FAIL the reader said no total"; failed=1; }; grep -v "^FINDINGS" "$TMPDIR/found.txt" | head -40 | cut -c1-300
  echo "=== WHOLE LIST BEGIN $(wc -l < "$TMPDIR/found.txt") lines"; gzip -9c "$TMPDIR/found.txt" | base64 -w 4000; echo "=== WHOLE LIST END"
  [ "$(grep -c '^LOG ' "$TMPDIR/read.txt")" = "$(echo $listed | wc -w)" ] || { echo "FAIL not every log"; failed=1; } ;;
cost)
  overlaid go/command/steward/unit_key/cmd/holds/main.go holds.go.txt > "$TMPDIR/holds.json"
  go run ./go/internal/reads_lines/cmd/reads_lines -write && commit "the generated lines"
  step build-holds go build -overlay "$TMPDIR/holds.json" -o "$TMPDIR/holds" ./go/command/steward/unit_key/cmd/holds
  "$TMPDIR/holds" > "$TMPDIR/head.jsonl" || { echo FAIL head; failed=1; }
  git apply -R scaffold/reads.patch && go run ./go/internal/reads_lines/cmd/reads_lines -write && commit "without this change" || { echo FAIL before; exit 1; }
  "$TMPDIR/holds" > "$TMPDIR/before.jsonl" || { echo FAIL before; failed=1; }
  python3 -I scaffold/cost.py.txt scaffold/history.json.txt before="$TMPDIR/before.jsonl" head="$TMPDIR/head.jsonl" || failed=1 ;;
cohere) cohere_zero ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
