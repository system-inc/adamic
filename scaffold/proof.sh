#!/usr/bin/env bash
# The kit of #wpfk7e4's group 1 on main: `bash scaffold/proof.sh <mode>`, mode marks (executors.txt as the comments make
# it), edits <head|base> <rows> (each read's edit, and the part and file that moves the key), tests or cohere. Every mode
# but edits base runs over the generated lines. A scaffold, never landed.
set -u
failed=0
P=go/command/steward/policy/executors.txt
root="$(pwd -P)"
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 60 "$TMPDIR/step-$name.log" | cut -c1-500; failed=1; fi
}
if [ "${2:-}" != base ]; then
  go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines"; exit 1; }
  echo "executors.txt $(sha256sum $P | cut -d' ' -f1)"; git diff --stat; git diff -- $P | grep '^[+-]' | cut -c1-200
  git diff --quiet || git -c user.name=proof -c user.email=proof@example.invalid -c core.hooksPath=/dev/null commit -q -am "the lines"
fi
case "${1:-}" in
marks)
  echo "=== LINES BEGIN"; gzip -9c $P | base64 -w 0; echo; echo "=== LINES END"
  ;;
edits)
  printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/edit_probe/main.go":"%s/scaffold/testdata/edit_probe.go.txt"}}' "$root" "$root" > "$TMPDIR/edit.json"
  go build -overlay "$TMPDIR/edit.json" -o "$TMPDIR/edit_probe" ./go/command/steward/unit_key/cmd/edit_probe || { echo "FAIL the probe doesn't build"; exit 1; }
  printf '%s' "$3" | base64 -d | gzip -d > "$TMPDIR/rows.tsv" || { echo "FAIL the rows don't unpack"; exit 1; }
  "$TMPDIR/edit_probe" < "$TMPDIR/rows.tsv" || { echo "FAIL the probe exits $?"; failed=1; }
  ;;
tests)
  unformatted="$(gofmt -l go/compiler/native go/tests/oracle go/internal/host_configuration go/progress/meter)"
  [ -z "$unformatted" ] && echo "PASS gofmt" || { echo "FAIL gofmt $unformatted"; failed=1; }
  step vet go vet ./go/compiler/native/ ./go/tests/oracle/ ./go/internal/host_configuration/ ./go/progress/meter/
  step tests go test -count=1 -timeout 0 ./go/internal/reads_lines/... ./go/internal/compiler_census/ ./go/internal/adamic_lint/... ./go/command/steward/...
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/step-tests.log"
  step order go test -count=1 -v -run 'ProductOrderIsCurrent$' ./go/compiler/native/
  grep -E '^--- ' "$TMPDIR/step-order.log"
  ;;
cohere)
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  python3 -I - "$TMPDIR/cohere.json" <<'PY' || failed=1
import json, sys
findings, summaries = [], 0
for line in open(sys.argv[1]):
    if line.strip():
        record = json.loads(line)
        findings += [record] if record.get("kind") == "finding" else []
        summaries += record.get("kind") == "summary"
print("summaries:", summaries, "findings:", len(findings))
for finding in findings[:40]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings or not summaries else 0)
PY
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
