#!/usr/bin/env bash
# Proof of adamic_admission_delta's reads (#47dy1wx): `bash scaffold/proof.sh <tests|keys|lists|mutant|mutant-lists|cohere>`.
set -u
failed=0
step() { local name="$1"; shift; if "$@"; then echo "PASS $name"; else echo "FAIL $name"; failed=1; fi; }
mode="${1:-tests}"
language=(adamic/language/apply.py adamic/language/caches.py)
lists=(go/tests/admission/negative-witnesses.json go/tests/admission/runtime-notyet-stops.json go/tests/oracle/testdata/backend_divergences.json)
gitc() { git -c user.name=proof -c user.email=proof@invalid -c commit.gpgsign=false "$@"; }
# keyof prints adamic_admission_delta's key in the committed tree, or a line starting "none" when it has none.
keyof() {
  "$TMPDIR/unit_keys" -floor none > "$TMPDIR/keys-$1.json" 2> "$TMPDIR/keys-$1.err" || { echo "none: unit_keys failed"; tail -20 "$TMPDIR/keys-$1.err" >&2; return; }
  python3 -I - "$TMPDIR/keys-$1.json" <<'PY'
import json, sys
for line in open(sys.argv[1]):
    record = json.loads(line)
    if record.get("package", "").endswith("/go/command/adamic_admission_delta"):
        for reason in record.get("wide") or []:
            print("wide:", reason, file=sys.stderr)
        if record.get("modulesWhole"):
            print("modulesWhole:", record["modulesWhole"], file=sys.stderr)
        print(record.get("key") or "none: refused " + record.get("refusal", ""))
        sys.exit(0)
print("none: no line")
PY
}
# probe appends a line to file, commits it, keys the tree, then commits the file's own bytes back, and says whether
# the unit's key moved from base as want (moves or stays) says.
probe() {
  local name="$1" file="$2" text="$3" want="$4" key
  cp "$file" "$TMPDIR/probe.keep"
  printf '%s\n' "$text" >> "$file"
  gitc add -- "$file" && gitc commit -q --no-verify -m "probe $name"
  key=$(keyof "$name")
  cp "$TMPDIR/probe.keep" "$file"
  gitc add -- "$file" && gitc commit -q --no-verify -m "restore $name"
  echo "key $name ($file): $key (base $base)"
  case "$key" in none*) echo "FAIL probe $name: no key"; failed=1; return ;; esac
  if [ "$want" = moves ] && [ "$key" != "$base" ]; then echo "PASS probe $name moves the key"
  elif [ "$want" = stays ] && [ "$key" = "$base" ]; then echo "PASS probe $name leaves the key"
  else echo "FAIL probe $name: want the key to $want"; failed=1; fi
}
textOf() { case "$1" in *.py) echo "# probe" ;; *.json) echo "" ;; *) echo "probe" ;; esac; }
# unread takes every // Reads: comment for the five files out of the package's tests and regenerates the reads lines,
# committed, so the tree is the change without its declarations.
unread() {
  python3 -I - go/command/adamic_admission_delta <<'PY' || { echo "FAIL mutant: a comment isn't there"; failed=1; return 1; }
import pathlib, sys
names = ["adamic/language/apply.py", "adamic/language/caches.py", "go/tests/admission/negative-witnesses.json",
         "go/tests/admission/runtime-notyet-stops.json", "go/tests/oracle/testdata/backend_divergences.json"]
found = set()
for path in pathlib.Path(sys.argv[1]).glob("*_test.go"):
    lines = path.read_text().splitlines(keepends=True)
    kept = [line for line in lines if line.strip() not in {"// Reads: " + name for name in names}]
    found |= {line.strip() for line in lines} - {line.strip() for line in kept}
    if kept != lines:
        path.write_text("".join(kept))
sys.exit(0 if len(found) == len(names) else 1)
PY
  go run ./go/internal/reads_lines/cmd/reads_lines -write || { echo "FAIL mutant: reads_lines"; failed=1; return 1; }
  if grep -nE "^reads go/command/adamic_admission_delta (adamic/language/|go/tests/admission/(negative|runtime)|go/tests/oracle/testdata/backend)" go/command/steward/policy/executors.txt; then
    echo "FAIL mutant: a line stayed"; failed=1; return 1
  fi
  git diff --stat
  gitc add -A -- go/command/adamic_admission_delta go/command/steward/policy/executors.txt && gitc commit -q --no-verify -m "mutant: no reads"
}
buildKeys() { go build -o "$TMPDIR/unit_keys" ./go/command/steward/unit_key/cmd/unit_keys || { echo "FAIL build unit_keys"; exit 1; }; }
if [ "$mode" = tests ]; then
  step generators-run bash -c 'go run ./go/internal/compiler_census/cmd/dependencies -write && go run ./go/internal/reads_lines/cmd/reads_lines -write'
  if git diff --exit-code --stat; then echo "PASS generators-unchanged"; else echo "FAIL generators-unchanged"; git diff; failed=1; fi
  step vet go vet ./go/command/adamic_admission_delta/ ./go/internal/reads_lines/... ./go/command/steward/unit_key/...
  step tests go test -count=1 ./go/command/adamic_admission_delta/ ./go/internal/reads_lines/... ./go/command/steward/unit_key/...
elif [ "$mode" = keys ] || [ "$mode" = lists ] || [ "$mode" = mutant ] || [ "$mode" = mutant-lists ]; then
  buildKeys
  case "$mode" in keys|mutant) files=("${language[@]}") ;; *) files=("${lists[@]}") ;; esac
  case "$mode" in mutant*) unread || { echo KIT FAIL; exit 1; }; want=stays ;; *) want=moves ;; esac
  base=$(keyof base 2> "$TMPDIR/base-wide.txt")
  echo "base key: $base"
  cat "$TMPDIR/base-wide.txt"
  case "$base" in none*) echo "FAIL base: no key"; echo KIT FAIL; exit 1 ;; esac
  if grep -q '^wide:' "$TMPDIR/base-wide.txt"; then echo "FAIL base: adamic_admission_delta is keyed wide, so no probe can tell"; echo KIT FAIL; exit 1; fi
  echo "PASS base: adamic_admission_delta is not wide"
  for file in "${files[@]}"; do probe "$(basename "$file")" "$file" "$(textOf "$file")" "$want"; done
  probe unrelated README.md "probe" stays
  again=$(keyof again)
  [ "$again" = "$base" ] && echo "PASS restored tree keys as base" || { echo "FAIL restored tree keys $again"; failed=1; }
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
