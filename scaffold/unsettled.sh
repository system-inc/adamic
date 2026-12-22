# Packages whose tests open a product, on an empty product cache with nothing settled: each must fail, naming what wasn't
# built. Sourced in a Loom job after go/setup/sandboxed-job.sh, and never landed.
sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript && sandboxed_gate_inputs || exit 1
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
green=0
for package in go/internal/acheck go/internal/worker/wasm go/internal/regexp go/internal/unicode_properties go/compiler/load go/command/adamic_gate; do
	name=$(echo "$package" | tr / _)
	export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/empty-$name"
	mkdir "$ADAMIC_BUILD_CACHE_DIR"
	go test -count=1 -timeout 20m -skip '^TestProduct_' "./$package/" > "$TMPDIR/unsettled-$name.log" 2>&1
	code=$?
	echo "UNSETTLED $package: tests exit $code, $(grep -cE '^ *--- FAIL' "$TMPDIR/unsettled-$name.log") failed, $(find "$ADAMIC_BUILD_CACHE_DIR" -type f | wc -l) files in its cache after"
	grep -E 'not built|built ahead|settle|isn.t here|no product' "$TMPDIR/unsettled-$name.log" | head -2 | cut -c1-260
	[ "$code" != 0 ] || green=$((green + 1))
done
echo "UNSETTLED ENDED, $green green"
