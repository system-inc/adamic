#!/usr/bin/env bash
# The two watch mutant tests that failed in J-cz10rgs, alone: as they are, through the step's wrapper, and with their
# product made six seconds slow, past the five second window each opens before it asks for the product. A scaffold kit,
# never landed.
set -u
root="$(pwd -P)"
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
export GOFLAGS="-buildvcs=false -trimpath"
source go/setup/sandboxed-job.sh || exit 1
sandboxed_typescript_source || exit 1
sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
python3 -I - go/tests/oracle/library_node_watch_test.go "$TMPDIR/slow_test.go" <<'PY'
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
[ -s "$TMPDIR/slow_test.go" ] || exit 1
printf '{"Replace":{"%s/go/tests/oracle/library_node_watch_test.go":"%s/slow_test.go"}}' "$root" "$TMPDIR" > "$TMPDIR/slow.json"
python3 -I - go/command/steward/whole_suite/test_logs.go "$TMPDIR/test-log.sh" <<'PY'
import sys
text = open(sys.argv[1]).read().split("const testLogWrapper = `", 1)[1].split("`", 1)[0]
open(sys.argv[2], "w").write(text)
PY
mkdir -p "$TMPDIR/logs"
tests='^TestFileSystemWatchMutant(PendingWaitBlocks|CloseKeepsSource)$'
said() { grep -E '^(---|ok|FAIL)|did not start|goes red|(hit|built|miss) ' | cut -c1-240; }
echo "== first run, which makes the products"
go test -count=1 -v -timeout 0 -run "$tests" ./go/tests/oracle/ 2>&1 | said
for round in 1 2 3; do
  echo "== round $round as they are"
  go test -count=1 -v -timeout 0 -run "$tests" ./go/tests/oracle/ 2>&1 | said
  echo "== round $round through the step's wrapper"
  go test -exec "bash '$TMPDIR/test-log.sh' '$TMPDIR/logs' '$root'" -count=1 -v -timeout 0 -run "$tests" ./go/tests/oracle/ 2>&1 | said
done
echo "== no log, the product six seconds slow"
go test -overlay "$TMPDIR/slow.json" -count=1 -v -timeout 0 -run "$tests" ./go/tests/oracle/ 2>&1 | said
ls -l "$TMPDIR/logs/go/tests/oracle"
echo WATCH DONE
