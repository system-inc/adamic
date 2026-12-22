package lower

import (
	"context"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	checkerapi "github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/fresh"
)

func ownershipAgreement(test *testing.T, path string) {
	test.Helper()
	checked, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	old, oldError := LowerWithOptions(context.Background(), checked, Options{})
	checked, loadError = load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, newError := LowerWithOptions(context.Background(), checked, Options{OwnershipQuery: true})
	if (oldError == nil) != (newError == nil) {
		test.Fatalf("move/query disagreement: old=%v query=%v", oldError, newError)
	}
	if oldError != nil && oldError.Error() != newError.Error() {
		test.Fatalf("refusal changed: %v vs %v", oldError, newError)
	}
	if oldError == nil {
		for _, answer := range fresh.OwnershipTransfers(old) {
			if answer.Answer.Verdict != fresh.Proven {
				test.Fatalf("admitted move not Proven: %+v", answer)
			}
		}
	}
}

func TestOwnershipQuerySiteDemand(test *testing.T) {
	test.Parallel()
	path := "../../tests/oracle/testdata/ownership-query/flat.a"
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	entry := loaded.Files()[0]
	checker, release := loaded.Checker(context.Background(), entry)
	defer release()
	lowering := &lowering{program: loaded, checker: checker}
	var call *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression &&
			ast.IsIdentifier(node.AsCallExpression().Expression) &&
			node.AsCallExpression().Expression.Text() == "parallelMap" {
			call = node
			return false
		}
		return node.ForEachChild(visit)
	}
	entry.AsNode().ForEachChild(visit)
	if call == nil {
		test.Fatal("missing parallel site")
	}
	if !lowering.parallelMoves(call) || len(lowering.parallelMoveDemand) != 1 {
		test.Fatal("site demand not recorded")
	}
	lowering.checker = nil
	if !lowering.parallelMoves(call) {
		test.Fatal("cached demand changed")
	}
	lowering.checker = checker
	actual := checker.GetTypeAtLocation(call.AsCallExpression().Arguments.Nodes[0])
	lowering.typeMapper = newTypeMapper([]*checkerapi.Type{actual}, []*checkerapi.Type{actual})
	if !lowering.parallelMoves(call) || len(lowering.parallelMoveDemand) != 2 {
		test.Fatal("instantiations shared demand")
	}
}

func TestOwnershipQueryValidation(test *testing.T) {
	test.Parallel()
	loaded, loadError := load.Load([]string{"../../tests/oracle/testdata/ownership-query/flat.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerWithOptionsError := LowerWithOptions(context.Background(), loaded, Options{OwnershipQuery: true})
	if lowerWithOptionsError != nil {
		test.Fatal(lowerWithOptionsError)
	}
	answers := fresh.QueryOwnershipTransfers(program)
	if len(answers) != 1 || answers[0].Site < 1 || answers[0].At == nil || answers[0].Answer.Verdict != fresh.Proven {
		test.Fatalf("validation was not exercised: %+v", answers)
	}
	snapshot := answers[0].Answer.Snapshot
	snapshot.Roots = append(snapshot.Roots, fresh.OwnershipRoot{Name: "second owner", Object: snapshot.Roots[0].Object})
	if fresh.QueryOwnership(snapshot, snapshot.Roots[0].Name).Verdict != fresh.Refused {
		test.Fatal("second surviving owner accepted")
	}
}

func BenchmarkOwnershipQueryLowering(benchmark *testing.B) {
	path := os.Getenv("ADAMIC_OWNERSHIP_BENCH_SOURCE")
	if path == "" {
		benchmark.Fatal("set ADAMIC_OWNERSHIP_BENCH_SOURCE")
	}
	for _, enabled := range []bool{false, true} {
		name := "off"
		if enabled {
			name = "on"
		}
		benchmark.Run(name, func(benchmark *testing.B) {
			for index := 0; index < benchmark.N; index++ {
				benchmark.StopTimer()
				checked, loadError := load.Load([]string{path})
				if loadError != nil {
					benchmark.Fatal(loadError)
				}
				checked.EnableTsGo()
				benchmark.StartTimer()
				program, lowerWithOptionsError := LowerWithOptions(
					context.Background(),
					checked,
					Options{OwnershipQuery: enabled},
				)
				if lowerWithOptionsError != nil {
					benchmark.Fatal(lowerWithOptionsError)
				}
				benchmark.StopTimer()
				benchmark.Logf("functions=%d locals=%d", len(program.Functions), len(program.Locals))
			}
		})
	}
}

// Fixtures each own a bounded unit; no admission shortcut is enabled in production.
func TestOwnershipAgreementConcurrencyAcceptedFresh(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/fresh.a")
}
func TestOwnershipAgreementConcurrencyAcceptedGlobalCapture(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/global_capture.a")
}
func TestOwnershipAgreementConcurrencyAcceptedGraphRegionsPerTask(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/graph_regions_per_task.a")
}
func TestOwnershipAgreementConcurrencyAcceptedIdentity(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/identity.a")
}
func TestOwnershipAgreementConcurrencyAcceptedLarge(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/large.a")
}
func TestOwnershipAgreementConcurrencyAcceptedMapCapture(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/map_capture.a")
}
func TestOwnershipAgreementConcurrencyAcceptedNested(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/nested.a")
}
func TestOwnershipAgreementConcurrencyAcceptedNumbers(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/numbers.a")
}
func TestOwnershipAgreementConcurrencyAcceptedReadonlyForms(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/readonly_forms.a")
}
func TestOwnershipAgreementConcurrencyAcceptedReadonlyFunction(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/readonly_function.a")
}
func TestOwnershipAgreementConcurrencyAcceptedRecords(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/records.a")
}
func TestOwnershipAgreementConcurrencyAcceptedRecursiveTree(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/recursive_tree.a")
}
func TestOwnershipAgreementConcurrencyAcceptedStrings(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/strings.a")
}
func TestOwnershipAgreementConcurrencyAcceptedThrowMiddle(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/accepted/throw_middle.a")
}
func TestOwnershipAgreementConcurrencyRefusedAsync(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/async.a")
}
func TestOwnershipAgreementConcurrencyRefusedAwait(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/await.a")
}
func TestOwnershipAgreementConcurrencyRefusedCaptureWrite(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/capture_write.a")
}
func TestOwnershipAgreementConcurrencyRefusedCapturedLet(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/captured_let.a")
}
func TestOwnershipAgreementConcurrencyRefusedClassMutable(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/class_mutable.a")
}
func TestOwnershipAgreementConcurrencyRefusedConsole(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/console.a")
}
func TestOwnershipAgreementConcurrencyRefusedDate(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/date.a")
}
func TestOwnershipAgreementConcurrencyRefusedDirectory(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/directory.a")
}
func TestOwnershipAgreementConcurrencyRefusedDispatch(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/dispatch.a")
}
func TestOwnershipAgreementConcurrencyRefusedFileRead(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/file_read.a")
}
func TestOwnershipAgreementConcurrencyRefusedFileWrite(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/file_write.a")
}
func TestOwnershipAgreementConcurrencyRefusedFreshAlias(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/fresh_alias.a")
}
func TestOwnershipAgreementConcurrencyRefusedGlobalWrite(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/global_write.a")
}
func TestOwnershipAgreementConcurrencyRefusedGraphRegion(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/graph_region.a")
}
func TestOwnershipAgreementConcurrencyRefusedHiddenSubclass(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/hidden_subclass.a")
}
func TestOwnershipAgreementConcurrencyRefusedItemWrite(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/item_write.a")
}
func TestOwnershipAgreementConcurrencyRefusedMapField(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/map_field.a")
}
func TestOwnershipAgreementConcurrencyRefusedMappedMap(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/mapped_map.a")
}
func TestOwnershipAgreementConcurrencyRefusedMutableArray(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/mutable_array.a")
}
func TestOwnershipAgreementConcurrencyRefusedMutableField(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/mutable_field.a")
}
func TestOwnershipAgreementConcurrencyRefusedMutableSet(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/mutable_set.a")
}
func TestOwnershipAgreementConcurrencyRefusedNestedArray(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/nested_array.a")
}
func TestOwnershipAgreementConcurrencyRefusedProcess(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/process.a")
}
func TestOwnershipAgreementConcurrencyRefusedRandom(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/random.a")
}
func TestOwnershipAgreementConcurrencyRefusedReassignedParameter(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/reassigned_parameter.a")
}
func TestOwnershipAgreementConcurrencyRefusedUnionMutable(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/union_mutable.a")
}
func TestOwnershipAgreementConcurrencyRefusedUnknownCall(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/unknown_call.a")
}
func TestOwnershipAgreementConcurrencyRefusedUnknownType(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/unknown_type.a")
}
func TestOwnershipAgreementConcurrencyRefusedWeak(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/concurrency/refused/weak.a")
}
func TestOwnershipAgreementMovesAcceptedCleanup(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/accepted/cleanup.a")
}

func TestOwnershipAgreementMovesRefusedAfter(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/after.a")
}
func TestOwnershipAgreementMovesRefusedAlias(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/alias.a")
}
func TestOwnershipAgreementMovesRefusedArrayCapture(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/array_capture.a")
}
func TestOwnershipAgreementMovesRefusedArrayOwner(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/array_owner.a")
}
func TestOwnershipAgreementMovesRefusedAsync(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/async.a")
}
func TestOwnershipAgreementMovesRefusedBareReturn(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/bare_return.a")
}
func TestOwnershipAgreementMovesRefusedCallbackClosure(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/callback_closure.a")
}
func TestOwnershipAgreementMovesRefusedCapture(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/capture.a")
}
func TestOwnershipAgreementMovesRefusedClosure(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/closure.a")
}
func TestOwnershipAgreementMovesRefusedCrossBlock(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/cross_block.a")
}
func TestOwnershipAgreementMovesRefusedDefaultParameter(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/default_parameter.a")
}
func TestOwnershipAgreementMovesRefusedEscape(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/escape.a")
}
func TestOwnershipAgreementMovesRefusedExpressionWork(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/expression_work.a")
}
func TestOwnershipAgreementMovesRefusedFieldStore(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/field_store.a")
}
func TestOwnershipAgreementMovesRefusedGlobal(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/global.a")
}
func TestOwnershipAgreementMovesRefusedHelper(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/helper.a")
}
func TestOwnershipAgreementMovesRefusedItemDestructure(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/item_destructure.a")
}
func TestOwnershipAgreementMovesRefusedLetOwner(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/let_owner.a")
}
func TestOwnershipAgreementMovesRefusedMainBlock(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/main_block.a")
}
func TestOwnershipAgreementMovesRefusedNested(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/nested.a")
}
func TestOwnershipAgreementMovesRefusedNestedArrays(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/nested_arrays.a")
}
func TestOwnershipAgreementMovesRefusedNestedCall(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/nested_call.a")
}
func TestOwnershipAgreementMovesRefusedNestedMap(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/nested_map.a")
}
func TestOwnershipAgreementMovesRefusedNestedRace(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/nested_race.a")
}
func TestOwnershipAgreementMovesRefusedOverlap(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/overlap.a")
}
func TestOwnershipAgreementMovesRefusedRaceAlias(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/race_alias.a")
}
func TestOwnershipAgreementMovesRefusedRebind(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/rebind.a")
}
func TestOwnershipAgreementMovesRefusedResult(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/result.a")
}
func TestOwnershipAgreementMovesRefusedSpread(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/spread.a")
}
func TestOwnershipAgreementMovesRefusedUnknown(test *testing.T) {
	test.Parallel()
	ownershipAgreement(test, "../../tests/oracle/testdata/moves/refused/unknown.a")
}

func ownershipObjectsAgreementProduct(test *testing.T) string {
	test.Helper()
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	inputs := build_cache.Inputs{Name: "ownership-query-objects-agreement", Files: append(
		compiler_inputs.Lowering(),
		"go/compiler/lower/ownership_query_test.go",
		"go/tests/oracle/testdata/moves/accepted/objects.a",
	),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()), Toolchain: []string{runtime.Version()}}
	return build_cache.Product(test, inputs, func(directory string) error {
		ownershipAgreement(test, "../../tests/oracle/testdata/moves/accepted/objects.a")
		return os.WriteFile(
			filepath.Join(directory, "agreement"),
			[]byte("admission and extracted query agree\n"),
			0o600,
		)
	})
}
func TestProduct_OwnershipObjectsAgreement(test *testing.T) {
	test.Parallel()
	ownershipObjectsAgreementProduct(test)
}
func TestOwnershipObjectsAgreementRecorded(test *testing.T) {
	test.Parallel()
	directory := ownershipObjectsAgreementProduct(test)
	data, readError := os.ReadFile(filepath.Join(directory, "agreement"))
	if readError != nil || string(data) != "admission and extracted query agree\n" {
		test.Fatalf("agreement evidence: %v %q", readError, data)
	}
}

func TestOwnershipQueryDemandDoesNotCrossSites(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "sites.a")
	source := "import { parallelMap } from 'adamic'; const objects = [{value: 1}]; const numbers = [1]; parallelMap(objects, item => item); parallelMap(numbers, item => item);"
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	entry := loaded.Files()[0]
	checker, release := loaded.Checker(context.Background(), entry)
	defer release()
	lowering := &lowering{program: loaded, checker: checker}
	var calls []*ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression &&
			ast.IsIdentifier(node.AsCallExpression().Expression) &&
			node.AsCallExpression().Expression.Text() == "parallelMap" {
			calls = append(calls, node)
		}
		return node.ForEachChild(visit)
	}
	entry.AsNode().ForEachChild(visit)
	if len(calls) != 2 {
		test.Fatalf("calls: %d", len(calls))
	}
	if !lowering.parallelMoves(calls[0]) || lowering.parallelMoves(calls[1]) || len(lowering.parallelMoveDemand) != 2 {
		test.Fatal("different sites shared their demand answer")
	}
	lowering.checker = nil
	if !lowering.parallelMoves(calls[0]) || lowering.parallelMoves(calls[1]) {
		test.Fatal("cached site answers changed")
	}
}
