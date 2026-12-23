#!/usr/bin/env bash
# The same fifty packages as J-11kvd9k at the same commit, for what its trace alone can't say: go's own test logs, the
# products' declared inputs by key, and the files git doesn't hold. Never landed.
source go/setup/sandboxed-job.sh && sandboxed_repositories && sandboxed_typescript_source && sandboxed_npm adamic/language/api adamic/language/typescript && sandboxed_gate_inputs || exit 1
export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath" GOMAXPROCS=8
root=$(pwd -P); K="$TMPDIR/kit"; mkdir -p "$K" "$TMPDIR/logs"
P=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./go/command/steward/... ./go/internal/... ./go/compiler/load/... | grep -vE 'go/internal/(worker|fuzz|flow|fresh|lowered|apple|unicode_properties)' | sed 's#github.com/system-inc/adamic#.#; s#$#/#' | tr '\n' ' ')
echo "SIBLING $(echo $P | wc -w) packages at $(git rev-parse HEAD), root $root, HOME $HOME, TMPDIR $TMPDIR, GOTMPDIR ${GOTMPDIR:-}, GOCACHE $(go env GOCACHE), cache $ADAMIC_BUILD_CACHE_DIR, GOROOT $(go env GOROOT), GOMODCACHE $(go env GOMODCACHE)"
sandboxed_products $P > "$TMPDIR/settle.log" 2>&1 || { echo "the products didn't settle"; tail -30 "$TMPDIR/settle.log"; exit 1; }
echo "SETTLED at $SECONDS s"
cat > "$TMPDIR/log.sh" <<'WRAP'
logs=$1 root=$2 binary=$3
shift 3
name=$(echo "${PWD#"$root"/}" | sed 's#/#__#g')
exec "$binary" "-test.testlogfile=$logs/$name.log" "$@"
WRAP
go test -exec "bash $TMPDIR/log.sh $TMPDIR/logs $root" -p 8 -count=1 -timeout 0 $P > "$TMPDIR/tests.log" 2>&1; code=$?
grep -E '^(ok|FAIL|--- FAIL)' "$TMPDIR/tests.log" | awk '{print "TIME", $1, $2, $3}'
echo "TESTED exit $code at $SECONDS s, $(ls "$TMPDIR/logs" | wc -l) logs"
{ git ls-files -o; for sub in libraries/cohere libraries/cohere/libraries/typescript_go; do git -C "$sub" ls-files -o | sed "s#^#$sub/#"; done; } | grep -vE '^scaffold/' > "$K/untracked"
cat > "$TMPDIR/logs.py" <<'PY'
import os, sys
root, logs = sys.argv[1:]
for name in sorted(os.listdir(logs)):
    package = name[:-4].replace('__', '/'); at = os.path.join(root, package); seen = {}
    for line in open(os.path.join(logs, name), errors='replace'):
        verb, _, rest = line.rstrip('\n').partition(' ')
        if verb == 'chdir': at = os.path.normpath(os.path.join(at, rest))
        elif verb in ('open', 'stat') and rest: seen.setdefault(os.path.normpath(os.path.join(at, rest)), set()).add(verb)
    for path in sorted(seen): print(package, '+'.join(sorted(seen[path])), path, sep='\t')
PY
python3 -I "$TMPDIR/logs.py" "$root" "$TMPDIR/logs" | gzip -9 > "$K/heard.tsv.gz"
cat > "$TMPDIR/products.go" <<'GO'
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

type product struct {
	Name         string
	Files        []string
	Flags        []string
	NamesModules bool
}

func main() {
	root, cache := os.Args[1], os.Args[2]
	records, _ := filepath.Glob(filepath.Join(cache, "local", "*.json"))
	products, unkept := map[string]product{}, 0
	for _, record := range records {
		content, readError := os.ReadFile(record)
		if readError != nil {
			panic(readError)
		}
		var inputs build_cache.Inputs
		if decodeError := json.Unmarshal(content, &inputs); decodeError != nil {
			panic(decodeError)
		}
		key, keyError := build_cache.Key(root, inputs)
		if keyError != nil {
			unkept++
			continue
		}
		if _, statError := os.Stat(filepath.Join(cache, "local", key)); statError != nil {
			unkept++
			continue
		}
		products[key] = product{inputs.Name, inputs.Files, inputs.Flags, inputs.Modules != nil}
	}
	fmt.Fprintln(os.Stderr, "PRODUCTS", len(records), "records,", len(products), "kept,", unkept, "with no product under their key")
	if encodeError := json.NewEncoder(os.Stdout).Encode(products); encodeError != nil {
		panic(encodeError)
	}
}
GO
printf '{"Replace":{"%s/go/command/scaffold_products/main.go":"%s/products.go"}}' "$root" "$TMPDIR" > "$TMPDIR/overlay.json"
go run -overlay "$TMPDIR/overlay.json" ./go/command/scaffold_products "$root" "$ADAMIC_BUILD_CACHE_DIR" > "$K/products.json" || exit 1
ls "$ADAMIC_BUILD_CACHE_DIR" | grep -v '^local$' | head -5
echo "KIT $(wc -l < "$K/untracked") untracked, $(zcat "$K/heard.tsv.gz" | wc -l) paths heard, block $(sha256sum < /opt/adamic-block/manifest.json | cut -c1-16)"
tar -czf kit.tgz -C "$K" . && ls -la kit.tgz
exit $code
