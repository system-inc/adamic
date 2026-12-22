#!/usr/bin/env bash
# The product settle's reads, each held to what the builds open around it declare (#hscj3j8). `bash
# scaffold/settle_probe.sh <parallel>`: go test's -parallel for each product run, "" for go's own. Never landed.
set -u
root="$(pwd -P)"
export SETTLE_LOGS="$TMPDIR/settle-logs" SETTLE_PARALLEL="${1:-}"
mkdir -p "$SETTLE_LOGS"
cat > "$TMPDIR/settle-exec.sh" <<'SH'
binary=$1; shift
name="$SETTLE_LOGS/$(echo "${PWD#"$SETTLE_TREE"/}" | tr / +)-$$.txt"
exec "$binary" "-test.testlogfile=$name" ${SETTLE_PARALLEL:+"-test.parallel=$SETTLE_PARALLEL"} "$@"
SH
export SETTLE_TREE="$root" SETTLE_OVERLAY="$TMPDIR/overlay/label-overlay.json"
mkdir -p "$TMPDIR/overlay"
python3 -I scaffold/label_overlay.py "$(go env GOROOT)" "$TMPDIR/overlay" || exit 1
python3 -I - go/setup/sandboxed-job.sh "$TMPDIR/settle-exec.sh" <<'PY'
import sys
path, wrapper = sys.argv[1:]
text = open(path).read()
old = 'go test -count=1 -timeout 0 -run "${expressionOf[index]}" \\\n'
assert text.count(old) == 1
open(path, "w").write(text.replace(old, 'go test -overlay "$SETTLE_OVERLAY" -exec "bash %s" -count=1 -timeout 0 -run "${expressionOf[index]}" \\\n' % wrapper))
PY
source go/setup/sandboxed-job.sh || exit 1
sandboxed_typescript_source || exit 1
sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null || exit 1
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
go build ./go/compiler/build_cache/ || exit 1
go test -overlay "$SETTLE_OVERLAY" -c -o "$TMPDIR/labels.test" ./go/compiler/build_cache/ || exit 1
(cd go/compiler/build_cache && "$TMPDIR/labels.test" -test.run '^TestSettleProbeNestedLabels$' "-test.testlogfile=$TMPDIR/labels.txt") || exit 1
said="$(awk '$1 == "in" { label = $2 } /probe-/ { printf "%s=%s ", $2, label }' "$TMPDIR/labels.txt")"
echo "nested labels: $said"
[ "$said" = "probe-a=1 probe-b=2 probe-c=1 probe-d=1 probe-e= " ] || { echo "the labels don't hold"; exit 1; }
packages=
for directory in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...); do packages="$packages ./${directory#"$PWD"/}"; done
began=$(date +%s)
# shellcheck disable=SC2086
sandboxed_products $packages > "$TMPDIR/products.log" 2>&1; code=$?
echo "settle exit $code in $(( $(date +%s) - began )) s, parallel ${SETTLE_PARALLEL:-go\'s own}"
grep -E 'wave [0-9]+ of [0-9]+ settled|products settled for|failed in' "$TMPDIR/products.log"
[ "$code" = 0 ] || grep -B2 -A12 -- '--- FAIL' "$TMPDIR/products.log" | head -60
du -sh "$SETTLE_LOGS"; ls "$SETTLE_LOGS" | wc -l
git ls-files > "$TMPDIR/tracked.txt"
read_began=$(date +%s)
python3 -I scaffold/labelled_reads.py "$SETTLE_LOGS" "$root" "$TMPDIR/tracked.txt" undeclared.tsv
echo "read and held in $(( $(date +%s) - read_began )) s"
tar -C "$TMPDIR" -czf settle-logs.tgz settle-logs tracked.txt && ls -l settle-logs.tgz undeclared.tsv && cp undeclared.tsv "$TMPDIR/" && tar -czf settle-kept.tgz settle-logs.tgz undeclared.tsv
