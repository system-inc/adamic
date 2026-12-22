#!/usr/bin/env bash
# The whole suite's test logs held to every unit's key, each finding with the line that made it (#mytpbkm). A scaffold
# kit, never landed. It adds no Go package to the tree: its reader and go's own changed testdeps are overlaid.
set -u
failed=0
root="$(pwd -P)"
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
export GOFLAGS="-buildvcs=false -trimpath"
# shellcheck disable=SC1091
source go/setup/sandboxed-job.sh || exit 1
goroot="$(go env GOROOT)"
deps=testing/internal/testdeps/deps.go
python3 -I scaffold/testdata/testdeps_patch.py.txt "$goroot/src/$deps" "$TMPDIR/deps.go" || exit 1
printf '{"Replace":{"%s":"%s"}}' "$goroot/src/$deps" "$TMPDIR/deps.go" > "$TMPDIR/sites.json"
printf '{"Replace":{"%s":"%s"}}' "$root/go/command/steward/audit_reads/cmd/readlogs/main.go" \
  "$root/scaffold/testdata/readlogs.go.txt" > "$TMPDIR/readlogs.json"
# Both overlays are built first, so a mistake in the kit costs a minute and not the suite.
go build -overlay "$TMPDIR/readlogs.json" -o "$TMPDIR/readlogs" ./go/command/steward/audit_reads/cmd/readlogs || exit 1
road() { go test -overlay "$TMPDIR/sites.json" -exec "bash $root/scaffold/test-log-exec.sh $1 $root" -json -count=1 -timeout 0 "${@:2}"; }
road "$TMPDIR/first" ./go/internal/reads_lines > "$TMPDIR/first.json" 2>&1 || { tail -20 "$TMPDIR/first.json"; exit 1; }
"$TMPDIR/readlogs" "$TMPDIR/first" "$root" | grep -v 'has no test binary' || exit 1
[ "${1:-whole}" = first ] && exit 0
sandboxed_typescript_source || exit 1
sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
packages=
for directory in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...); do packages="$packages ./${directory#"$PWD"/}"; done
echo "packages with tests: $(echo $packages | wc -w)"
settleStart=$(date +%s)
# shellcheck disable=SC2086
sandboxed_products $packages > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -40 "$TMPDIR/products.log"; failed=1; }
echo "settled in $(( $(date +%s) - settleStart )) s"
suiteStart=$(date +%s)
# shellcheck disable=SC2086
road "$TMPDIR/logs" $packages > "$TMPDIR/suite.json" 2> "$TMPDIR/suite.err"; echo "suite exit $? in $(( $(date +%s) - suiteStart )) s"
tail -5 "$TMPDIR/suite.err"
python3 -I - "$TMPDIR/suite.json" <<'PY'
import json, sys
ended = {"pass": 0, "fail": 0, "skip": 0}
said = {}
for line in open(sys.argv[1], errors="replace"):
    try:
        event = json.loads(line)
    except ValueError:
        continue
    key = (event.get("Package"), event.get("Test"))
    if event.get("Action") == "output":
        said.setdefault(key, []).append(event["Output"])
    if event.get("Action") in ended:
        if not event.get("Test"):
            ended[event["Action"]] += 1
        if event["Action"] == "fail":
            print("FAILED", key)
            print("".join(said.get(key, []))[-1200:])
        said.pop(key, None)
print("packages:", ended)
PY
git status --porcelain --ignore-submodules | head -5
/usr/bin/time -v "$TMPDIR/readlogs" "$TMPDIR/logs" "$root" 2> "$TMPDIR/time.txt" || { echo "FAIL the reader"; failed=1; }
grep -E 'Maximum resident|Elapsed' "$TMPDIR/time.txt" || tail -5 "$TMPDIR/time.txt"
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
