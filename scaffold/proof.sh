#!/usr/bin/env bash
# The kit of the package folders rule (#wpfk7e4): `bash scaffold/proof.sh <mode>`. tests; step, the merge's own Mutants
# step over the change; cohere; same, every key alone, in order and in reverse, and each against the base's keyer; and
# edits <head|control> <part|whole> <rows>, a package folder and then a file added under each folder of the rows given,
# "package=folder package=folder", asked of the folders part or of the whole key too. Never landed.
set -u
failed=0
root="$(pwd -P)"; K=go/command/steward/unit_key
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 80 "$TMPDIR/step-$name.log" | cut -c1-600; failed=1; fi
}
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "$1"; }
case "${1:-}" in
tests)
  unformatted="$(gofmt -l $K go/command/steward/audit_reads)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; gofmt -d $unformatted | head -80; failed=1; else echo "PASS gofmt"; fi
  step vet go vet ./go/command/steward/...
  step keyer go test -count=1 -v ./$K/ ./go/command/steward/audit_reads/
  grep -E '^ *--- (FAIL|PASS: Test(AUnitKey|AKey|AnAuditHolds))' "$TMPDIR/step-keyer.log"
  step steward go test -count=1 -timeout 0 ./go/command/steward/...
  grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/step-steward.log"
  for patch in $K/testdata/mutants/*.patch go/command/steward/audit_reads/testdata/mutants/*.patch; do
    git apply --check "$patch" 2> "$TMPDIR/apply.log" || { echo "FAIL $patch doesn't apply: $(head -2 "$TMPDIR/apply.log")"; failed=1; }
  done
  echo "patches checked: $(ls $K/testdata/mutants/*.patch go/command/steward/audit_reads/testdata/mutants/*.patch | wc -l)"
  ;;
step)
  cp scaffold/change.patch.txt "$TMPDIR/change.patch"
  git apply -R "$TMPDIR/change.patch" && git add -A go && commit "the base" || { echo "FAIL the base"; exit 1; }
  git apply "$TMPDIR/change.patch" && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  git diff --stat HEAD~1 HEAD | tail -1
  STEWARD_BASE_COMMIT="$(git rev-parse HEAD~1)" go tool steward verify --step Mutants > "$TMPDIR/mutants.log" 2>&1; code=$?
  grep -v '^steward-report:' "$TMPDIR/mutants.log" | grep -v 'Skipped 0.0s, not asked' | cut -c1-300 | grep -E '^Mutants|exits' | tail -80
  echo "the Mutants step exits $code"
  [ "$code" = 0 ] || failed=1
  grep -qE '^Mutants Passed' "$TMPDIR/mutants.log" || { echo "FAIL the step didn't say it passed"; failed=1; }
  ;;
cohere)
  . scaffold/cohere.sh
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --json --cache-directory "$TMPDIR/cohere-cache" > /dev/null 2>&1
  echo "=== PATCH BEGIN"; git diff -- go; echo "=== PATCH END"
  ;;
same)
  printf '{"Replace":{"%s/%s/cmd/order_check/main.go":"%s/scaffold/testdata/order_check.go.txt"}}' "$root" "$K" "$root" > "$TMPDIR/new.json"
  python3 -I - "$root" "$K" > "$TMPDIR/old.json" <<'PY'
import json, sys
root, keyer = sys.argv[1:]
replace = {f"{root}/{keyer}/cmd/order_check/main.go": f"{root}/scaffold/testdata/order_check.go.txt", f"{root}/{keyer}/keyer_folders.go": ""}
replace |= {f"{root}/{keyer}/{name}": f"{root}/scaffold/old/{name}.txt" for name in ("keyer.go", "parts.go", "set_matcher.go", "tree.go")}
print(json.dumps({"Replace": replace}))
PY
  for side in new old; do go build -overlay "$TMPDIR/$side.json" -o "$TMPDIR/check-$side" ./$K/cmd/order_check || { echo "FAIL $side doesn't build"; exit 1; }; done
  for run in new-order new-reverse new-alone old-order; do
    begun=$(date +%s%N)
    "$TMPDIR/check-${run%-*}" "${run#*-}" > "$TMPDIR/$run.jsonl" || { echo "FAIL $run"; failed=1; }
    echo "$run: $(wc -l < "$TMPDIR/$run.jsonl") packages in $(( ($(date +%s%N) - begun) / 1000000 )) ms"
  done
  python3 -I - "$TMPDIR" <<'PY' || failed=1
import json, sys
def read(name): return {r["package"].removeprefix("github.com/system-inc/adamic/"): r for r in map(json.loads, open(sys.argv[1] + "/" + name + ".jsonl"))}
runs = {name: read(name) for name in ("new-order", "new-reverse", "new-alone", "old-order")}
bad = 0
for other in ("new-reverse", "new-alone"):
    found = [p for p in runs["new-order"] if runs["new-order"][p] != runs[other].get(p)]
    bad += len(found) + abs(len(runs["new-order"]) - len(runs[other]))
    print("new-order against", other + ":", len(runs["new-order"]), "packages, keys, parts and whole verdicts,", len(found), "apart", found)
new, old = runs["new-order"], runs["old-order"]
same_keys = [p for p in new if new[p]["key"] == old[p]["key"]]
def without(row): return {k: v for k, v in row.items() if k not in ("key", "parts")} | {"parts": {k: v for k, v in row["parts"].items() if k != "folders"}}
beyond = [p for p in new if without(new[p]) != without(old[p])]
print("against the base's keyer:", len(new), "and", len(old), "packages;", len(same_keys), "keys the same;", len(beyond), "differ by more than the folders", beyond)
folders = {new[p]["parts"]["folders"] for p in new}
print("distinct folders parts:", len(folders), "; empty:", sum(not new[p]["parts"]["folders"] for p in new))
print("wide:", {name: sorted(p for p in run if run[p]["wide"]) for name, run in runs.items()})
sys.exit(1 if bad or same_keys or beyond or set(new) != set(old) or len(new) < 100 else 0)
PY
  ;;
edits)
  P=go/command/steward/policy/executors.txt
  go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL the lines"; exit 1; }
  echo "executors.txt $(sha256sum $P | cut -d' ' -f1), $(grep -c '^reads ' $P) reads lines, $(git diff --numstat -- $P | wc -l) files changed by writing them"
  git diff --quiet || { git add $P && commit "the lines"; } || { echo "FAIL the lines' commit"; exit 1; }
  printf "%s" "${4:-}" | tr " =" "\n\t" > "$TMPDIR/rows.tsv"; echo >> "$TMPDIR/rows.tsv"; cp scaffold/testdata/folder_edits.go.txt "$TMPDIR/folder_edits.go"
  [ "$2" != control ] || git apply $K/testdata/mutants/subfolder-left-out.patch || { echo "FAIL the control's mutant"; exit 1; }
  printf '{"Replace":{"%s/%s/cmd/folder_edits/main.go":"%s/folder_edits.go"}}' "$root" "$K" "$TMPDIR" > "$TMPDIR/edits.json"
  go build -overlay "$TMPDIR/edits.json" -o "$TMPDIR/folder_edits" ./$K/cmd/folder_edits || { echo "FAIL the probe doesn't build"; exit 1; }
  if [ "$2" = control ]; then git apply -R $K/testdata/mutants/subfolder-left-out.patch || exit 1; fi
  git diff --quiet || { echo "FAIL the tree isn't its commit"; exit 1; }
  "$TMPDIR/folder_edits" "$2" "$3" < "$TMPDIR/rows.tsv" || failed=1
  ;;
*)
  echo "no mode ${1:-}"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
