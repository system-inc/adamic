#!/usr/bin/env bash
# Proof of the change where adamic's .loom folder and steward's copy-paths leave:
# `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
if [ "$mode" = tests ]; then
  step build go build -o "$TMPDIR/steward" ./go/command/steward
  step vet go vet ./go/command/steward/... ./go/tests/cohere_settings/... ./go/internal/compiler_census/... ./go/internal/reads_lines/...
  step tests go test -count=1 ./go/command/steward/... ./go/tests/cohere_settings/... ./go/internal/compiler_census/... ./go/internal/reads_lines/...
  "$TMPDIR/steward" --help > "$TMPDIR/help.txt" 2>&1
  echo "steward --help exit=$?"; cat "$TMPDIR/help.txt"
  step help-lists-commands grep -q closure "$TMPDIR/help.txt"
  step help-names-no-copy-paths bash -c "! grep -q copy-paths '$TMPDIR/help.txt'"
  step copy-paths-is-unknown bash -c "! '$TMPDIR/steward' copy-paths > '$TMPDIR/cp.txt' 2>&1; s=\$?; cat '$TMPDIR/cp.txt'; exit \$s"
  echo "jsonc in the build graph of ./...:"; go list -deps -test ./... 2>&1 | grep -c 'cohere/modules/jsonc' || true
  go list -deps -test ./... 2>/dev/null | grep 'cohere/modules/jsonc' | head
  # go.mod lists no indirect requirement at main either, so tidy's whole diff is read, not gated: what matters is
  # whether it asks for jsonc back as a direct requirement.
  env GOWORK=off go mod tidy -diff > "$TMPDIR/tidy.txt" 2>&1; echo "tidy -diff exit=$?"
  grep -n 'jsonc' "$TMPDIR/tidy.txt"
  # The base's go.mod, tidied over the same tree, shows how much of that diff the change didn't bring.
  cp go.mod "$TMPDIR/go.mod.keep"
  git show HEAD~2:go.mod > go.mod
  env GOWORK=off go mod tidy -diff > "$TMPDIR/tidy-base.txt" 2>&1; echo "base tidy -diff exit=$?"
  cp "$TMPDIR/go.mod.keep" go.mod
  echo "tidy diff lines, change then base:"; grep -c '^[+-]' "$TMPDIR/tidy.txt"; grep -c '^[+-]' "$TMPDIR/tidy-base.txt"
  echo "base tidy's jsonc lines:"; grep -n jsonc "$TMPDIR/tidy-base.txt"
  diff "$TMPDIR/tidy-base.txt" "$TMPDIR/tidy.txt"
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  if git diff --exit-code --stat; then echo "PASS generators-unchanged"; else echo "FAIL generators-unchanged"; git diff; failed=1; fi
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
