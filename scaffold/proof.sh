#!/usr/bin/env bash
# Proof of build_cache's diff-files pathspec (#0g4eykb, Keys' condition 1): `bash scaffold/proof.sh <mode>`, mode
# tests, mutants, cohere, floor, settled or keys. A scaffold kit, never landed.
set -u
failed=0
step() {
  local name="$1"; shift
  if "$@" > "$TMPDIR/step-$name.log" 2>&1; then
    echo "PASS $name"
  else
    echo "FAIL $name"; tail -n 80 "$TMPDIR/step-$name.log"; failed=1
  fi
}
product_packages() {
  grep -rl --include='*_test.go' '^func TestProduct_' go | xargs -n1 dirname | sort -u | sed 's#^#./#'
}
# products_keys settles every product of the tree into an empty build cache at one path, untraced, so each product is
# keyed by its declared Files (build_cache.Key) and placed under local/<key>, and writes those keys, sorted, to $1.
products_keys() {
  local list="$1"
  mkdir -p "$ADAMIC_BUILD_CACHE_DIR"
  # shellcheck disable=SC2046
  sandboxed_products $(product_packages) > "$list.settle.log" 2>&1
  local settled=$?
  echo "settle exit=$settled"
  [ "$settled" = 0 ] || { echo "FAIL the settle didn't settle every wave"; tail -n 60 "$list.settle.log"; failed=1; }
  grep -E "^sandboxed-job: .*wave" "$list.settle.log" | tail -8
  ls "$ADAMIC_BUILD_CACHE_DIR/local" 2> /dev/null | sort > "$list"
  echo "product keys: $(wc -l < "$list"), sha256 $(sha256sum < "$list" | cut -c1-64)"
}
mode="${1:-tests}"
case "$mode" in
tests)
  unformatted="$(gofmt -l go/compiler/build_cache)"
  if [ -n "$unformatted" ]; then echo "FAIL gofmt: $unformatted"; gofmt -d go/compiler/build_cache | head -60; failed=1; else echo "PASS gofmt"; fi
  step vet go vet ./go/compiler/build_cache/...
  step pathspec go test -count=1 -v -run 'TestDiffFilesIsAskedOfTheValuedFilesAlone|TestADirtyValuedFileIsValuedByItsBytes|TestAFileStagedAfterTheListingIsValuedByItsBytes|TestAParentsReadingNeverAsksItsSubmodules|TestAFileInASubmoduleIsValuedByTheSubmodulesOwnListing|TestAHomesGitConfigurationReachesNeitherTrackedNorAKey' ./go/compiler/build_cache/
  grep -E "^--- (PASS|FAIL)" "$TMPDIR/step-pathspec.log"
  ;;
mutants)
  python3 -I - go/compiler/build_cache/tracked_pathspec.mutants.md > "$TMPDIR/mutants.rows" <<'PY'
import sys
for line in open(sys.argv[1]):
    cells = [cell.strip().strip("`") for cell in line.strip().strip("|").split("|")]
    if len(cells) == 5 and cells[2].endswith(".patch"):
        print(cells[2], cells[3])
PY
  [ "$(wc -l < "$TMPDIR/mutants.rows")" -eq 6 ] || { echo "FAIL the declaration holds $(wc -l < "$TMPDIR/mutants.rows") rows, want 6"; failed=1; }
  while read -r patch test_name; do
    name="$(basename "$patch" .patch)"
    if ! git apply "$patch"; then echo "FAIL mutant $name: its patch doesn't apply"; failed=1; continue; fi
    if go test -count=1 -run "^$test_name\$" ./go/compiler/build_cache/ > "$TMPDIR/mutant-$name.log" 2>&1; then
      echo "FAIL mutant $name survived"; failed=1
    elif grep -q -- "--- FAIL: $test_name (" "$TMPDIR/mutant-$name.log"; then
      echo "PASS mutant $name red on $test_name:"; grep -E "_test.go:[0-9]+:" "$TMPDIR/mutant-$name.log" | head -3 | cut -c1-240
    else
      echo "FAIL mutant $name failed some other way"; tail -n 30 "$TMPDIR/mutant-$name.log"; failed=1
    fi
    git apply -R "$patch" || { echo "FAIL mutant $name: its patch doesn't come back out"; failed=1; }
  done < "$TMPDIR/mutants.rows"
  ;;
floor)
  root="$(pwd -P)"
  printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/floor_probe/main.go":"%s/scaffold/testdata/floor_probe.go.txt"}}' \
    "$root" "$root" > "$TMPDIR/floor-overlay.json"
  step build-probe go build -overlay "$TMPDIR/floor-overlay.json" -o "$TMPDIR/floor_probe" ./go/command/steward/unit_key/cmd/floor_probe
  "$TMPDIR/floor_probe" > "$TMPDIR/floor.txt" 2>&1; echo "probe exit=$?"
  grep -E "^(WIDE|REFUSED|OPEN|FLOOR)" "$TMPDIR/floor.txt" | head -40
  grep -q "^FLOOR units [0-9]* wide 0 refused 0" "$TMPDIR/floor.txt" || failed=1
  ;;
compare)
  # The job's command sourced sandboxed-job.sh in its own shell, whose functions this bash doesn't hold; sourced again
  # here, it sets one value of each variable, as it says, and defines sandboxed_products.
  # shellcheck disable=SC1091
  source go/setup/sandboxed-job.sh || { echo "FAIL sourcing sandboxed-job.sh"; exit 1; }
  # The npm projects the whole suite installs before its products (whole_suite's script): go/progress/adapted_tree's
  # products adapt adamic/language/api's install, and a settle without it stops at wave 1.
  sandboxed_npm adamic/language/api adamic/language/typescript || { echo "FAIL sandboxed_npm"; exit 1; }
  # One tree, its products settled twice into an empty cache at one path: once with main 3f564722's build_cache code
  # (every Go file the branch changed laid back as main has it, every one it added taken out, by go build's overlay),
  # once with the head's. GOFLAGS names the same overlay file both times, so a key that holds GOFLAGS holds the same
  # words; only what the file says differs. Then build_cache's whole package runs over the head's settled products.
  root="$(pwd -P)"
  python3 -I - "$root" > "$TMPDIR/overlay-main.json" <<'PY'
import json, os, sys
root = sys.argv[1]
replace = {}
kept_root = os.path.join(root, "scaffold", "testdata", "main")
for directory, _, files in os.walk(kept_root):
    for name in files:
        kept = os.path.join(directory, name)
        replace[os.path.join(root, os.path.relpath(kept, kept_root)[: -len(".txt")])] = kept
for line in open(os.path.join(root, "scaffold", "added.txt")):
    if line.strip():
        # A file the branch added is stubbed, never taken out: go list names it on both sides, so a product whose inputs
        # list build_cache's own files is keyed apart by the code under test only if the code values something apart.
        replace[os.path.join(root, line.strip())] = os.path.join(root, "scaffold", "testdata", "stub.go.txt")
print(json.dumps({"Replace": replace}))
PY
  echo "main's overlay: $(python3 -I -c 'import json,sys; print(len(json.load(open(sys.argv[1]))["Replace"]))' "$TMPDIR/overlay-main.json") files"
  overlay="$TMPDIR/products-overlay.json"
  export GOFLAGS="${GOFLAGS:+$GOFLAGS }-overlay=$overlay"
  unset ADAMIC_BUILD_OUTPUT_DIR
  export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products-cache"
  cp "$TMPDIR/overlay-main.json" "$overlay"
  echo "== main's code"
  products_keys "$TMPDIR/keys-main.txt"
  mv "$ADAMIC_BUILD_CACHE_DIR" "$TMPDIR/products-cache-main"
  echo '{"Replace":{}}' > "$overlay"
  echo "== the head's code"
  products_keys "$TMPDIR/keys-head.txt"
  # A short settle could read as equal over a handful of keys, so each side must hold hundreds.
  count="$(wc -l < "$TMPDIR/keys-main.txt")"
  if [ "$count" -lt 200 ]; then echo "FAIL main's settle placed $count products, too few to be the whole suite's"; failed=1; fi
  if [ "$count" -ge 200 ] && cmp -s "$TMPDIR/keys-main.txt" "$TMPDIR/keys-head.txt"; then
    echo "PASS product-keys-equal: all $count product keys are byte-equal"
  else
    echo "FAIL product-keys-equal"; diff "$TMPDIR/keys-main.txt" "$TMPDIR/keys-head.txt" | head -40; failed=1
  fi
  sed 's/^/KEY /' "$TMPDIR/keys-head.txt"
  step build-cache go test -count=1 ./go/compiler/build_cache/
  ;;
diagnose)
  # The compare's two settles, kept, then why their product keys differ: diagnose.py names the products keyed apart and
  # whether their .inputs differ, and a probe built under each code (key_probe, laid in by overlay with probe_fields)
  # values the value-only ones' declared files field by field; each file whose field differs is then shown as git and
  # the file system see it.
  # shellcheck disable=SC1091
  source go/setup/sandboxed-job.sh || { echo "FAIL sourcing sandboxed-job.sh"; exit 1; }
  sandboxed_npm adamic/language/api adamic/language/typescript || { echo "FAIL sandboxed_npm"; exit 1; }
  root="$(pwd -P)"
  python3 -I - "$root" > "$TMPDIR/overlay-main.json" <<'PY'
import json, os, sys
root = sys.argv[1]
replace = {}
kept_root = os.path.join(root, "scaffold", "testdata", "main")
for directory, _, files in os.walk(kept_root):
    for name in files:
        kept = os.path.join(directory, name)
        replace[os.path.join(root, os.path.relpath(kept, kept_root)[: -len(".txt")])] = kept
for line in open(os.path.join(root, "scaffold", "added.txt")):
    if line.strip():
        # A file the branch added is stubbed, never taken out: go list names it on both sides, so a product whose inputs
        # list build_cache's own files is keyed apart by the code under test only if the code values something apart.
        replace[os.path.join(root, line.strip())] = os.path.join(root, "scaffold", "testdata", "stub.go.txt")
print(json.dumps({"Replace": replace}))
PY
  python3 -I - "$root" "$TMPDIR/overlay-main.json" "$TMPDIR/probe-main.json" "$TMPDIR/probe-head.json" <<'PY'
import json, sys
root, main, probe_main, probe_head = sys.argv[1:]
probes = {
    root + "/go/compiler/build_cache/cmd/key_probe/main.go": root + "/scaffold/testdata/key_probe.go.txt",
    root + "/go/compiler/build_cache/probe_fields.go": root + "/scaffold/testdata/probe_fields.go.txt",
}
replace = json.load(open(main))["Replace"]
replace.update(probes)
json.dump({"Replace": replace}, open(probe_main, "w"))
json.dump({"Replace": probes}, open(probe_head, "w"))
PY
  overlay="$TMPDIR/products-overlay.json"
  original_goflags="${GOFLAGS:-}"
  export GOFLAGS="${GOFLAGS:+$GOFLAGS }-overlay=$overlay"
  unset ADAMIC_BUILD_OUTPUT_DIR
  export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products-cache"
  cp "$TMPDIR/overlay-main.json" "$overlay"
  echo "== main's code"
  products_keys "$TMPDIR/keys-main.txt"
  mv "$ADAMIC_BUILD_CACHE_DIR" "$TMPDIR/products-cache-main"
  echo '{"Replace":{}}' > "$overlay"
  echo "== the head's code"
  products_keys "$TMPDIR/keys-head.txt"
  count="$(wc -l < "$TMPDIR/keys-main.txt")"
  if [ "$count" -ge 200 ] && cmp -s "$TMPDIR/keys-main.txt" "$TMPDIR/keys-head.txt"; then
    echo "PASS product-keys-equal: all $count product keys are byte-equal"
  else
    echo "FAIL product-keys-equal"; failed=1
  fi
  python3 -I scaffold/testdata/diagnose.py.txt sides "$TMPDIR/products-cache-main/local" "$ADAMIC_BUILD_CACHE_DIR/local" \
    "$TMPDIR/products.json"
  export GOFLAGS="$original_goflags"
  step build-probe-main go build -overlay "$TMPDIR/probe-main.json" -o "$TMPDIR/key_probe-main" ./go/compiler/build_cache/cmd/key_probe
  step build-probe-head go build -overlay "$TMPDIR/probe-head.json" -o "$TMPDIR/key_probe-head" ./go/compiler/build_cache/cmd/key_probe
  "$TMPDIR/key_probe-main" "$TMPDIR/products.json" > "$TMPDIR/probe-main.txt" 2>&1; echo "probe main exit=$?"
  "$TMPDIR/key_probe-head" "$TMPDIR/products.json" > "$TMPDIR/probe-head.txt" 2>&1; echo "probe head exit=$?"
  python3 -I scaffold/testdata/diagnose.py.txt probes "$TMPDIR/probe-main.txt" "$TMPDIR/probe-head.txt"
  echo "== the tree as git sees it"
  echo "core.filemode: $(git config --get core.filemode); core.trustctime: $(git config --get core.trustctime)"
  echo "whole-tree diff-files names $(git diff-files --ignore-submodules --name-only -z | tr '\0' '\n' | grep -c .) paths"
  while read -r file; do
    [ -n "$file" ] || continue
    echo "-- $file"
    git ls-files -s -v -- ":(literal)$file"
    stat -c '%A %a mtime %Y ctime %Z %s bytes' "$file"
    echo "diff-files with its pathspec: $(git --literal-pathspecs diff-files --ignore-submodules --name-only -- "$file" | tr '\n' ' ')"
    echo "in the whole-tree diff-files: $(git diff-files --ignore-submodules --name-only | grep -cxF "$file")"
  done < "$TMPDIR/differing-files.txt"
  ;;
cohere)
  (cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
  env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
  echo "cohere exit=$?"
  python3 -I - "$TMPDIR/cohere.json" <<'PY'
import json, sys
findings = []
summaries = []
for line in open(sys.argv[1]):
    line = line.strip()
    if line:
        record = json.loads(line)
        if record.get("kind") == "finding":
            findings.append(record)
        if record.get("kind") == "summary":
            summaries.append(record)
            print("SUMMARY", json.dumps(record)[:400])
print("findings:", len(findings))
for finding in findings[:40]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
# Every project but the Swift one, whose toolchain the Linux boxes lack, must say it passed, and at least one must
# speak: a cohere that died early finds nothing either.
others = [each for each in summaries if "Swift" not in json.dumps(each)]
bad = [each for each in others if '"pass"' not in json.dumps(each).lower()]
print("projects besides Swift:", len(others), "not passed:", len(bad))
sys.exit(1 if findings or bad or not others else 0)
PY
  step cohere-zero test $? -eq 0
  tail -c 1500 "$TMPDIR/cohere.err"
  ;;
*)
  echo "no mode $mode"; exit 2
  ;;
esac
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
