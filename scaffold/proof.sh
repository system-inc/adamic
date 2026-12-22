#!/usr/bin/env bash
# The kit of #8c6fnce: `bash scaffold/proof.sh <mode>`, mode tests, step (the merge's own Mutants step over the change,
# its base made by undoing the change), cohere or same (every key and verdict alone, in order and in reverse, against
# each other and against the old code's). A scaffold, never landed.
set -u
failed=0
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 80 "$TMPDIR/step-$name.log" | cut -c1-600; failed=1; fi
}
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
case "${1:-}" in
tests)
  unformatted="$(gofmt -l go/command/steward/unit_key)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; gofmt -d $unformatted | head -80; failed=1; else echo "PASS gofmt"; fi
  step vet go vet ./go/command/steward/...
  step floor go test -count=1 -v ./go/command/steward/unit_key/build_floor/
  grep -E '^--- ' "$TMPDIR/step-floor.log"
  step steward go test -count=1 -timeout 0 ./go/command/steward/...
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/step-steward.log"
  ;;
step)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git apply -R "$TMPDIR/change.patch" && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  git diff --stat HEAD~1 HEAD | tail -1
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify --step Mutants > "$TMPDIR/mutants.log" 2>&1; code=$?
  grep -v '^steward-report:' "$TMPDIR/mutants.log" | grep -v 'Skipped 0.0s, not asked' | cut -c1-400 | tail -80
  echo "the Mutants step exits $code"
  [ "$code" = 0 ] || failed=1
  grep -qE '^Mutants Passed' "$TMPDIR/mutants.log" || { echo "FAIL the step didn't say it passed"; failed=1; }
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
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --json --cache-directory "$TMPDIR/cohere-cache" > /dev/null 2>&1
  echo "=== PATCH BEGIN"; git diff -- go; echo "=== PATCH END"
  ;;
same)
  root="$(pwd -P)"; K=go/command/steward/unit_key
  printf '{"Replace":{"%s/%s/cmd/order_check/main.go":"%s/scaffold/testdata/order_check.go.txt"}}' "$root" "$K" "$root" > "$TMPDIR/new.json"
  printf '{"Replace":{"%s/%s/cmd/order_check/main.go":"%s/scaffold/testdata/order_check.go.txt","%s/%s/build_floor/floor.go":"%s/scaffold/old/floor.go.txt","%s/%s/build_floor/walk_directories.go":"%s/scaffold/old/walk_directories.go.txt","%s/%s/build_floor/closure_directory.go":"","%s/%s/build_floor/floor_modules.go":""}}' \
    "$root" "$K" "$root" "$root" "$K" "$root" "$root" "$K" "$root" "$root" "$K" "$root" "$K" > "$TMPDIR/old.json"
  for side in new old; do go build -overlay "$TMPDIR/$side.json" -o "$TMPDIR/check-$side" ./$K/cmd/order_check || { echo "FAIL $side doesn't build"; exit 1; }; done
  for run in new-order new-reverse new-alone old-order old-alone; do
    begun=$(date +%s%N)
    "$TMPDIR/check-${run%-*}" "${run#*-}" > "$TMPDIR/$run.jsonl" || { echo "FAIL $run"; failed=1; }
    echo "$run: $(wc -l < "$TMPDIR/$run.jsonl") packages in $(( ($(date +%s%N) - begun) / 1000000 )) ms"
  done
  python3 -I - "$TMPDIR" <<'PY' || failed=1
import json, sys
def read(name): return {r["package"]: r for r in map(json.loads, open(sys.argv[1] + "/" + name + ".jsonl"))}
runs = {name: read(name) for name in ("new-order", "new-reverse", "new-alone", "old-order", "old-alone")}
def apart(one, other): return [p for p in sorted(runs[one]) if runs[one][p] != runs[other].get(p)]
bad = 0
for one, other in (("new-order", "new-reverse"), ("new-order", "new-alone"), ("new-order", "old-order")):
    found = apart(one, other); bad += len(found)
    print(one, "against", other + ":", len(runs[one]), "packages, keys and whole verdicts,", len(found), "apart", found)
control = apart("old-order", "old-alone")
print("the control, old-order against old-alone:", len(control), "apart", [p.removeprefix("github.com/system-inc/adamic/") for p in control])
for p in control:
    print("ROW", p.removeprefix("github.com/system-inc/adamic/"), {name: {k: len(v or []) for k, v in runs[name][p]["verdict"].items()} for name in ("old-order", "new-alone")},
          "the same rows:", runs["old-order"][p] == runs["new-alone"][p])
print("wide:", {name: sum(r["wide"] > 0 for r in run.values()) for name, run in runs.items()})
sys.exit(1 if bad or len(control) != 5 or len(runs["new-order"]) < 100 else 0)
PY
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
