#!/usr/bin/env bash
# The watch mutants ask for their product before their window opens (#0g4eykb): `bash scaffold/watch_kit.sh <mode>`,
# mode tests or cohere. A scaffold kit, never landed.
set -u
failed=0
root="$(pwd -P)"
file=go/tests/oracle/library_node_watch_test.go
case "${1:-tests}" in
tests)
  unformatted="$(gofmt -l go/tests/oracle)"
  [ -z "$unformatted" ] && echo "PASS gofmt" || { echo "FAIL gofmt $unformatted"; failed=1; }
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
  export GOFLAGS="-buildvcs=false -trimpath"
  source go/setup/sandboxed-job.sh || exit 1
  sandboxed_typescript_source || exit 1
  sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  go vet ./go/tests/oracle/ > "$TMPDIR/vet.log" 2>&1 && echo "PASS vet" || { echo "FAIL vet"; tail -20 "$TMPDIR/vet.log"; failed=1; }
  # slow <source> <target>: source with its product six seconds slow, past the five second window.
  slow() {
    python3 -I - "$1" "$2" <<'PY'
import sys
source, target = sys.argv[1:]
text = open(source).read()
for old, new in (
    ('\t"testing"\n\n', '\t"testing"\n\t"time"\n\n'),
    ("fixture, variant string) string {\n\ttest.Helper()\n",
     "fixture, variant string) string {\n\ttest.Helper()\n\ttime.Sleep(6 * time.Second)\n"),
):
    if text.count(old) != 1:
        sys.exit("%r is there %d times, want once" % (old, text.count(old)))
    text = text.replace(old, new)
open(target, "w").write(text)
PY
  }
  slow scaffold/testdata/watch_before.go.txt "$TMPDIR/before_test.go" || exit 1
  slow "$file" "$TMPDIR/after_test.go" || exit 1
  tests='^TestFileSystemWatchMutant(PendingWaitBlocks|CloseKeepsSource)$'
  said() { grep -E '^(---|ok|FAIL)|did not start|goes red|(hit|built|miss) ' "$1" | cut -c1-240; }
  for order in before after; do
    printf '{"Replace":{"%s/%s":"%s/%s_test.go"}}' "$root" "$file" "$TMPDIR" "$order" > "$TMPDIR/$order.json"
    go test -overlay "$TMPDIR/$order.json" -count=1 -v -timeout 0 -run "$tests" ./go/tests/oracle/ > "$TMPDIR/$order.log" 2>&1
    code=$?
    echo "== the product six seconds slow, the order $order the fix: exit $code"
    said "$TMPDIR/$order.log"
    case "$order $code" in
      "before 0") echo "FAIL the old order passed over a slow product"; failed=1 ;;
      "before "*) [ "$(grep -c 'did not start' "$TMPDIR/before.log")" -eq 2 ] || { echo "FAIL the old order failed some other way"; failed=1; } ;;
      "after 0") ;;
      *) echo "FAIL the new order failed over a slow product"; failed=1 ;;
    esac
  done
  echo "== every watch test as the tree has it"
  go test -count=1 -v -timeout 0 -run 'Watch' ./go/tests/oracle/ > "$TMPDIR/all.log" 2>&1 || { echo "FAIL the watch tests"; failed=1; }
  echo "passed $(grep -c '^--- PASS' "$TMPDIR/all.log"), failed $(grep -c '^--- FAIL' "$TMPDIR/all.log"), skipped $(grep -c '^--- SKIP' "$TMPDIR/all.log")"
  grep -A6 -E '^--- (FAIL|SKIP)|did not start' "$TMPDIR/all.log" | head -40
  ;;
cohere)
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
print("findings:", len(findings))
for finding in findings[:40]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings else 0)
PY
  [ $? -eq 0 ] || failed=1
  ;;
*)
  echo "no mode $1"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
