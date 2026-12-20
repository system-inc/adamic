#!/usr/bin/env bash
# Proof of the go_in_image row: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
baseline=go/command/steward/unit_key/build_floor/baseline.json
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
# unitLines prints unit_keys' lines for the two steward units and its summary from the log at $1, and fails when the
# steward unit is wide for go_in_image.go or whole_suite holds other than one build site, verdicts_test.go's.
unitLines() {
  python3 -I - "$1" <<'PY'
import json, sys
bad = False
seen = set()
for line in open(sys.argv[1]):
    line = line.strip()
    if not line.startswith("{"):
        continue
    record = json.loads(line)
    name = record.get("package", "")
    if "summary" in record:
        print("summary:", json.dumps(record["summary"]))
        continue
    if name not in ("github.com/system-inc/adamic/go/command/steward", "github.com/system-inc/adamic/go/command/steward/whole_suite"):
        continue
    seen.add(name)
    sites = [reason for reason in record.get("wide") or [] if reason.startswith("a build site")]
    print(name, "refusal:", record.get("refusal", ""), "wide:", len(record.get("wide") or []), "build sites:", sites)
    if record.get("refusal"):
        bad = True
    if name.endswith("/steward") and record.get("wide"):
        bad = True
    if name.endswith("/whole_suite") and (len(sites) != 1 or "verdicts_test.go" not in sites[0]):
        bad = True
if len(seen) != 2:
    print("unit_keys printed", len(seen), "of the two steward units' lines")
    bad = True
sys.exit(1 if bad else 0)
PY
}
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/unit_key/...
  step tests go test -count=1 ./go/command/steward/unit_key/...
  # The real call hash, from the row.
  hash=$(python3 -I -c 'import json,sys; print([r["callHash"] for r in json.load(open(sys.argv[1]))["ruled"] if r["function"].endswith("run") and "steward/whole_suite" in r["package"]][0])' "$baseline")
  echo "row callHash: ${hash}"
  step unit-keys bash -c 'go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/unit_keys.log" 2> "$TMPDIR/unit_keys.err"'
  tail -c 2000 "$TMPDIR/unit_keys.err"
  step unit-keys-lines unitLines "$TMPDIR/unit_keys.log"
  # The wide units are main's five less go/command/steward, and no other.
  step wide-four python3 -I -c '
import json, sys
wide = []
for line in open(sys.argv[1]):
    record = json.loads(line)
    if record.get("wide"):
        wide.append(record["package"])
        print("wide:", record["package"], [reason for reason in record["wide"] if reason.startswith("a build site")])
prefix = "github.com/system-inc/adamic/go/command/"
want = [prefix + name for name in ("adamic", "adamic_admission_delta", "adamic_apple_bindings", "steward/whole_suite")]
sys.exit(0 if sorted(wide) == want else 1)
' "$TMPDIR/unit_keys.log"
  # Mutant a: the row's call hash moved by one hex digit, so the site is wide again. The baseline is embedded in the
  # program, so unit_keys is built over the mutated file and run once the tree is its commit again, which Open needs.
  cp "$baseline" "$TMPDIR/baseline.json.keep"
  last="${hash:63:1}"
  if [ "$last" = 0 ]; then other=1; else other=0; fi
  if edit "$baseline" "${hash}" "${hash:0:63}${other}"; then
    go build -o "$TMPDIR/unit_keys-mutant" ./go/command/steward/unit_key/cmd/unit_keys
    cp "$TMPDIR/baseline.json.keep" "$baseline"
    "$TMPDIR/unit_keys-mutant" -floor none > "$TMPDIR/unit_keys-mutant.log" 2> "$TMPDIR/unit_keys-mutant.err"
    echo "mutant unit_keys exit=$?"; tail -c 1000 "$TMPDIR/unit_keys-mutant.err"
    if unitLines "$TMPDIR/unit_keys-mutant.log"; then
      echo "FAIL mutant hash-moved survived"; failed=1
    else
      echo "PASS mutant hash-moved red"
    fi
  else
    echo "FAIL mutant hash-moved: the hash isn't in the baseline once"; failed=1
  fi
  cp "$TMPDIR/baseline.json.keep" "$baseline"
  # Mutant b: one unit_key Runner call asks for another program.
  tree=go/command/steward/unit_key/tree.go
  cp "$tree" "$TMPDIR/tree.go.keep"
  if edit "$tree" 'run(resolved, "git", "rev-parse", "--verify", "HEAD^{tree}")' 'run(resolved, "gitx", "rev-parse", "--verify", "HEAD^{tree}")'; then
    if go test -count=1 -run '^TestAUnitKeyAsksItsRunnerForGoAndGitAlone$' ./go/command/steward/unit_key/ > "$TMPDIR/mutant-name.log" 2>&1; then
      echo "FAIL mutant other-name survived"; failed=1
    else
      echo "PASS mutant other-name red:"; grep -E "^(--- FAIL|FAIL|.*\.go:[0-9]+:)" "$TMPDIR/mutant-name.log" | head -8
    fi
  else
    echo "FAIL mutant other-name: its text isn't in tree.go once"; failed=1
  fi
  cp "$TMPDIR/tree.go.keep" "$tree"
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
