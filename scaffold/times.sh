#!/usr/bin/env bash
# The whole suite by the Tests step's own recipe, once, for each package's seconds from one run. Never landed.
source go/setup/sandboxed-job.sh || exit 1
sandboxed_repositories && sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
P=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./... | sed 's#github.com/system-inc/adamic#.#' | tr '\n' ' ')
sandboxed_products $P > "$TMPDIR/settle.log" 2>&1 || { echo "the products didn't settle"; tail -30 "$TMPDIR/settle.log"; exit 1; }
go build ./... && go vet ./... || exit 1
echo "TIMES $(echo $P | wc -w) packages, $(nproc) cores, at $(git rev-parse HEAD~0)"; began=$SECONDS
go test -count=1 -timeout 0 $P > "$TMPDIR/tests.log" 2>&1; code=$?
grep -E '^(ok|FAIL|---? FAIL|--- FAIL|panic)' "$TMPDIR/tests.log" | cut -c1-200
echo "TIMES ended exit $code in $((SECONDS - began)) s, ok $(grep -c '^ok' "$TMPDIR/tests.log")"
exit $code
