#!/usr/bin/env bash
# Proof of the floor walking compiled files only: `bash scaffold/proof.sh tests` or `bash scaffold/proof.sh cohere`.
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
embedded='^TestAnEmbeddedTestFileIsKeyedAndNotWalkedAndACompiledEmbeddedFileIsWalked$'
unitKey=./go/command/steward/unit_key/
if [ "$mode" = tests ]; then
  step vet go vet ./go/command/steward/unit_key/...
  step tests go test -count=1 ./go/command/steward/unit_key/...
  step unit-keys bash -c 'go run ./go/command/steward/unit_key/cmd/unit_keys -floor none > "$TMPDIR/unit_keys.log" 2> "$TMPDIR/unit_keys.err"'
  tail -c 2000 "$TMPDIR/unit_keys.err"
  step apple-bindings-not-wide python3 -I -c '
import json, sys
wide = []
for line in open(sys.argv[1]):
    record = json.loads(line)
    if "summary" in record:
        print("summary:", json.dumps(record["summary"]))
    elif record.get("wide") or record.get("refusal"):
        wide.append(record["package"])
        print("wide:", record["package"], [reason[:200] for reason in record.get("wide") or [] if reason.startswith("a build site")], record.get("refusal", ""))
sys.exit(1 if "github.com/system-inc/adamic/go/command/adamic_apple_bindings" in wide else 0)
' "$TMPDIR/unit_keys.log"
  # Keys' condition 1: the key holds the embedded files.
  mutant key-drops-embedded go/command/steward/unit_key/listed_package.go \
    $'\t\tlisted.EmbedFiles, ignoredFiles(listed),\n' $'\t\tignoredFiles(listed),\n' "$embedded" "$unitKey"
  # Keys' condition 2: a file both compiled and embedded is walked.
  mutant walk-skips-every-embedded go/command/steward/unit_key/keyer_closure.go \
    'if !compiled[file] {' 'if file != "" {' "$embedded" "$unitKey"
  # Keys' condition 3: the unit's own test files, compiled by its test variants, are walked.
  mutant variants-not-compiled go/command/steward/unit_key/listed_package.go \
    $'func (listed *listedPackage) compiledFiles() []string {\n' \
    $'func (listed *listedPackage) compiledFiles() []string {\n\tif listed.ForTest != "" {\n\t\treturn nil\n\t}\n' \
    "$embedded" "$unitKey"
  # Adamic Loom's must: whether a file is compiled asked by its name by package, which gives an external test file two
  # names, p's where p embeds it and p_test's where p_test [p.test] compiles it, so p's own unit stops walking it.
  mutant compiled-asked-by-name go/command/steward/unit_key/listed_package.go \
    $'\treturn filepath.Join(listed.Directory, file)\n}' \
    $'\treturn owner(listed.ImportPath) + "/" + filepath.ToSlash(file)\n}' \
    '^TestAnExternalTestFileItsPackageEmbedsIsWalkedInItsOwnUnit$' "$unitKey"
  # The change itself: the floor walks the embedded files again.
  mutant floor-walks-embedded go/command/steward/unit_key/build_floor/floor.go \
    ' && !slices.Contains(unit.Embedded, file)' '' \
    '^TestAnEmbeddedGoFileIsReadAndNotWalked$' ./go/command/steward/unit_key/build_floor/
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
