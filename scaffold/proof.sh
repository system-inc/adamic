#!/usr/bin/env bash
# Proof of the reuse stage refusing a root path and a reading builtin: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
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
# mutant plants a mutant in a file, runs the tests named by the pattern in the package, and restores the file; the
# tests must fail.
mutant() {
  local name="$1" file="$2" old="$3" new="$4" pattern="$5" package="$6"
  cp "$file" "$TMPDIR/mutant.keep"
  if edit "$file" "$old" "$new"; then
    if go test -count=1 -run "$pattern" "$package" > "$TMPDIR/mutant-$name.log" 2>&1; then
      echo "FAIL mutant $name survived"; failed=1
    else
      echo "PASS mutant $name red:"; grep -E "^(--- FAIL|FAIL|.*\.go:[0-9]+:)" "$TMPDIR/mutant-$name.log" | head -8
    fi
  else
    echo "FAIL mutant $name: its text isn't in $file once"; failed=1
  fi
  cp "$TMPDIR/mutant.keep" "$file"
}
reuse='^TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun$'
scan='^TestTheStageScanRefusesARootPathAReadAndAReadingBuiltin$'
suitePackage=./go/command/steward/whole_suite/
suite=go/command/steward/whole_suite/whole_suite.go
verdicts=go/command/steward/whole_suite/verdicts_test.go
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/whole_suite/... ./go/command/steward/unit_key/...
  step tests go test -count=1 ./go/command/steward/whole_suite/... ./go/command/steward/unit_key/...
  step unit-keys bash -c 'go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/unit_keys.log" 2> "$TMPDIR/unit_keys.err"'
  tail -c 2000 "$TMPDIR/unit_keys.err"
  step none-wide python3 -I -c '
import json, sys
wide = []
for line in open(sys.argv[1]):
    record = json.loads(line)
    if "summary" in record:
        print("summary:", json.dumps(record["summary"]))
    elif record.get("wide") or record.get("refusal"):
        wide.append(record["package"])
        print("wide:", record["package"], record.get("wide"), record.get("refusal", ""))
sys.exit(1 if wide else 0)
' "$TMPDIR/unit_keys.log"
  # The stage runs a program by its path from the root, which the empty PATH doesn't stop.
  mutant absolute-program "$suite" $'fi\n`, buildExit, vetExit))' $'fi\n/bin/mkdir x\n`, buildExit, vetExit))' "$reuse" "$suitePackage"
  step no-x-made test ! -e go/command/steward/whole_suite/x
  # The stage reads a script with source.
  mutant source-line "$suite" $'fi\n`, buildExit, vetExit))' $'fi\nsource ./lib.sh\n`, buildExit, vetExit))' "$reuse" "$suitePackage"
  # The scan's root path narrowed to a blank before it, so x=/bin/mkdir passes.
  mutant root-path-narrowed "$verdicts" '`(^|[\s=:'"'"'"(;|&])/`' '`(^|\s)/`' "$scan" "$suitePackage"
  # The word list without `.`, so `. ./lib.sh` passes.
  mutant dot-dropped "$verdicts" '[]string{"source", ".", "read",' '[]string{"source", "read",' "$scan" "$suitePackage"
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
