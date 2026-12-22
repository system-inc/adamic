#!/usr/bin/env bash
# The second run over the real tree and over real tools (#q8sf9t5). A scaffold kit, never landed.
set -u
failed=0
suites=go/command/steward/whole_suite
root="$(pwd -P)"
cat > "$TMPDIR/script_test.go" <<'GO'
package whole_suite

import (
	"os"
	"testing"
)

// TestScaffoldScript writes the second run's script and the logs' wrapper where the kit reads them.
func TestScaffoldScript(test *testing.T) {
	for name, text := range map[string]string{"again.sh": runAgainScript, "wrapper.sh": testLogWrapper} {
		if writeError := os.WriteFile(os.Getenv("SCAFFOLD_OUT")+"/"+name, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
}
GO
printf '{"Replace":{"%s/%s/scaffold_script_test.go":"%s/script_test.go"}}' "$root" "$suites" "$TMPDIR" > "$TMPDIR/script.json"
SCAFFOLD_OUT="$TMPDIR" go test -overlay "$TMPDIR/script.json" -count=1 -run '^TestScaffoldScript$' "./$suites/" || exit 1
mkdir -p "$TMPDIR/logs"
# The suite's own variables, as suiteVariables lays them.
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
export GOFLAGS="-buildvcs=false"
for round in 1 2; do
  began=$(date +%s)
  # As the step runs it: no runner's scratch named, and a temporary directory of the suite's own for both rounds.
  mkdir -p "$TMPDIR/suite"
  env -u LOOM_JOB_SCRATCH TMPDIR="$TMPDIR/suite" GOTMPDIR="$TMPDIR/suite" \
    bash -c "$(cat "$TMPDIR/again.sh")" adamic-tests "$root" /opt/adamic-block "" "" "" "" "$TMPDIR/wrapper.sh" "$TMPDIR/logs" \
    ./go/internal/regexp > "$TMPDIR/again-$round.json" 2> "$TMPDIR/again-$round.err"
  code=$?
  echo "round $round over the real tree: exit $code in $(( $(date +%s) - began )) s"
  grep -E 'products: |TypeScript source' "$TMPDIR/again-$round.err" | cut -c1-200
  python3 -I - "$TMPDIR/again-$round.json" <<'PY' || failed=1
import json, sys
ended = {}
for line in open(sys.argv[1], errors="replace"):
    try:
        event = json.loads(line)
    except ValueError:
        continue
    if not event.get("Test") and event.get("Action") in ("pass", "fail"):
        ended[event["Package"]] = event["Action"]
print("packages ended:", ended)
sys.exit(0 if list(ended.values()) == ["pass"] else 1)
PY
  [ "$code" = 0 ] || { failed=1; tail -25 "$TMPDIR/again-$round.err"; }
done
git status --short --ignore-submodules | head -5
patch=$suites/testdata/mutants/second-run-not-alone.patch
git apply "$patch" || exit 1
name=TestWholeSuiteFillSaysAPackageThatPassesAgainIsAFlake
ADAMIC_STEWARD_REAL_TOOLS=1 go test -count=1 -v -run "^$name\$/^RealTools\$" "./$suites/" > "$TMPDIR/mutant.log" 2>&1
if grep -q "^    --- FAIL: $name/RealTools" "$TMPDIR/mutant.log" && grep -q "ran again alone: 2 packages ok" "$TMPDIR/mutant.log"; then
  echo "PASS second-run-not-alone is red over the real tools, both packages run again"
else
  echo "FAIL second-run-not-alone over the real tools"; failed=1; tail -30 "$TMPDIR/mutant.log"
fi
git apply -R "$patch"
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
