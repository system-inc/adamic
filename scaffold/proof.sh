#!/usr/bin/env bash
# Proof of admission_delta's re-baseline: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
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
# wideList prints every wide or refused unit of the unit_keys log at $1, and fails unless the wide units are exactly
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
        print("wide:", record["package"], [reason[:220] for reason in record.get("wide") or []], record.get("refusal", ""))
want = sorted("github.com/system-inc/adamic/" + name for name in sys.argv[2:])
sys.exit(0 if sorted(wide) == want else 1)
PY
}
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/unit_key/...
  step tests go test -count=1 ./go/command/steward/unit_key/...
  step unit-keys bash -c 'go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/unit_keys.log" 2> "$TMPDIR/unit_keys.err"'
  tail -c 2000 "$TMPDIR/unit_keys.err"
  # #378, which clears apple_bindings, isn't under this head, so apple_bindings is the one wide unit left.
  step wide-apple-bindings-alone wideList "$TMPDIR/unit_keys.log" go/command/adamic_apple_bindings
  # Mutant: one re-baselined site's hash moved by one hex digit, so admission_delta is wide again. The baseline is
  # embedded in the program, so unit_keys is built over the mutated file and run once the tree is its commit again.
  hash=8a59e2b31f7877186f397214bf1675f98d2979436f5a2fda549ea59f1c4ef09b
  cp "$baseline" "$TMPDIR/baseline.json.keep"
  if edit "$baseline" "${hash}" "${hash:0:63}0"; then
    go build -o "$TMPDIR/unit_keys-mutant" ./go/command/steward/unit_key/cmd/unit_keys
    cp "$TMPDIR/baseline.json.keep" "$baseline"
    "$TMPDIR/unit_keys-mutant" -floor none > "$TMPDIR/unit_keys-mutant.log" 2> "$TMPDIR/unit_keys-mutant.err"
    echo "mutant unit_keys exit=$?"
    if wideList "$TMPDIR/unit_keys-mutant.log" go/command/adamic_apple_bindings go/command/adamic_admission_delta; then
      echo "PASS mutant hash-moved red: admission_delta is wide again"
    else
      echo "FAIL mutant hash-moved: admission_delta isn't wide for the moved row alone"; failed=1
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
