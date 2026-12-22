#!/usr/bin/env bash
# One product asked for with a setting unset, set, and unset again, in one cache: demo.sh <Held|Forgotten>. Never landed.
set -u
source go/setup/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null 2>&1 && sandboxed_gate_inputs || exit 1
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1
wrong=0
ask() { # package, tests, product, what the set run should be
  local round=0 each said
  for each in unset set unset; do
    round=$((round + 1)); export ADAMIC_BUILD_LOG="$TMPDIR/log-$3-$round"
    if [ $each = set ]; then export ADAMIC_OWNERSHIP_QUERY=1; else unset ADAMIC_OWNERSHIP_QUERY; fi
    go test -count=1 -timeout 0 -run "^($2)\$" "./$1/" > "$TMPDIR/out" 2>&1 || { tail -15 "$TMPDIR/out"; echo "DEMO FAIL $3"; exit 1; }
    said="$(grep -E "^build $3 " "$ADAMIC_BUILD_LOG" | cut -d' ' -f3,4 | sort -u | tr '\n' ' ')"
    echo "$3, round $round, $each: $said"
    case "$round $said" in "1 "*miss*|"3 "*hit*) ;; "2 "*$4*) ;; *) wrong=1 ;; esac
  done
}
want=miss; [ "$1" = Held ] || want=hit
ask go/tests/oracle TestProduct_AsyncCountStable async-count-false-stable $want
ask go/internal/worker 'TestProduct_WorkerCompiler|TestProduct_WorkerWasmTransform' worker_wasm_transform $want
[ $wrong = 0 ] && echo "DEMO PASS $1" || { echo "DEMO FAIL $1"; exit 1; }
