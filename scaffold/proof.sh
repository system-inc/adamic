#!/usr/bin/env bash
# Proof of unread tool arguments as residue in classes: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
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
unread='^TestANamedToolWithArgumentsTheFloorCantReadIsResidueInItsClass$'
floorPackage=./go/command/steward/unit_key/build_floor/
judge=go/command/steward/unit_key/build_floor/unit_judge.go
baselineGo=go/command/steward/unit_key/build_floor/baseline.go
baseline=go/command/steward/unit_key/build_floor/baseline.json
# wideList prints every wide or refused unit of the unit_keys log at $1 and fails unless the wide units are exactly
# those named after it.
wideList() {
  python3 -I - "$@" <<'PY'
import json, sys
wide = []
for line in open(sys.argv[1]):
    record = json.loads(line)
    if "summary" in record:
        print("summary:", json.dumps(record["summary"]))
    elif record.get("wide") or record.get("refusal"):
        wide.append(record["package"])
        print("wide:", record["package"], [reason[:200] for reason in record.get("wide") or []], record.get("refusal", ""))
sys.exit(0 if sorted(wide) == sorted("github.com/system-inc/adamic/" + name for name in sys.argv[2:]) else 1)
PY
}
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/unit_key/...
  step tests go test -count=1 ./go/command/steward/unit_key/...
  step unit-keys bash -c 'go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/unit_keys.log" 2> "$TMPDIR/unit_keys.err"'
  tail -c 2000 "$TMPDIR/unit_keys.err"
  step none-wide wideList "$TMPDIR/unit_keys.log"
  # The unread arguments covered by name as before.
  mutant unread-covered "$judge" $'\t}\n\treturn unread\n}' $'\t}\n\treturn ""\n}' "$unread" "$floorPackage"
  # A response file read as a word, as any other constant.
  mutant response-file-a-word "$judge" 'if responseFile(argument.Text) {' 'if false && responseFile(argument.Text) {' "$unread" "$floorPackage"
  # The compiler class keyed by the walker's reading too: a clang site the walker can't read sits in sites.
  mutant class-by-unknown "$baselineGo" 'return site.Kind == "Exec" && !site.Go && site.Program.Known' 'return site.Kind == "Exec" && !site.Go && site.Unknown == "" && site.Program.Known' '^TestACompilerSiteTheWalkerCantReadIsInTheCompilerClass$' "$floorPackage"
  # The class ignored: a site in the other class's list is shadowed too.
  mutant class-ignored "$baselineGo" $'\tif compilerSite(site) {\n\t\treturn baseline.compilerShadowed[name]\n\t}\n\treturn baseline.shadowed[name]' $'\treturn baseline.shadowed[name] || baseline.compilerShadowed[name]' "$unread" "$floorPackage"
  # A compiler row moved into the general list: the class pin is red, and the unit keys wide.
  cp "$baseline" "$TMPDIR/baseline.json.keep"
  python3 -I - "$baseline" <<'PY'
import json, sys
path = sys.argv[1]
text = open(path).read()
row = '        {\n            "package": "github.com/system-inc/adamic/go/command/adamic_test262",\n            "function": "TestProgramCpuDeadline",\n            "callHash": "c507bbb8fa68ef6b1a73422e8fabde24528e3cc46c3c173879dd6a78061c13d8"\n        }'
assert text.count(row) == 1
start = text.index('    "compilerSites": [')
before, after = text[:start], text[start:]
after = after.replace(row + ",\n", "", 1) if (row + ",\n") in after else after.replace(",\n" + row, "", 1)
before = before.replace('    "sites": [\n', '    "sites": [\n' + row + ",\n", 1)
json.loads(before + after)
open(path, "w").write(before + after)
PY
  if go test -count=1 -run '^TestTheBaselineCountIsPinned$' "$floorPackage" > "$TMPDIR/mutant-class-moved.log" 2>&1; then
    echo "FAIL mutant compiler-row-moved survived the pin"; failed=1
  else
    echo "PASS mutant compiler-row-moved red:"; grep -E "^(--- FAIL|.*\.go:[0-9]+:)" "$TMPDIR/mutant-class-moved.log" | head -4
  fi
  go build -o "$TMPDIR/unit_keys-moved" ./go/command/steward/unit_key/cmd/unit_keys
  cp "$TMPDIR/baseline.json.keep" "$baseline"
  "$TMPDIR/unit_keys-moved" -floor none > "$TMPDIR/unit_keys-moved.log" 2> /dev/null
  if wideList "$TMPDIR/unit_keys-moved.log" go/command/adamic_test262; then
    echo "PASS mutant compiler-row-moved: test262 is wide for its compiler site held in sites"
  else
    echo "FAIL mutant compiler-row-moved: test262 isn't the one wide unit"; failed=1
  fi
  # One baselined compiler site's hash moved by one hex digit: its unit keys wide.
  hash=c507bbb8fa68ef6b1a73422e8fabde24528e3cc46c3c173879dd6a78061c13d8
  if edit "$baseline" "${hash}" "${hash:0:63}0"; then
    go build -o "$TMPDIR/unit_keys-mutant" ./go/command/steward/unit_key/cmd/unit_keys
    cp "$TMPDIR/baseline.json.keep" "$baseline"
    "$TMPDIR/unit_keys-mutant" -floor none > "$TMPDIR/unit_keys-mutant.log" 2> /dev/null
    if wideList "$TMPDIR/unit_keys-mutant.log" go/command/adamic_test262; then
      echo "PASS mutant compiler-hash-moved red: test262 is wide again"
    else
      echo "FAIL mutant compiler-hash-moved"; failed=1
    fi
  else
    echo "FAIL mutant compiler-hash-moved: the hash isn't in the baseline once"; failed=1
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
