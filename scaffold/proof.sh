#!/usr/bin/env bash
# Proof of the verdicts_test.go bash row: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
baseline=go/command/steward/unit_key/build_floor/baseline.json
suite=go/command/steward/whole_suite/whole_suite.go
verdicts=go/command/steward/whole_suite/verdicts_test.go
only='^TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun$'
# edit replaces old with new in path, once, or fails.
edit() {
  python3 -I - "$1" "$2" "$3" <<'PY'
import sys
path, old, new = sys.argv[1], sys.argv[2], sys.argv[3]
text = open(path).read()
if text.count(old) != 1:
    sys.exit(1)
open(path, "w").write(text.replace(old, new))
PY
}
# wideThree prints every wide unit of the unit_keys log at $1 with its build-site reasons, and fails unless the wide
# units are exactly adamic, adamic_admission_delta and adamic_apple_bindings.
wideThree() {
  python3 -I - "$1" <<'PY'
import json, sys
wide = []
for line in open(sys.argv[1]):
    line = line.strip()
    if not line.startswith("{"):
        continue
    record = json.loads(line)
    if "summary" in record:
        print("summary:", json.dumps(record["summary"]))
        continue
    if record.get("refusal"):
        print("refused:", record["package"], record["refusal"])
        wide.append(record["package"])
    if record.get("wide"):
        wide.append(record["package"])
        print("wide:", record["package"], [reason for reason in record["wide"] if reason.startswith("a build site")])
prefix = "github.com/system-inc/adamic/go/command/"
want = [prefix + name for name in ("adamic", "adamic_admission_delta", "adamic_apple_bindings")]
sys.exit(0 if sorted(wide) == want else 1)
PY
}
# testMutant plants a mutant in a file, runs the reuse test, and restores the file; the test must fail.
testMutant() {
  local name="$1" file="$2" old="$3" new="$4"
  cp "$file" "$TMPDIR/mutant.keep"
  if edit "$file" "$old" "$new"; then
    if go test -count=1 -run "$only" ./go/command/steward/whole_suite/ > "$TMPDIR/mutant-$name.log" 2>&1; then
      echo "FAIL mutant $name survived"; failed=1
    else
      echo "PASS mutant $name red:"; grep -E "^(--- FAIL|FAIL|.*\.go:[0-9]+:)" "$TMPDIR/mutant-$name.log" | head -6
    fi
  else
    echo "FAIL mutant $name: its text isn't in $file once"; failed=1
  fi
  cp "$TMPDIR/mutant.keep" "$file"
}
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/unit_key/... ./go/command/steward/whole_suite/...
  step tests go test -count=1 ./go/command/steward/unit_key/... ./go/command/steward/whole_suite/...
  hash=$(python3 -I -c 'import json,sys; print([r["callHash"] for r in json.load(open(sys.argv[1]))["ruled"] if r["function"] == "TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun"][0])' "$baseline")
  echo "row callHash: ${hash}"
  step unit-keys bash -c 'go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/unit_keys.log" 2> "$TMPDIR/unit_keys.err"'
  tail -c 2000 "$TMPDIR/unit_keys.err"
  step wide-three wideThree "$TMPDIR/unit_keys.log"
  # Mutant 1: the stage runs a program; under the empty PATH it can't start, and the test says so.
  testMutant program "$suite" 'fi
`, buildExit, vetExit))' 'fi
mkdir x
`, buildExit, vetExit))'
  step no-x-made test ! -e go/command/steward/whole_suite/x
  # Mutant 2: the go function dropped, so go build would be the real one, which the empty PATH doesn't name.
  testMutant go-function-dropped "$verdicts" 'go() { echo \"go $*\"; }\n' ''
  # Mutant 3: the row's call hash moved by one hex digit, so the site is wide again. The baseline is embedded in the
  # program, so unit_keys is built over the mutated file and run once the tree is its commit again, which Open needs.
  cp "$baseline" "$TMPDIR/baseline.json.keep"
  last="${hash:63:1}"
  if [ "$last" = 0 ]; then other=1; else other=0; fi
  if edit "$baseline" "${hash}" "${hash:0:63}${other}"; then
    go build -o "$TMPDIR/unit_keys-mutant" ./go/command/steward/unit_key/cmd/unit_keys
    cp "$TMPDIR/baseline.json.keep" "$baseline"
    "$TMPDIR/unit_keys-mutant" -floor none > "$TMPDIR/unit_keys-mutant.log" 2> "$TMPDIR/unit_keys-mutant.err"
    echo "mutant unit_keys exit=$?"; tail -c 1000 "$TMPDIR/unit_keys-mutant.err"
    if wideThree "$TMPDIR/unit_keys-mutant.log"; then
      echo "FAIL mutant hash-moved survived"; failed=1
    else
      echo "PASS mutant hash-moved red"
    fi
  else
    echo "FAIL mutant hash-moved: the hash isn't in the baseline once"; failed=1
  fi
  cp "$TMPDIR/baseline.json.keep" "$baseline"
  step restored git diff --exit-code --stat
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
