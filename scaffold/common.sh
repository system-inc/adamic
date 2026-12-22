set -u
failed=0
mode="${1:-tests}"
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then echo "PASS $name"
  else echo "FAIL $name"; tail -n 80 "$TMPDIR/step-$name.log"; failed=1; fi
}
formatted() {
  local listed; listed="$(gofmt -l "$@")"
  if [ -n "$listed" ]; then echo "FAIL gofmt: $listed"; gofmt -d "$@" | head -60; failed=1; else echo "PASS gofmt"; fi
}
commit() { git -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -am "$1"; }
# mutant <name> <file> <package> <test> <old> <new>: plants new for old, which file holds once, runs the named test,
# which must fail on an assertion, and restores the file. The test must run and pass on the clean tree first, once for
# each test: one that is red already is red whatever is planted, and one that never ran is green the same way.
mutant() {
  local name="$1" file="$2" package="$3" run="$4" old="$5" new="$6"
  local clean="$TMPDIR/clean-$run"
  if [ ! -e "$clean.log" ]; then
    if go test -count=1 -v -run "^$run\$" "$package" > "$clean.log" 2>&1 && grep -q -- "^--- PASS: $run " "$clean.log"; then
      touch "$clean.passed"; echo "PASS clean $run"
    else echo "FAIL clean $run: it doesn't pass before a mutant is planted"; tail -15 "$clean.log"; failed=1; fi
  fi
  [ -e "$clean.passed" ] || { echo "FAIL mutant $name proves nothing: $run isn't green on the clean tree"; failed=1; return; }
  cp "$file" "$TMPDIR/mutant.keep"
  if ! python3 -I - "$file" "$old" "$new" <<'PY'
import sys
path, old, new = sys.argv[1], sys.argv[2].encode().decode("unicode_escape"), sys.argv[3].encode().decode("unicode_escape")
text = open(path).read()
if text.count(old) != 1:
    sys.exit(1)
open(path, "w").write(text.replace(old, new))
PY
  then echo "FAIL mutant $name: its text isn't in $file once"; failed=1; return; fi
  if go test -count=1 -run "$run" "$package" > "$TMPDIR/mutant-$name.log" 2>&1; then
    echo "FAIL mutant $name survived"; failed=1
  elif grep -q -- "--- FAIL" "$TMPDIR/mutant-$name.log"; then
    echo "PASS mutant $name red:"; grep -E "^\s*(--- FAIL|.*_test\.go:[0-9]+:)" "$TMPDIR/mutant-$name.log" | sort -u | head -40 | cut -c1-240
  else
    echo "FAIL mutant $name red without a failing test:"; tail -15 "$TMPDIR/mutant-$name.log"; failed=1
  fi
  cp "$TMPDIR/mutant.keep" "$file"
}
built_cohere() {
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
}
cohere_zero() {
  built_cohere
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  python3 -I - "$TMPDIR/cohere.json" <<'PY'
import json, sys
findings, summaries = [], 0
for line in open(sys.argv[1]):
    line = line.strip()
    if line:
        record = json.loads(line)
        if record.get("kind") == "finding":
            findings.append(record)
        if record.get("kind") == "summary":
            summaries += 1
            print("summary:", record.get("label"), record.get("verdict"), "findings", record.get("findings"))
print("findings:", len(findings))
for finding in findings[:60]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
sys.exit(1 if findings or not summaries else 0)
PY
  step cohere-zero test $? -eq 0
  built_format
}
# built_format prints what cohere's fixes would rewrite, for the hand to lay in.
built_format() {
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere-fix.json" 2>&1
  echo "=== PATCH BEGIN"; git diff -- go; echo "=== PATCH END"
}
# keys_equal keys this one tree with this head's unit_keys and with the old code's, the kit's old files laid over it by
# go's overlay, and holds the two outputs byte-equal.
keys_equal() {
  local root; root="$(pwd -P)"
  python3 -I - "$root" > "$TMPDIR/old.json" <<'PY'
import json, os, sys
root = sys.argv[1]
replace = {}
old = os.path.join(root, "scaffold", "old")
for directory, _, files in os.walk(old):
    for name in files:
        kept = os.path.join(directory, name)
        replace[os.path.join(root, os.path.relpath(kept, old)[: -len(".old")])] = kept
added = os.path.join(root, "scaffold", "added.txt")
if os.path.exists(added):
    for line in open(added):
        if line.strip():
            replace[os.path.join(root, line.strip())] = ""
print(json.dumps({"Replace": replace}))
PY
  cat "$TMPDIR/old.json"
  step build-new go build -o "$TMPDIR/unit_keys-new" ./go/command/steward/unit_key/cmd/unit_keys
  step build-old go build -overlay "$TMPDIR/old.json" -o "$TMPDIR/unit_keys-old" ./go/command/steward/unit_key/cmd/unit_keys
  if cmp -s "$TMPDIR/unit_keys-new" "$TMPDIR/unit_keys-old"; then echo "FAIL the two unit_keys are one binary"; failed=1; fi
  for side in new old; do
    "$TMPDIR/unit_keys-$side" -floor none > "$TMPDIR/keys-$side.jsonl" 2> "$TMPDIR/keys-$side.err" ||
      { echo "FAIL unit_keys $side"; tail -5 "$TMPDIR/keys-$side.err"; failed=1; }
    echo "$side: $(tail -1 "$TMPDIR/keys-$side.jsonl")"
  done
  if [ "$(grep -c '"key"' "$TMPDIR/keys-new.jsonl")" -ge 100 ] && cmp -s "$TMPDIR/keys-new.jsonl" "$TMPDIR/keys-old.jsonl"; then
    echo "PASS keys-equal: $(grep -c '"key"' "$TMPDIR/keys-new.jsonl") keys byte-equal"
  else
    echo "FAIL keys-equal"; diff "$TMPDIR/keys-old.jsonl" "$TMPDIR/keys-new.jsonl" | cut -c1-600 | head -40; failed=1
  fi
  python3 -I -c 'import json,sys
for r in map(json.loads, open(sys.argv[1])):
    if "package" in r: print("KEY", r["package"], r.get("key") or "refused")' "$TMPDIR/keys-new.jsonl"
}
ending() { [ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }; }
