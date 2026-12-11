package oracle

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"path/filepath"
	"strings"
	"testing"
)

var graphOracleFixtures = []string{
	"go/tests/oracle/testdata/canonical_graph.a",
	"go/tests/oracle/testdata/canonical_graph_counted.a",
	"go/tests/oracle/testdata/concurrency/accepted/graph_regions_per_task.a",
	"go/tests/oracle/testdata/graph_regions/classification_conditional.a",
	"go/tests/oracle/testdata/graph_regions/classification_mixed.a",
	"go/tests/oracle/testdata/graph_regions/classification_override.a",
	"go/tests/oracle/testdata/graph_regions/classification_return.a",
	"go/tests/oracle/testdata/graph_regions/flow_group_by.a",
	"go/tests/oracle/testdata/graph_regions/flow_record_values.a",
	"go/tests/oracle/testdata/graph_regions/flow_to_reversed.a",
	"go/tests/oracle/testdata/graph_regions/flow_to_sorted.a",
	"go/tests/oracle/testdata/graph_regions/flow_unknown_argument.a",
	"go/tests/oracle/testdata/graph_regions/flow_unknown_map.a",
	"go/tests/oracle/testdata/graph_regions/flow_unknown_reduce.a",
	"go/tests/oracle/testdata/graph_regions/flow_unknown_result.a",
	"go/tests/oracle/testdata/graph_regions/flow_unknown_scalar_arguments.a",
	"go/tests/oracle/testdata/graph_regions/logical_assignment_element.a",
	"go/tests/oracle/testdata/graph_regions/logical_assignment_nullish.a",
	"go/tests/oracle/testdata/graph_regions/logical_assignment_property.a",
	"go/tests/oracle/testdata/graph_regions_accessor.a",
	"go/tests/oracle/testdata/graph_regions_anchor.a",
	"go/tests/oracle/testdata/graph_regions_cache.a",
	"go/tests/oracle/testdata/graph_regions_closure.a",
	"go/tests/oracle/testdata/graph_regions_counted_container.a",
	"go/tests/oracle/testdata/graph_regions_coverage_arrays.a",
	"go/tests/oracle/testdata/graph_regions_coverage_boundary.a",
	"go/tests/oracle/testdata/graph_regions_coverage_closure_loop.a",
	"go/tests/oracle/testdata/graph_regions_coverage_iterator.a",
	"go/tests/oracle/testdata/graph_regions_coverage_maps.a",
	"go/tests/oracle/testdata/graph_regions_coverage_merge.a",
	"go/tests/oracle/testdata/graph_regions_coverage_payload_loop.a",
	"go/tests/oracle/testdata/graph_regions_coverage_readonly.a",
	"go/tests/oracle/testdata/graph_regions_coverage_spread.a",
	"go/tests/oracle/testdata/graph_regions_coverage_throw.a",
	"go/tests/oracle/testdata/graph_regions_entries.a",
	"go/tests/oracle/testdata/graph_regions_escape.a",
	"go/tests/oracle/testdata/graph_regions_flow.a",
	"go/tests/oracle/testdata/graph_regions_generic_capture.a",
	"go/tests/oracle/testdata/graph_regions_list.a",
	"go/tests/oracle/testdata/graph_regions_literal_method.a",
	"go/tests/oracle/testdata/graph_regions_literals.a",
	"go/tests/oracle/testdata/graph_regions_nested_disjoint.a",
	"go/tests/oracle/testdata/graph_regions_nested_self.a",
	"go/tests/oracle/testdata/graph_regions_parse.a",
	"go/tests/oracle/testdata/graph_regions_regression_01.a",
	"go/tests/oracle/testdata/graph_regions_regression_02.a",
	"go/tests/oracle/testdata/graph_regions_regression_03.a",
	"go/tests/oracle/testdata/graph_regions_regression_04.a",
	"go/tests/oracle/testdata/graph_regions_regression_05.a",
	"go/tests/oracle/testdata/graph_regions_regression_06.a",
	"go/tests/oracle/testdata/graph_regions_regression_07.a",
	"go/tests/oracle/testdata/graph_regions_regression_08.a",
	"go/tests/oracle/testdata/graph_regions_regression_09.a",
	"go/tests/oracle/testdata/graph_regions_regression_10.a",
	"go/tests/oracle/testdata/graph_regions_regression_11.a",
	"go/tests/oracle/testdata/graph_regions_regression_12.a",
	"go/tests/oracle/testdata/graph_regions_regression_13.a",
	"go/tests/oracle/testdata/graph_regions_regression_14.a",
	"go/tests/oracle/testdata/graph_regions_regression_15.a",
	"go/tests/oracle/testdata/graph_regions_static.a",
	"go/tests/oracle/testdata/graph_regions_static_interface.a",
	"go/tests/oracle/testdata/graph_regions_static_parent.a",
	"go/tests/oracle/testdata/graph_regions_static_private.a",
	"go/tests/oracle/testdata/graph_regions_structural_literal.a",
	"go/tests/oracle/testdata/graph_regions_symbols.a",
	"go/tests/oracle/testdata/graph_regions_throw.a",
	"go/tests/oracle/testdata/graph_regions_weak_mixed.a",
	"go/tests/oracle/testdata/weak_region_review.a",
}

func init() {
	for _, path := range graphOracleFixtures {
		if path == "go/tests/oracle/testdata/concurrency/accepted/graph_regions_per_task.a" {
			continue
		}
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}

// One complete witness per test keeps both sanitizer and counted work bounded.
func graphOracleWitness(test *testing.T, path string) {
	test.Helper()
	graphOracleWitnessWithLayout(test, path, false)
}

func graphOracleWitnessWithLayout(test *testing.T, path string, million bool) {
	test.Helper()
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, absolute)
	if truth.exitCode != 0 {
		test.Fatalf("Node: %d %s", truth.exitCode, truth.stderr)
	}
	program, loweredError := lowered(test, absolute)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	actual, binary := natively(test, program)
	if difference := disagreement(truth, actual); difference != "" {
		test.Fatal(difference)
	}
	if difference := disagreement(truth, onJavaScriptBackend(test, program)); difference != "" {
		test.Fatal(difference)
	}
	if report := leaks(test, program, binary); report != "" {
		test.Fatal(report)
	}
	code := native.C(program)
	countedBinary := filepath.Join(test.TempDir(), "counted")
	if buildError := native.Build(code, countedBinary, native_runtime.Options{Count: true}); buildError != nil {
		test.Fatal(buildError)
	}
	name, arguments := pinnedStack(countedBinary)
	var countedResult run
	if emitsParallelMap(code) {
		countedResult = executeParallel(test, "1", false, name, arguments...)
	} else {
		countedResult = execute(test, name, arguments...)
	}
	if countedResult.exitCode != truth.exitCode || string(countedResult.stdout) != string(truth.stdout) {
		test.Fatalf(
			"counted disagrees with Node: %d %s %s",
			countedResult.exitCode,
			countedResult.stdout,
			countedResult.stderr,
		)
	}
	if report := leak_check.Unbalanced(leakRun(countedResult)); report != "" {
		test.Fatal(report)
	}
	graphOracleCounts(test, path)
	graphMeasureFixture(test, path, million)
}

func graphOracleCounts(test *testing.T, path string) {
	test.Helper()
	_, measure := counted(test, path, false, nil, false, false)
	row := measure()
	if *updateCounts {
		measuredCounts.Store(path, row)
	} else {
		rows, recordedCountsError := recordedCounts()
		if recordedCountsError != nil {
			test.Fatal(recordedCountsError)
		}
		if row != rows[path] {
			test.Fatalf("counts changed: got %s; recorded %s", row, rows[path])
		}
	}
	test.Log(row)
}

func TestGraphOracleCanonicalGraph(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/canonical_graph.a")
}

func TestGraphOracleCanonicalGraphCounted(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/canonical_graph_counted.a")
}

func TestGraphOracleGraphRegionsPerTask(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/concurrency/accepted/graph_regions_per_task.a")
}

func TestGraphOracleGraphRegionsClassificationConditional(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/classification_conditional.a")
}

func TestGraphOracleGraphRegionsClassificationMixed(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/classification_mixed.a")
}

func TestGraphOracleGraphRegionsClassificationOverride(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/classification_override.a")
}

func TestGraphOracleGraphRegionsClassificationReturn(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/classification_return.a")
}

// The four allocations graphFlows' follow didn't reach at main, which leaked in the counted build
// (Memory's rows 5, 10 and 11 on #djwd1t2): each frees everything now and prints what Node prints.
func TestGraphOracleGraphRegionsFlowGroupBy(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_group_by.a")
}

// A record's entries over elements a cycle could run through stops in a graph program: the plan adopts
// each [key, value] pair only through the entries array, so a pair read out and stored alone, the array
// dropped, stays counted and leaks, measured freeing 7 of 16 (Memory's e3 on #y7wexf5). Both shapes stop
// at the call until #dps0kp6 plans pairs by their tuple type; a record's values still lowers.
//
// Mutant: drop the graphUnplanned check from graphAdoptionBoundary, and both lower, and the pair alone
// leaks by the counted build.
func TestGraphOracleGraphRegionsRecordEntriesStop(test *testing.T) {
	test.Parallel()
	for _, path := range []string{
		"go/tests/oracle/testdata/graph_regions/flow_record_entries.a",
		"go/tests/oracle/testdata/graph_regions/record_entries_pair_alone.a",
	} {
		test.Run(filepath.Base(path), func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, absolute)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) ||
				!strings.Contains(notYet.What, "a record's entries in a graph program") {
				test.Fatalf("got %v, want a record's entries stopped in a graph program", loweredError)
			}
		})
	}
}

func TestGraphOracleGraphRegionsFlowRecordValues(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_record_values.a")
}

func TestGraphOracleGraphRegionsFlowToReversed(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_to_reversed.a")
}

func TestGraphOracleGraphRegionsFlowToSorted(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_to_sorted.a")
}

// What's passed to and returned from a function value whose targets are Unknown (Memory's probes on
// #41vb71c): f3, an argument the callee stores, leaked at main (frees 5 of 14) and is demanded at the
// call now; f1, f2 and f4, results planned at their Returns, freed everything already.
func TestGraphOracleGraphRegionsFlowUnknownArgument(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_unknown_argument.a")
}

func TestGraphOracleGraphRegionsFlowUnknownMap(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_unknown_map.a")
}

func TestGraphOracleGraphRegionsFlowUnknownReduce(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_unknown_reduce.a")
}

func TestGraphOracleGraphRegionsFlowUnknownResult(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_unknown_result.a")
}

// What a function value whose targets are Unknown is handed is demanded only when its type can reach a
// graph type (#x490w4a): a fresh { depth, flags } and a fresh number array passed to an interface method
// through a parameter are left counted, as Performance's tsc-shaped loop wants, and everything is freed.
// go/compiler/lower's TestGraphFlowScalarArgumentsUnplanned holds their plan.
func TestGraphOracleGraphRegionsFlowUnknownScalarArguments(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/flow_unknown_scalar_arguments.a")
}

// A logical assignment into a graph member's field or element is held and dropped through the graph, as
// = is (#89tq0ef). Each was a crash or a leak on main; each is held to Node, sanitized, leaking nothing,
// and freeing everything by the counted build.
func TestGraphOracleGraphRegionsLogicalAssignmentProperty(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/logical_assignment_property.a")
}

func TestGraphOracleGraphRegionsLogicalAssignmentNullish(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/logical_assignment_nullish.a")
}

func TestGraphOracleGraphRegionsLogicalAssignmentElement(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions/logical_assignment_element.a")
}

func TestGraphOracleGraphRegionsAccessor(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_accessor.a")
}

func TestGraphOracleGraphRegionsAnchor(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_anchor.a")
}

func TestGraphOracleGraphRegionsCache(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_cache.a")
}

func TestGraphOracleGraphRegionsClosure(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_closure.a")
}

func TestGraphOracleGraphRegionsCountedContainer(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_counted_container.a")
}

func TestGraphOracleGraphRegionsCoverageArrays(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_arrays.a")
}

func TestGraphOracleGraphRegionsCoverageBoundary(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_boundary.a")
}

func TestGraphOracleGraphRegionsCoverageClosureLoop(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_closure_loop.a")
}

func TestGraphOracleGraphRegionsCoverageIterator(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_iterator.a")
}

func TestGraphOracleGraphRegionsCoverageMaps(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_maps.a")
}

func TestGraphOracleGraphRegionsCoverageMerge(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_merge.a")
}

func TestGraphOracleGraphRegionsCoveragePayloadLoop(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_payload_loop.a")
}

func TestGraphOracleGraphRegionsCoverageReadonly(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_readonly.a")
}

func TestGraphOracleGraphRegionsCoverageSpread(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_spread.a")
}

func TestGraphOracleGraphRegionsCoverageThrow(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_coverage_throw.a")
}

func TestGraphOracleGraphRegionsEntries(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_entries.a")
}

func TestGraphOracleGraphRegionsEscape(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_escape.a")
}

func TestGraphOracleGraphRegionsFlow(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_flow.a")
}

func TestGraphOracleGraphRegionsGenericCapture(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_generic_capture.a")
}

func TestGraphOracleGraphRegionsList(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_list.a")
}

func TestGraphOracleGraphRegionsLiteralMethod(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_literal_method.a")
}

func TestGraphOracleGraphRegionsLiterals(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_literals.a")
}

func TestGraphOracleGraphRegionsNestedDisjoint(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_nested_disjoint.a")
}

func TestGraphOracleGraphRegionsNestedSelf(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_nested_self.a")
}

func TestGraphOracleGraphRegionsParse(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_parse.a")
}

func TestGraphOracleGraphRegionsRegression01(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_01.a")
}

func TestGraphOracleGraphRegionsRegression02(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_02.a")
}

func TestGraphOracleGraphRegionsRegression03(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_03.a")
}

func TestGraphOracleGraphRegionsRegression04(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_04.a")
}

func TestGraphOracleGraphRegionsRegression05(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_05.a")
}

func TestGraphOracleGraphRegionsRegression06(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_06.a")
}

func TestGraphOracleGraphRegionsRegression07(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_07.a")
}

func TestGraphOracleGraphRegionsRegression08(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_08.a")
}

func TestGraphOracleGraphRegionsRegression09(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_09.a")
}

func TestGraphOracleGraphRegionsRegression10(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_10.a")
}

func TestGraphOracleGraphRegionsRegression11(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_11.a")
}

func TestGraphOracleGraphRegionsRegression12(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_12.a")
}

func TestGraphOracleGraphRegionsRegression13(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_13.a")
}

func TestGraphOracleGraphRegionsRegression14(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_14.a")
}

func TestGraphOracleGraphRegionsRegression15(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_regression_15.a")
}

func TestGraphOracleGraphRegionsStatic(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_static.a")
}

func TestGraphOracleGraphRegionsStaticInterface(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_static_interface.a")
}

func TestGraphOracleGraphRegionsStaticParent(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_static_parent.a")
}

func TestGraphOracleGraphRegionsStaticPrivate(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_static_private.a")
}

func TestGraphOracleGraphRegionsStructuralLiteral(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_structural_literal.a")
}

func TestGraphOracleGraphRegionsSymbols(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_symbols.a")
}

func TestGraphOracleGraphRegionsThrow(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_throw.a")
}

func TestGraphOracleGraphRegionsWeakMixed(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/graph_regions_weak_mixed.a")
}

func TestGraphOracleWeakRegionReview(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/weak_region_review.a")
}
