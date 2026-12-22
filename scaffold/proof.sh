#!/usr/bin/env bash
# Every hand-written recipe declares what it's built from (#hscj3j8). A scaffold kit, never landed.
source scaffold/common.sh
root="$(pwd -P)"; changed="$(grep '^+++ b/.*\.go$' scaffold/change.patch | cut -c7-)"
flow=go/internal/flow native=go/compiler/native oracle=go/tests/oracle inputs=go/compiler/compiler_inputs graph=go/internal/apple_imports
floor() { printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/floor_probe/main.go":"%s/scaffold/floor_probe.go.txt"}}' "$root" "$root" > "$TMPDIR/floor.json"
  step build-floor go build -overlay "$TMPDIR/floor.json" -o "$TMPDIR/floor" ./go/command/steward/unit_key/cmd/floor_probe
  "$TMPDIR/floor" > "$TMPDIR/floor.txt" 2>&1; grep -E "^(WIDE|REFUSED|OPEN)" "$TMPDIR/floor.txt" | sort -u -k4 | head -60; grep "^HELD" "$TMPDIR/floor.txt" | sort -u; grep "^FLOOR" "$TMPDIR/floor.txt"
  # main's own row, which its fs.watch change (#394) moved past the baseline, is named and never passed over.
  if grep "^WIDE" "$TMPDIR/floor.txt" | grep -v '"function":"fileSystemWatchMutant"' > "$TMPDIR/wide.txt"; then echo "FAIL the floor: a wide site of this change"; failed=1; fi
  grep -q "^WIDE" "$TMPDIR/floor.txt" && echo "KNOWN on main: fileSystemWatchMutant keys go/tests/oracle on the whole tree"
  grep -q "^FLOOR units [0-9]* wide [0-9]* refused 0" "$TMPDIR/floor.txt" || { echo "FAIL the floor"; failed=1; }; }
keys='^(TestAFlowCorpusLoweringIsKeyedByItsProgram|TestADebugReviewProductIsKeyedByItsProgram|TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem|TestMovesSourceKeyNamesCompiler|TestTheRecordUnionSlotsProductIsKeyedByItsPrograms)$'
case "$mode" in
quick)
  # shellcheck disable=SC2086
  formatted $changed
  step vet go vet ./go/...
  step helpers go test -count=1 ./$inputs/ ./$graph/
  step keys go test -count=1 -v -run "$keys" ./$flow/ ./$native/ ./$oracle/; grep -E "^(--- |ok|FAIL)" "$TMPDIR/step-keys.log"
  [ "$(grep -c '^--- PASS' "$TMPDIR/step-keys.log")" = 5 ] || { echo "FAIL not all five key tests ran"; failed=1; }
  floor ;;
mutants)
  mutant flow-program $flow/corpus_products_test.go ./$flow/ TestAFlowCorpusLoweringIsKeyedByItsProgram 'append(append(compiler_inputs.Lowering(), "dedication"), program...)' 'append(compiler_inputs.Lowering(), "dedication", program[0][:0]+"go.work")'
  mutant debug-program $native/source_lines_products_test.go ./$native/ TestADebugReviewProductIsKeyedByItsProgram '"go/command/adamic"), program...)' '"go/command/adamic"), program[:0]...)'
  mutant record-null $oracle/record_union_slots_test.go ./$oracle/ TestTheRecordUnionSlotsProductIsKeyedByItsPrograms '\t\t\t"go/tests/oracle/record_union_slots_test.go",\n\t\t\t"go/tests/oracle/testdata/records_union_null.a",\n' '\t\t\t"go/tests/oracle/record_union_slots_test.go",\n'
  mutant moves-recipe $oracle/moves_test.go ./$oracle/ TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem '[]string{moveObjectsPath, "go/tests/oracle/moves_test.go"})' '[]string{moveObjectsPath})'
  mutant lowering-code $oracle/product_code_test.go ./$oracle/ TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem '\t"go/tests/oracle/cache_test.go",\n' ''
  mutant graph-first-file $graph/graph.go ./$graph/ TestAProgramsFilesAreWhatItsImportsLeadTo 'index < len(files); index++' 'index < 1; index++'
  mutant graph-export $graph/graph.go ./$graph/ TestAProgramsFilesAreWhatItsImportsLeadTo 'case ast.KindImportDeclaration, ast.KindExportDeclaration:' 'case ast.KindImportDeclaration:'
  mutant edit-unwritten $inputs/check.go ./$inputs/ TestCheckKeyMovesWithTellsAnUndeclaredFile 'write(file, "edited")' 'write(file, file)' ;;
tests)
  source go/setup/sandboxed-job.sh || exit 1
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
  sandboxed_typescript_source || exit 1; sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  packages="./$flow ./$native ./$oracle ./$inputs ./$graph ./go/internal/acheck ./go/tests/typescript/fixtures ./go/compiler/lower ./go/command/steward/unit_key/build_floor ./go/internal/compiler_census ./go/internal/reads_lines"
  sandboxed_products $packages > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -40 "$TMPDIR/products.log"; failed=1; }
  go test -json -count=1 -timeout 0 $packages > "$TMPDIR/suite.json" 2> "$TMPDIR/suite.err"; code=$?; echo "suite exit $code"; [ "$code" = 0 ] || failed=1
  python3 -I scaffold/failed.py.txt "$TMPDIR/suite.json" || failed=1 ;;
moved)
  source go/setup/sandboxed-job.sh || exit 1
  export GOFLAGS="-buildvcs=false -trimpath"
  sandboxed_typescript_source || exit 1; sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  packages=; for directory in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...); do packages="$packages ./${directory#"$PWD"/}"; done
  git apply -R scaffold/change.patch && git add -A go && commit "main's recipes" || { echo FAIL base; exit 1; }
  settle() { ADAMIC_BUILD_LOG="$TMPDIR/build-$1.log" sandboxed_products $packages > "$TMPDIR/products-$1.log" 2>&1 || { echo "FAIL $1 didn't settle"; tail -30 "$TMPDIR/products-$1.log"; failed=1; }; tail -1 "$TMPDIR/products-$1.log"; }
  settle base
  git apply scaffold/change.patch && git add -A go && commit "this change"
  # What moves by the recipes alone, main's go/compiler and go/internal test edits aside, is told by each product's declared files.
  settle head
  head -3 "$TMPDIR/build-base.log"; python3 -I scaffold/moved.py.txt "$TMPDIR/build-base.log" "$TMPDIR/build-head.log" || failed=1 ;;
floors)
  floor; echo "=== on main"; git apply -R scaffold/change.patch && git add -A go && commit "main" && floor; failed=0 ;;
cohere) cohere_zero ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
