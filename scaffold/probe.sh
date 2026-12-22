#!/usr/bin/env bash
# The product settle's reads, each held to the build that made it (#hscj3j8). `bash scaffold/probe.sh <Together|Apart>
# <Undeclared|Declared> [package ...]`: each package's product tests in one process, or each test in its own; how the
# controls must come out; every package with tests by default. Any script here that fails, fails it, and Loom keeps
# settle-kept.tgz (the logs and found/) only from a run that passes. CONTROLS_FOR=<the start of a product's name> asks that
# product's controls alone, for a run over some packages. Files: label_overlay.py says what is changed in go, reads.py how
# a read is judged, go/compiler/build_cache/build_window.go marks each build in the log. Never landed.
set -uo pipefail
mode=$1 expected=$2; shift 2
root="$(pwd -P)"
stop() { echo "PROBE FAIL: $1"; exit 1; }
export SETTLE_LOGS="$TMPDIR/settle-logs" SETTLE_TREE="$root" SETTLE_MODE="$mode"
export SETTLE_OVERLAY="$TMPDIR/overlay/label-overlay.json"
mkdir -p "$SETTLE_LOGS" "$TMPDIR/overlay" "$TMPDIR/found" || stop "its folders"
cat > "$TMPDIR/settle-one.sh" <<'SH'
name=$1 test=$2 binary=$3; shift 3
"$binary" "-test.testlogfile=$SETTLE_LOGS/${name}_$test.txt" "-test.run=^$test\$" "$@" > "$TMPDIR/one-${name}_$test.out" 2>&1
SH
cat > "$TMPDIR/settle-exec.sh" <<'SH'
binary=$1; shift
name="$(echo "${PWD#"$SETTLE_TREE"/}" | tr / +)-$$"
[ "$SETTLE_MODE" = Apart ] || exec "$binary" "-test.testlogfile=$SETTLE_LOGS/$name.txt" "$@"
rest=() expression=
for each in "$@"; do case "$each" in -test.run=*) expression=${each#-test.run=} ;; *) rest+=("$each") ;; esac; done
[ -n "$expression" ] || { echo "no -test.run among: $*"; exit 1; }
tests=$("$binary" "-test.list=$expression" | grep '^Test') || { echo "no test for $expression"; exit 1; }
echo "$tests" | xargs -P 6 -I{} bash "$TMPDIR/settle-one.sh" "$name" {} "$binary" "${rest[@]}"; code=$?
for test in $tests; do cat "$TMPDIR/one-${name}_$test.out"; done
exit "$code"
SH
python3 -I scaffold/label_overlay.py "$(go env GOROOT)" "$TMPDIR/overlay" || stop "the overlay"
python3 -I - go/setup/sandboxed-job.sh "$TMPDIR/settle-exec.sh" <<'PY' || stop "the settle's wrapper"
import sys
path, wrapper = sys.argv[1:]
text = open(path).read()
old = 'go test -count=1 -timeout 0 -run "${expressionOf[index]}" \\\n'
if text.count(old) != 1:
    sys.exit("the settle's go test line isn't there once")
open(path, "w").write(text.replace(old, 'go test -overlay "$SETTLE_OVERLAY" -exec "bash %s" -count=1 -timeout 0 -run "${expressionOf[index]}" \\\n' % wrapper))
PY
source go/setup/sandboxed-job.sh || stop "sandboxed-job.sh"
sandboxed_typescript_source || stop "the TypeScript source"
sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null || stop "npm"
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
go test -overlay "$SETTLE_OVERLAY" -c -o "$TMPDIR/labels.test" ./go/compiler/build_cache/ || stop "the labels' test"
(cd go/compiler/build_cache && "$TMPDIR/labels.test" -test.run '^TestSettleProbeNestedLabels$' "-test.testlogfile=$TMPDIR/labels.txt") || stop "the labels' test"
said="$(awk -F'\t' '/^in / { build = substr($1, 4); test = $2 } /probe-/ { split($0, word, " "); printf "%s=%s,%s ", word[2], build, test }' "$TMPDIR/labels.txt")"
echo "labels: $said"
[ "$said" = "probe-a=1, probe-b=2, probe-c=1, probe-d=1, probe-e=,TestSettleProbeNestedLabels " ] || stop "the labels don't hold"
packages="$*"
[ -n "$packages" ] || for directory in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...); do packages="$packages ./${directory#"$PWD"/}"; done
began=$(date +%s)
# shellcheck disable=SC2086
sandboxed_products $packages > "$TMPDIR/products.log" 2>&1; code=$?
echo "settle exit $code in $(( $(date +%s) - began )) s, $mode"
grep -E 'wave [0-9]+ of [0-9]+ settled|products settled for|failed in' "$TMPDIR/products.log"
[ "$code" = 0 ] || { grep -B2 -A12 -- '--- FAIL' "$TMPDIR/products.log" | head -80; tail -30 "$TMPDIR/products.log"; }
git ls-files > "$TMPDIR/tracked.txt" || stop "git ls-files"
read_began=$(date +%s)
python3 -I scaffold/reads.py "$SETTLE_LOGS" "$root" "$TMPDIR/tracked.txt" "$TMPDIR/found" "$expected" ${CONTROLS_FOR:+"$CONTROLS_FOR"}; read_code=$?
echo "read in $(( $(date +%s) - read_began )) s, exit $read_code"
for f in inside askers before loose; do echo "=== $f BEGIN"; gzip -9c "$TMPDIR/found/$f.tsv" | base64 -w0; echo; echo "=== $f END"; done
tar -C "$TMPDIR" -czf settle-kept.tgz settle-logs tracked.txt found || stop "keeping the logs"
[ "$code" = 0 ] || stop "the settle exited $code"
[ "$read_code" = 0 ] || stop "the reader exited $read_code"
echo "PROBE PASS"
