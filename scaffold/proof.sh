#!/usr/bin/env bash
# Every hand-written recipe declares what it's built from (#hscj3j8). A scaffold kit, never landed.
source scaffold/common.sh
root="$(pwd -P)"; changed="$(grep '^+++ b/.*\.go$' scaffold/change.patch | cut -c7-)"
flow=go/internal/flow native=go/compiler/native oracle=go/tests/oracle inputs=go/compiler/compiler_inputs graph=go/internal/apple_imports
floor() { printf '{"Replace":{"%s/go/command/steward/unit_key/cmd/floor_probe/main.go":"%s/scaffold/floor_probe.go.txt"}}' "$root" "$root" > "$TMPDIR/floor.json"
  step build-floor go build -overlay "$TMPDIR/floor.json" -o "$TMPDIR/floor" ./go/command/steward/unit_key/cmd/floor_probe
  "$TMPDIR/floor" > "$TMPDIR/floor.txt" 2>&1; grep -E "^(WIDE|REFUSED|OPEN)" "$TMPDIR/floor.txt" | sort -u | cut -c1-420 | head -500; grep "^HELD" "$TMPDIR/floor.txt" | sort -u; grep "^FLOOR" "$TMPDIR/floor.txt"
  if grep -q "^WIDE" "$TMPDIR/floor.txt"; then echo "FAIL the floor: a wide site"; failed=1; fi
  grep -q "^FLOOR units [0-9]* wide [0-9]* refused 0" "$TMPDIR/floor.txt" || { echo "FAIL the floor"; failed=1; }; }
keys='^(TestAFlowCorpusLoweringIsKeyedByItsProgram|TestADebugReviewProductIsKeyedByItsProgram|TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem|TestMovesSourceKeyNamesCompiler|TestTheRecordUnionSlotsProductIsKeyedByItsPrograms)$'
lower=go/compiler/lower recipes=go/command/steward/product_recipes
settle_probe() {
  cp scaffold/build_window.go.txt go/compiler/build_cache/build_window.go
  cp scaffold/build_window_test.go.txt go/compiler/build_cache/build_window_test.go
  cp scaffold/settle_control.a.txt go/tests/oracle/testdata/generators_several/settle_control.a
  git apply scaffold/window.patch || { echo FAIL window; exit 1; }
  git add -A go && commit "the probe"; exec bash scaffold/probe.sh "$@"
}
case "$mode" in
settle) shift; settle_probe "$@" ;;
treewide) # every package whose tests read Go files across the tree, which a change to any recipe can turn red
  source go/setup/sandboxed-job.sh || exit 1
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 GOFLAGS="-buildvcs=false -trimpath"
  sandboxed_typescript_source || exit 1; sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null || exit 1
  packages="$(grep -E '^reads \S+ (\*|go/\*|go/\*\*/\*|go/compiler/\S*|go/tests/oracle/|go/internal/)\S*\.go$' go/command/steward/policy/executors.txt | awk '{print "./"$2"/"}' | sort -u | grep -vE '^./go/(tests/oracle|compiler/native|compiler/lower|compiler/build_cache)/$' | tr '\n' ' ')"
  packages="$packages $(go list ./go/command/steward/... ./go/internal/adamic_lint/... | sed 's|github.com/system-inc/adamic|.|' | tr '\n' ' ')"
  echo "packages $(echo $packages | tr ' ' '\n' | sort -u | wc -l)"; packages="$(echo $packages | tr ' ' '\n' | sed 's|/$||' | sort -u | tr '\n' ' ')"
  sandboxed_products $packages > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -40 "$TMPDIR/products.log"; failed=1; }
  go test -json -count=1 -timeout 0 $packages > "$TMPDIR/suite.json" 2> "$TMPDIR/suite.err"; code=$?; echo "suite exit $code"; [ "$code" = 0 ] || failed=1
  python3 -I scaffold/failed.py.txt "$TMPDIR/suite.json" || failed=1 ;;
some) # some <package> <pattern>: the products of one package's tests by name, built here after those they wait on
  source go/setup/sandboxed-job.sh || exit 1
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 GOFLAGS="-buildvcs=false -trimpath"
  sandboxed_typescript_source || exit 1; sandboxed_npm adamic/language/api adamic/language/typescript > /dev/null || exit 1
  shift; while [ $# -gt 0 ]; do go test -count=1 -timeout 0 -v -run "$2" "./$1/" > "$TMPDIR/some.log" 2>&1 || failed=1
    grep -E "^(--- |ok|FAIL)|the C turns on" "$TMPDIR/some.log" | cut -c1-300; grep -q "^--- PASS" "$TMPDIR/some.log" || { tail -30 "$TMPDIR/some.log"; failed=1; }; shift 2; done ;;
main-settle) shift; git apply -R scaffold/change.patch && git add -A go && commit "main's recipes" || { echo FAIL base; exit 1; }; settle_probe "$@" ;;
identity)
  python3 -I - <<'PY' || exit 1
path = "go/tests/oracle/ownership_query_test.go"
old = "	return build_cache.Product(test, inputs, func(directory string) error {\n		for index, path := range ownershipProvenPaths {"
text = open(path).read()
if text.count(old) != 1:
    raise SystemExit("the ownership recipe isn't there once")
open(path, "w").write(text.replace(old, "	identity(test) // the control: the result cache's key, made before the build\n" + old))
PY
  shift; settle_probe "$@" ;;
quick)
  # shellcheck disable=SC2086
  formatted $changed
  step vet go vet ./go/...
  step helpers go test -count=1 ./$inputs/ ./$graph/
  step keys go test -count=1 -v -run "$keys" ./$flow/ ./$native/ ./$oracle/; grep -E "^(--- |ok|FAIL)" "$TMPDIR/step-keys.log"
  [ "$(grep -c '^--- PASS' "$TMPDIR/step-keys.log")" = 5 ] || { echo "FAIL not all five key tests ran"; failed=1; }
  step cycle-keys go test -count=1 -v -run '^TestCycleEquality(ProgramInputsTrackImportedModules|ProductsHaveBuilders)$' ./$lower/
  grep -E "^(--- |ok|FAIL)" "$TMPDIR/step-cycle-keys.log"
  step input-trees go test -count=1 -v -run '^(TestTheInputTreesHoldEveryFolderAnInputFixtureReads|TestAParseBinaryIsKeyedByWhatMakesItsSource|TestAProgramRegionBinaryIsKeyedByTheCompilerOfItsArchive|TestMoveDeterminismIsKeyedByTheCompilerItRuns)$' ./$oracle/; grep -E "^--- " "$TMPDIR/step-input-trees.log"
  step holding go test -count=1 -v -run '^(TestAProductHoldingAnotherMovesWithIt|TestTheDebugCommandDriverIsKeyedByTheTestBinariesItCopies|TestTheOverlaysImportsAreInItsInputs|TestTheLatentOverlayIsKeyedByThePackageItsSourcesImport|TestTheServiceHoldsTheKeyOfTheCompilerThatMakesIt|TestTheAgreementCHoldsTheKeyOfTheCompilerThatLowersIt)$' ./go/compiler/build_cache/ ./$native/ ./$native/runtime_products/ ./go/progress/census/latent/; grep -E "^--- " "$TMPDIR/step-holding.log"
  step lists go test -count=1 -v -run '^(TestBuildSite.*|TestAReadingHolds.*|TestAList.*|TestAProduct.*|TestTheBaselineCountIsPinned)$' ./go/command/steward/unit_key/build_sites/ ./go/command/steward/unit_key/build_floor/
  grep -E "^ *(--- FAIL|ok|FAIL)|_test.go:[0-9]+:" "$TMPDIR/step-lists.log" | cut -c1-400 | head -60
  step list-uses go test -count=1 -v -run '^(TestTheRuntimeBuildReachesOnlyItsDeclaredFiles|TestTheLeanBuildReachesOnlyItsDeclaredFiles|TestTheNativeFilesAreAgreementProductsOwn|TestMovesSourceKeyNamesCompiler)$' ./$native/runtime_products/ ./$oracle/ ./$oracle/count_products/
  grep -E "^--- " "$TMPDIR/step-list-uses.log"
  step reads-lines go test -count=1 ./go/internal/reads_lines/...
  step recipes go test -count=1 -v ./$recipes/
  echo "=== RECIPES"; grep -E "the tree only|recipes.json only" "$TMPDIR/step-recipes.log"; echo "=== RECIPES END"
  grep -E "^(--- |ok|FAIL)|recipes, each" "$TMPDIR/step-recipes.log"
  floor ;;
freed) # the packages the change stops holding from reuse, and which of them each real edit moves
  holders() { grep '^HOLDS' "$TMPDIR/floor.txt" | awk '{print $2}' | sort -u; }
  floor; holders > "$TMPDIR/now-held"; cp "$TMPDIR/floor.txt" "$TMPDIR/now.txt"
  git apply -R scaffold/claims.patch && git add -A go && commit "before the change" || { echo "FAIL before"; exit 1; }
  floor > "$TMPDIR/before.log" 2>&1; holders > "$TMPDIR/before-held"
  git apply scaffold/claims.patch && git add -A go && commit "the change" || { echo "FAIL the change"; exit 1; }
  comm -23 "$TMPDIR/before-held" "$TMPDIR/now-held" > "$TMPDIR/freed"
  echo "BEFORE $(wc -l < "$TMPDIR/before-held") held, NOW $(wc -l < "$TMPDIR/now-held")"
  sed 's/^/FREED /' "$TMPDIR/freed"; sed 's/^/STILL /' "$TMPDIR/now-held"; grep '^HOLDS' "$TMPDIR/now.txt" | sort -u
  go build -overlay "$TMPDIR/floor.json" -o "$TMPDIR/floor" ./go/command/steward/unit_key/cmd/floor_probe || { echo "FAIL the probe"; exit 1; }
  keys() { "$TMPDIR/floor" > "$TMPDIR/keys.txt" 2>&1; grep '^KEY' "$TMPDIR/keys.txt" | sort > "$1"
    [ "$(wc -l < "$1")" = 123 ] || { echo "FAIL $(wc -l < "$1") keys"; grep -E '^(OPEN|REFUSED)' "$TMPDIR/keys.txt" | head -5; failed=1; }; }
  keys "$TMPDIR/keys-0"
  compare() { keys "$TMPDIR/keys-next"; comm -13 "$TMPDIR/keys-0" "$TMPDIR/keys-next" | awk '{print $2}' | sort > "$TMPDIR/moved"
    echo "EDIT $1: $(wc -l < "$TMPDIR/moved") of 123 keys move; freed: $(comm -12 "$TMPDIR/moved" "$TMPDIR/freed" | sed 's|github.com/system-inc/adamic/go/||' | tr '\n' ' ')| big: $(grep -E 'go/(compiler/lower|compiler/native|tests/oracle)$' "$TMPDIR/moved" | sed 's|github.com/system-inc/adamic/go/||' | tr '\n' ' ')"
    [ "$1" = README.md ] || [ -s "$TMPDIR/moved" ] || { echo "FAIL $1 moves no key"; failed=1; }
    grep '^WHOLE' "$TMPDIR/keys.txt" | sort > "$TMPDIR/whole"; [ ! -s "$TMPDIR/whole" ] || { echo "FAIL $1: $(wc -l < "$TMPDIR/whole") keys on the whole tree, so its moves prove nothing:"; head -3 "$TMPDIR/whole" | cut -c1-400; failed=1; }; }
  keys "$TMPDIR/keys-again"; cmp -s "$TMPDIR/keys-0" "$TMPDIR/keys-again" && echo "PASS two readings of one tree give the same keys" || { echo "FAIL the keys aren't steady"; failed=1; }
  while read -r file; do
    [ -f "$file" ] || { echo "FAIL no file $file"; failed=1; continue; }
    cp "$file" "$TMPDIR/file.keep"; if [ "$file" = go.work ]; then printf '\n// the proof edits this\n' >> "$file"; else printf '\n' >> "$file"; fi
    git add "$file" && commit "edit $file" || { echo "FAIL commit $file"; failed=1; continue; }
    compare "$file"
    cp "$TMPDIR/file.keep" "$file"; git add "$file" && commit "restore $file" || { echo "FAIL restore $file"; failed=1; break; }
  done <<'FILES'
README.md
go.work
go/compiler/load/host_axioms.json
go/compiler/native_runtime/c/adamic.c
go/compiler/native_runtime/target.go
go/compiler/native/lean_build.go
go/compiler/native/agreement_products/agreementproducts.go
go/compiler/native/testdata/fswatch/shared.c
go/compiler/native/testdata/watchfile/hooks.c
go/compiler/native/wasm/shim.mjs
go/command/adamic/testdata/wasi/request.a
go/internal/worker/wasm/harness.mjs
adamic/language/source.json
go/tests/oracle/testdata/program_region/census.csv
go/tests/oracle/testdata/program_region/parse_manifest.json
go/tests/oracle/testdata/moves/accepted/objects.a
go/tests/oracle/testdata/moves/accepted/cleanup.a
go/tests/oracle/testdata/slab_sizes.a
go/tests/oracle/testdata/program_region/million.a
go/tests/typescript/fixtures/host/14_getCurrentDirectory.a
go/tests/oracle/testdata/records_union_null.a
go/tests/oracle/testdata/stdout_columns/columns.a
go/tests/oracle/node/json_types.go
go/tests/oracle/count_products/run.go
FILES
  # typescript_go is a submodule of cohere, so a file added there moves its commit, then cohere's, then the tree's.
  at=libraries/cohere/libraries/typescript_go added=tsc/internal/ast/added_by_the_proof.go
  level() { git -C "$1" add "$2" && git -C "$1" -c user.name=proof -c user.email=proof@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q -m "a file added inside cohere"; }
  printf 'package ast\n' > "$at/$added"
  level "$at" "$added" && level libraries/cohere libraries/typescript_go && git add libraries/cohere && commit "cohere's pin moves" || { echo "FAIL the pin"; git status --short | head -5; failed=1; }
  compare "a file added in $at/tsc/internal/ast, and the pins moved to it" ;;
changes-before) # the table of ways to change a list, asked of the walker as it was: each FAIL row got a file past it
  sites=go/command/steward/unit_key/build_sites
  cp $sites/walk_changes_test.go $TMPDIR/keep.go && git apply -R --include='go/command/steward/unit_key/build_sites/*' scaffold/claims.patch && cp $TMPDIR/keep.go $sites/walk_changes_test.go || { echo "FAIL before"; exit 1; }
  sed -i 's/ || outer.ReachesInputs != reaches//; s/outer.ReachesInputs/reaches/' $sites/walk_changes_test.go
  python3 -I - $sites/walk_changes_test.go <<'PY'
import sys
s = open(sys.argv[1]).read(); i = s.index("func TestTheInputsFieldsAreTheirTypesOwn"); j = s.index("\n}\n", i) + 3
s = s[:i] + s[j:]
for name in ('	"reflect"\n', '	"slices"\n', '\n	"github.com/system-inc/adamic/go/compiler/build_cache"\n'): s = s.replace(name, "", 1)
open(sys.argv[1], "w").write(s)
PY
  go test -count=1 -v -run '^TestBuildSite(AProductsFilesSomething|ARunsArguments)' ./$sites/ > "$TMPDIR/before.log" 2>&1
  grep -E '^ *--- |build failed|walk_changes_test.go:[0-9]+:[0-9]+' "$TMPDIR/before.log" | cut -c1-200 ;;
change-mutants)
  sites=go/command/steward/unit_key/build_sites all=TestBuildSiteAProductsFilesSomethingCanChangeAreUnread
  mutant local-unheld $sites/walk_scope.go ./$sites/ $all 'followed.local = true' 'followed.local = false'
  mutant unpaired-passed $sites/walk_scope_uses.go ./$sites/ $all '\t\tif len(targets) == len(values) {\n\t\t\trecord.value = values[index]\n\t\t}' '\t\tif len(targets) != len(values) && len(values) > 0 {\n\t\t\tcontinue\n\t\t}\n\t\tif len(values) > 0 {\n\t\t\trecord.value = values[index]\n\t\t}'
  mutant uses-passed $sites/walk_scope_uses.go ./$sites/ $all '\t\tscope.inputs = append(scope.inputs, walkInputs{written: parent, field: use.field, place: use.place})' '\t\t_ = parent'
  mutant given-another $sites/walk_scope_uses.go ./$sites/ $all '\tfield := scope.productFiles(statement.Lhs[slices.Index(statement.Rhs, use.used)])\n\treturn field != nil && sameField(use.field, field)' '\tfield := scope.productFiles(statement.Lhs[slices.Index(statement.Rhs, use.used)])\n\treturn field != nil'
  mutant field-short $sites/walk_scope.go ./$sites/ TestTheInputsFieldsAreTheirTypesOwn '"Modules", "Unreached"}' '"Modules"}'
  mutant constant-twice $sites/walk_scope.go ./$sites/ $all 'if scope.group.definitions[name] > 1 {' 'if scope.group.definitions[name] > 99 {'
  mutant file-unnamed $sites/walk_scope_uses.go ./$sites/ $all '!scope.group.reachesInputs ||' 'scope.file.imports["build_cache"] != BuildCacheImport ||'
  mutant range-files $sites/walk_scope.go ./$sites/ $all '\t\t\t\t\tscope.givenFiles(typed, []ast.Expr{expression}, nil, place)\n' ''
  mutant range-file $sites/walk_scope.go ./$sites/ $all '\t\t\t\t\tscope.writtenElement(typed, expression, place)\n' ''
  mutant parentheses $sites/walk_scope_uses.go ./$sites/ $all 'field, isField := ast.Unparen(expression).(*ast.SelectorExpr)' 'field, isField := expression.(*ast.SelectorExpr)'
  mutant own-names $sites/walk_scope_lists.go ./$sites/ $all 'return !local && scope.group.definitions[name] == 0' 'return !local'
  mutant constraint $sites/walk_scope.go ./$sites/ $all '\t\tif scope.holdsInputs(field.Type) {\n\t\t\tscope.inputs = append(scope.inputs, walkInputs{written: field})\n\t\t}\n' ''
  mutant interface $sites/walk_scope.go ./$sites/ $all 'case *ast.InterfaceType:\n\t\treturn slices' 'case *ast.InterfaceType:\n\t\treturn typed == nil && slices'
  mutant shaped $sites/walk_scope.go ./$sites/ $all 'if scope.group.reachesInputs && shapedAsInputs(typed) {' 'if scope.group == nil && shapedAsInputs(typed) {'
  mutant dot-import $sites/walk_scope.go ./$sites/ $all '\t\t\tscope.inputs = append(scope.inputs, walkInputs{written: spec})' '\t\t\t_ = spec'
  mutant local-type $sites/walk_scope.go ./$sites/ $all 'if scope.declaration != nil || place != nil {' 'if scope.declaration == nil && place != nil {'
  mutant reach $sites/walk_group.go ./$sites/ TestBuildSiteFilesAreAProductsWhereverItsInputsReach '|| imported != nil && imported.ReachesInputs {' '|| imported != nil && imported.ReachesInputs && group == nil {'
  mutant arguments $sites/walk_scope.go ./$sites/ TestBuildSiteARunsArgumentsFromAFunctionAreUnreadOnceChanged 'if spreadList.named && spreadList.local {' 'if spreadList.named && !spreadList.local {'
  another=TestBuildSiteAnothersFilesAreNoProducts
  mutant declared-twice $sites/walk_scope_types.go ./$sites/ $another 'local.declarations != 1 ||' 'local.declarations == 0 ||'
  mutant shape-excused $sites/walk_scope_types.go ./$sites/ $another 'return !shapedAsInputs(structure) && slices' 'return slices'
  mutant imported-excused $sites/walk_scope_types.go ./$sites/ $another 'return !imported.ReachesInputs || imported.OwnFiles[typed.Sel.Name]' 'return true'
  ;;
digests) cp scaffold/digests_test.go.txt go/command/steward/product_recipes/zz_digests_test.go
  go test -count=1 -v -run '^TestScaffoldDigests$' ./go/command/steward/product_recipes/ > "$TMPDIR/digests.log" 2>&1; grep -oE '(DIGEST|GONE) .*|FAIL.*' "$TMPDIR/digests.log" ;;
list-mutants)
  sites=go/command/steward/unit_key/build_sites floors=go/command/steward/unit_key/build_floor
  written=TestBuildSiteAListWrittenOutOnceIsReadWhereItsNamed changing=TestBuildSiteAPackageListSomethingCanChangeIsUnread
  more=TestBuildSiteAFunctionThatDoesMoreThanReturnAListIsUnread meant=TestAReadingHoldsOnlyTheListsAnImportCanMean
  element=TestBuildSiteAListWithAnElementAssignedIsUnread built=TestBuildSiteAGoBuildsFilesAddNoneWhereTheyreNamed
  another=TestAListAnotherPackageReturnsIsHeldToTheKey inside=TestAProductInputInsideASubmoduleIsHeldByItsCommitOrItsContent
  mutant list-own $sites/walk_scope_lists.go ./$sites/ $written '\t\tlist := scope.group.functionList(name)\n' '\t\tlist := walkList{parameter: -1, why: "a function result"}\n'
  mutant list-imported $sites/walk.go ./$sites/ $written 'reading.Lists[function] = list' '_ = list'
  mutant list-concat $sites/walk_scope.go ./$sites/ $written 'name == "Concat"' 'name == "Joined"'
  mutant list-variable $sites/walk_scope.go ./$sites/ $written 'return scope.group.variableList(typed.Name)' 'return walkList{parameter: -1, why: "a package variable"}'
  mutant change-unasked $sites/walk_group_lists.go ./$sites/ $changing 'case group.changed[name] != "":' 'case group.changed[name] == "never":'
  mutant change-exported $sites/walk_group_lists.go ./$sites/ $changing 'case ast.IsExported(name):' 'case ast.IsExported(name) && group == nil:'
  mutant change-append $sites/walk_scope_lists.go ./$sites/ $changing 'return len(call.Args) > 1 && call.Ellipsis.IsValid() && call.Args[len(call.Args)-1] == argument' 'return len(call.Args) > 0'
  mutant more-last $sites/walk_group_lists.go ./$sites/ $more 'len(function.Body.List) != 1 {\n\t\treturn nil\n\t}\n\tstatement, isReturn := function.Body.List[0]' 'len(function.Body.List) == 0 {\n\t\treturn nil\n\t}\n\tstatement, isReturn := function.Body.List[len(function.Body.List)-1]'
  mutant more-parameter $sites/walk_group_lists.go ./$sites/ $more 'function.Type.Params.NumFields() != 0 || ' ''
  mutant more-twice $sites/walk_group_lists.go ./$sites/ $more 'if len(declarations) != 1 || group.definitions[name] != 1 {' 'if len(declarations) == 0 {'
  mutant more-element $sites/walk_group_lists.go ./$sites/ $more '\t\tif !fixedList(list) {\n\t\t\treturn unread' '\t\tif list.why != "" {\n\t\t\treturn unread'
  mutant meant-other $sites/walk.go ./$sites/ $meant 'if !definedElsewhere(groups, name, function) {' 'if len(groups) > 0 {'
  mutant element-local $sites/walk_scope.go ./$sites/ TestBuildSiteARunsArgumentsFromAFunctionAreUnreadOnceChanged '\t\t\tlocal.elementsWritten = true' '\t\t\tlocal.elementsWritten = false'
  mutant element-files $sites/walk_scope_lists.go ./$sites/ $element 'if element && scope.productFiles(typed) != nil {' 'if element && scope.productFiles(typed) != nil && place == nil && scope.declaration == nil {'
  mutant built-unread $sites/walk_scope_lists.go ./$sites/ $built 'importPath == BuildCacheImport && goInputs[name]' 'importPath == BuildCacheImport && goInputs[name+"s"]'
  mutant built-any $sites/walk_scope_lists.go ./$sites/ $built 'found = resolved && !own && importPath == BuildCacheImport && goInputs[name]' '_, _, _, _ = importPath, name, own, resolved\n\t\t\tfound = true'
  mutant another-unkept $sites/walk.go ./$floors/ $another 'reading.Lists[function] = list' '_ = list'
  mutant another-covered $floors/unit_judge.go ./$floors/ $another 'if unread := judgment.unreadTracked(named); unread != "" {' 'if unread := judgment.unreadTracked(named); unread == "never" {'
  mutant inside-submodule $floors/unit_judge.go ./$floors/ $inside '\t\t\tif !judgment.reads(named) {\n\t\t\t\treturn named\n\t\t\t}\n\t\t\treturn ""' '\t\t\treturn ""'
  ;;
mutants)
  mutant flow-program $flow/corpus_products_test.go ./$flow/ TestAFlowCorpusLoweringIsKeyedByItsProgram 'append(append(compiler_inputs.Lowering(), "dedication"), program...)' 'append(compiler_inputs.Lowering(), "dedication", program[0][:0]+"go.work")'
  mutant debug-program $native/source_lines_products_test.go ./$native/ TestADebugReviewProductIsKeyedByItsProgram '"go/command/adamic"), program...)' '"go/command/adamic"), program[:0]...)'
  mutant record-null $oracle/record_union_slots_test.go ./$oracle/ TestTheRecordUnionSlotsProductIsKeyedByItsPrograms '\t\t\t"go/tests/oracle/record_union_slots_test.go",\n\t\t\t"go/tests/oracle/testdata/records_union_null.a",\n' '\t\t\t"go/tests/oracle/record_union_slots_test.go",\n'
  mutant moves-recipe $oracle/moves_test.go ./$oracle/ TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem '[]string{moveObjectsPath, "go/tests/oracle/moves_test.go"})' '[]string{moveObjectsPath})'
  mutant lowering-code $oracle/product_code_test.go ./$oracle/ TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem '\t"go/tests/oracle/cache_test.go",\n' ''
  mutant graph-first-file $graph/graph.go ./$graph/ TestAProgramsFilesAreWhatItsImportsLeadTo 'index < len(files); index++' 'index < 1; index++'
  mutant graph-export $graph/graph.go ./$graph/ TestAProgramsFilesAreWhatItsImportsLeadTo 'case ast.KindImportDeclaration, ast.KindExportDeclaration:' 'case ast.KindImportDeclaration:'
  mutant cycle-imports $lower/cycles_equality_products_test.go ./$lower/ TestCycleEqualityProgramInputsTrackImportedModules '}, program...)' '}, program[:0]...)'
  digests=TestARecipesDigestMovesWithWhatItDeclaresAlone every=TestEveryProductRecipeNamesTheRunThatCoveredIt
  mutant parse-folders $oracle/program_region_parse_test.go ./$oracle/ TestAParseBinaryIsKeyedByWhatMakesItsSource '\tinputs := programParseSourceInputs(enabled)\n\tinputs.Name = fmt.Sprint("program-parse-", enabled, "-", sanitized)\n\tinputs.Files = append(inputs.Files, "go/tests/oracle/program_region_products_test.go")\n\treturn build_cache.HoldingProducts(root, inputs, programParseSourceInputs(enabled), archive)' '\tinputs := build_cache.Inputs{Files: []string{"go/compiler", "go/internal", "go/tests/oracle/program_region_products_test.go"}}\n\tinputs.Name = fmt.Sprint("program-parse-", enabled, "-", sanitized)\n\treturn build_cache.HoldingProducts(root, inputs, archive)'
  holds=TestAProgramRegionBinaryIsKeyedByTheCompilerOfItsArchive cache=go/compiler/build_cache
  mutant holding-key $cache/holding_products.go ./$cache/ TestAProductHoldingAnotherMovesWithIt '"product "+other.Name+" "+key)' '"product "+other.Name+" "+key[:0])'
  mutant moves-compiler $oracle/moves_test.go ./$oracle/ TestMoveDeterminismIsKeyedByTheCompilerItRuns 'HoldingProducts(root, inputs, adamic)' 'HoldingProducts(root, inputs, build_cache.Inputs{Name: adamic.Name})'
  mutant debug-command $native/source_lines_products_test.go ./$native/ TestTheDebugCommandDriverIsKeyedByTheTestBinariesItCopies 'HoldingProducts(root, inputs, driver, witness)' 'HoldingProducts(root, inputs, build_cache.Inputs{Name: driver.Name + witness.Name})'
  mutant host-archive $oracle/program_region_measure_test.go ./$oracle/ $holds '\t}, archive)' '\t}, build_cache.Inputs{Name: archive.Name})'
  mutant million-archive $oracle/program_region_million_measure_test.go ./$oracle/ $holds '\t}, archive)' '\t}, build_cache.Inputs{Name: archive.Name})'
  mutant parse-archive $oracle/program_region_parse_test.go ./$oracle/ $holds 'programParseSourceInputs(enabled), archive)' 'programParseSourceInputs(enabled), build_cache.Inputs{Name: archive.Name})'
  mutant corpus-unheld go/compiler/lower/program_region_census_test.go ./go/compiler/lower/ TestEachCensusHoldsTheKeyOfTheCorpusItReads '\t\tprogram_source.Inputs(test, "../../.."),\n\t)' '\t\tbuild_cache.Inputs{Name: program_source.Inputs(test, "../../..").Name},\n\t)'
  mutant witness-unheld $native/source_lines_products_test.go ./$native/ TestAProductTheWitnessCompilerMakesHoldsItsKey 'HoldingProducts(root, inputs, witness)' 'HoldingProducts(root, inputs, build_cache.Inputs{Name: witness.Name})'
  latent=go/progress/census/latent
  mutant overlay-package $latent/overlay_gate_test.go ./$latent/ TestTheLatentOverlayIsKeyedByThePackageItsSourcesImport '"./go/compiler/lower ./go/progress/census/module_format"' '"./go/compiler/lower"'
  mutant overlay-imports $latent/overlay_gate_test.go ./$latent/ TestTheOverlaysImportsAreInItsInputs '"./go/compiler/lower ./go/progress/census/module_format"' '"./go/compiler/lower"'
  parts='\t}, build_cache.Inputs{Name: adamic.Name, Files: adamic.Files, Flags: adamic.Flags, Toolchain: adamic.Toolchain})'
  mutant service-modules $native/wasm_service_test.go ./$native/ TestTheServiceHoldsTheKeyOfTheCompilerThatMakesIt '\t}, adamic)' "$parts"
  mutant agreement-modules $native/agreement_products/c.go ./$native/runtime_products/ TestTheAgreementCHoldsTheKeyOfTheCompilerThatLowersIt '\t}, adamic)' "$parts"
  mutant input-trees $oracle/counts_test.go ./$oracle/ TestTheInputTreesHoldEveryFolderAnInputFixtureReads '"reading", "reading_bytes", "walking"}' '"reading", "walking"}'
  mutant import-winner $graph/graph.go ./$inputs/ TestAFileThatWinsAnImportLaterMovesTheKey 'candidates = []string{strings.TrimSuffix(file, ".a") + ".d.a.ts", file + ".ts", file}' 'candidates = []string{file, file + ".ts"}'
  mutant recipe-lists $recipes/recipes.go ./$recipes/ $digests 'waiting = append(waiting, used)' ''
  mutant recipe-comments $recipes/recipes.go ./$recipes/ $digests 'source, nil, 0)' 'source, nil, scanner.ScanComments)'
  mutant recipe-names $recipes/recipes.go ./$recipes/ $digests '"Product", "HoldingProducts",\n\t"Handed", "Inputs",' '"HoldingProducts",\n\t"Handed",'
  mutant recipe-leanget $recipes/recipes.go ./$recipes/ TestEveryWayToAskForAProductMakesARecipe '"LeanGet", ' ''
  mutant recipe-unlisted $recipes/recipes.json ./$recipes/ $every '"function": "recordUnionSlotsInputs"' '"function": "recordUnionSlotsInput"'
  mutant recipe-edited $oracle/record_union_slots_test.go ./$recipes/ $every '\t\t\t"go/tests/oracle/record_union_slots_test.go",\n\t\t\t"go/tests/oracle/testdata/records_union_null.a",\n' '\t\t\t"go/tests/oracle/record_union_slots_test.go",\n'
  mutant edit-unwritten $inputs/check.go ./$inputs/ TestCheckKeyMovesWithTellsAnUndeclaredFile 'write(file, "edited")' 'write(file, file)' ;;
tests)
  source go/setup/sandboxed-job.sh || exit 1
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
  sandboxed_typescript_source || exit 1; sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  packages="./$flow ./$native ./$oracle ./$inputs ./$graph ./go/internal/acheck ./go/tests/typescript/fixtures ./go/compiler/lower ./go/command/steward/unit_key/build_floor ./go/internal/compiler_census ./go/internal/reads_lines ./go/command/steward/product_recipes ./go/command/steward/unit_key/build_sites ./go/compiler/build_cache ./go/progress/census/latent ./go/compiler/native/runtime_products ./go/command/steward/unit_key ./go/compiler/load ./go/compiler/native/agreement_products ./go/tests/oracle/count_products ./go/internal/worker/wasm ./go/internal/worker ./go/compiler/bridge/typescript_go"
  sandboxed_products $packages > "$TMPDIR/products.log" 2>&1 || { echo "FAIL the products didn't settle"; tail -40 "$TMPDIR/products.log"; failed=1; }
  go test -json -count=1 -timeout 0 $packages > "$TMPDIR/suite.json" 2> "$TMPDIR/suite.err"; code=$?; echo "suite exit $code"; [ "$code" = 0 ] || failed=1
  python3 -I scaffold/failed.py.txt "$TMPDIR/suite.json" || failed=1 ;;
moved)
  source go/setup/sandboxed-job.sh || exit 1
  export ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 ADAMIC_GATE_COHERE=1 ADAMIC_ORACLE_WASMTIME=1 GOFLAGS="-buildvcs=false -trimpath"
  sandboxed_typescript_source || exit 1; sandboxed_npm adamic/language/api adamic/language/typescript || exit 1
  packages=; for directory in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...); do packages="$packages ./${directory#"$PWD"/}"; done
  packages="${packages/ .\/go\/command\/steward\/product_recipes/}" # it holds no product test, and main has no such package
  git apply -R scaffold/claims.patch && git add -A go && commit "main's recipes" || { echo FAIL base; exit 1; }
  settle() { ADAMIC_BUILD_LOG="$TMPDIR/build-$1.log" sandboxed_products $packages > "$TMPDIR/products-$1.log" 2>&1 || { echo "FAIL $1 didn't settle"; tail -30 "$TMPDIR/products-$1.log"; failed=1; }; tail -1 "$TMPDIR/products-$1.log"; }
  settle base
  git apply scaffold/claims.patch && git add -A go && commit "this change"
  # What moves by the recipes alone, main's go/compiler and go/internal test edits aside, is told by each product's declared files.
  settle head
  head -3 "$TMPDIR/build-base.log"; python3 -I scaffold/moved.py.txt "$TMPDIR/build-base.log" "$TMPDIR/build-head.log" || failed=1 ;;
floors)
  floor; echo "=== on main"; git apply -R scaffold/change.patch && git add -A go && commit "main" && floor; failed=0 ;;
cohere) cohere_zero ;;
*) echo "no mode $mode"; exit 2 ;;
esac
ending
