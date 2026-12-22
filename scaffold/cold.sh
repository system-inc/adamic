# Each package the changed map lets go, and two controls that need the compiler, alone: an empty product cache, its
# products settled by the map without it, then the tree's own map back and its tests run, every skip and failure named.
# Sourced in a Loom job after go/setup/sandboxed-job.sh, and never landed.
sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript && sandboxed_gate_inputs || exit 1
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
M=go/command/steward/policy/compiler-dependencies.json
cp $M "$TMPDIR/map.json"
python3 -I - $M "$TMPDIR/map-free.json" > "$TMPDIR/free" << 'PYTHON' || exit 1
import json, sys
compilers = json.load(open(sys.argv[1]))
free = json.load(open('scaffold/maps.json'))['1a all'] + ['go/internal/acheck', 'go/internal/worker/wasm']
for name in free:
    del compilers['packages'][name]
json.dump(compilers, open(sys.argv[2], 'w'), indent=4)
print('\n'.join(free))
PYTHON
for package in $(cat "$TMPDIR/free"); do
	name=$(echo "$package" | tr / _)
	export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/cold-$name"
	mkdir "$ADAMIC_BUILD_CACHE_DIR"
	cp "$TMPDIR/map-free.json" $M
	begun=$SECONDS
	sandboxed_products "./$package" > "$TMPDIR/settle-$name.log" 2>&1
	settled=$?
	took=$((SECONDS - begun))
	cp "$TMPDIR/map.json" $M
	begun=$SECONDS
	go test -json -count=1 -timeout 20m "./$package/" > "$TMPDIR/tests-$name.json" 2> "$TMPDIR/tests-$name.err"
	code=$?
	python3 -I - "$package" "$settled" "$took" "$code" "$((SECONDS - begun))" "$TMPDIR/tests-$name.json" "$TMPDIR/settle-$name.log" << 'PYTHON'
import json, re, sys
package, settled, took, code, ran, events, settle = sys.argv[1:]
ends, said = {}, {}
for line in open(events, errors='replace'):
    try:
        event = json.loads(line)
    except ValueError:
        continue
    test = event.get('Test')
    if test and event['Action'] in ('pass', 'fail', 'skip'):
        ends[test] = event['Action']
    if test and event['Action'] == 'output':
        said.setdefault(test, []).append(event['Output'].strip())
count = lambda word: sum(1 for each in ends.values() if each == word)
words = lambda test: ' '.join(each for each in said.get(test, []) if not re.match('(===|---)', each))
tail = open(settle, errors='replace').read().strip().split('\n')[-1]
print(f"COLD {package}: settle exit {settled} in {took} s ({tail[-150:]}); tests exit {code} in {ran} s: "
      f"{count('pass')} pass, {count('fail')} fail, {count('skip')} skip")
for test, end in ends.items():
    if end == 'skip':
        print('  SKIP', test, '|', words(test)[:170])
    if end == 'fail':
        print('  FAILED', test, '|', words(test)[:330])
PYTHON
done
echo COLD RUN ENDED
