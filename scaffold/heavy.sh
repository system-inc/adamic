# The packages light.sh leaves out. Run both for a change to go/compiler/build_cache, go/compiler/toolchain or
# anything else every package builds with: light alone says too little there.
source go/setup/sandboxed-job.sh || exit 1
sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript && sandboxed_gate_inputs || exit 1
# Every 3 seconds, the memory this job holds that isn't file cache, and the most of it at the end (Capacity's question).
G=/sys/fs/cgroup$(sed -n 's/^0:://p' /proc/self/cgroup)
( most=0; while sleep 3; do now=$(awk '$1=="anon"{print $2}' "$G/memory.stat" 2>/dev/null || echo 0); [ "${now:-0}" -gt "$most" ] && { most=$now; echo $((most/1048576)) > "$TMPDIR/anon"; }; done ) &
SAMPLER=$!
trap 'kill "$SAMPLER" 2>/dev/null; echo "ANON most $(cat "$TMPDIR/anon" 2>/dev/null || echo unread) MiB"' EXIT
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
heavy='go/command/adamic$|go/command/adamic_admission_delta$|go/progress/adapted_tree$|go/tests/oracle$|go/compiler/native$|go/compiler/lower$|go/progress/lane$|go/compiler/load/projects$|go/internal/worker|go/internal/split$|go/tests/typescript/fixtures$|go/compiler/bridge/|go/internal/unicode_properties$|go/progress/meter$|go/command/adamic_test262$'
P=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./go/... | grep -E "$heavy" | sed 's#github.com/system-inc/adamic#.#; s#$#/#' | tr '\n' ' ')
echo "HEAVY $(echo $P | wc -w) packages"
sandboxed_products $P > "$TMPDIR/settle.log" 2>&1 || { echo "the products didn't settle"; tail -30 "$TMPDIR/settle.log"; exit 1; }
go test -count=1 -timeout 0 $P > "$TMPDIR/light.log" 2>&1; code=$?
grep -E '^(FAIL|--- FAIL|panic)|_test\.go:[0-9]+:' "$TMPDIR/light.log" | head -40
# A failed test's own words, up to 60 lines each: a red without them can't be explained later.
grep -nE '^ *--- FAIL' "$TMPDIR/light.log" | cut -d: -f1 | head -12 | while read -r at; do sed -n "${at},$((at+60))p" "$TMPDIR/light.log" | cut -c1-4000 | awk 'NR>1 && /^ *--- |^ok |^FAIL/{exit} {print "WORDS " $0}'; done
echo "ok $(grep -c '^ok' "$TMPDIR/light.log") FAIL $(grep -c '^FAIL.*github' "$TMPDIR/light.log")"
exit $code
