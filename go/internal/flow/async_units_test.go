package flow

import (
	"path/filepath"
	"strings"
	"testing"
)

// Async unit 2 exposes these existing fixtures to all four ordinary flow checks.
// Each program has its own bounded top-level unit instead of growing the remainder.
var asyncFlowUnits = []struct {
	path string
	test func(*testing.T)
}{
	{"../../tests/oracle/testdata/async_catch_return.a", TestFlowAsyncCatchReturn},
	{"../../tests/oracle/testdata/async_catches.a", TestFlowAsyncCatches},
	{"../../tests/oracle/testdata/async_closures.a", TestFlowAsyncClosures},
	{"../../tests/oracle/testdata/async_conditions.a", TestFlowAsyncConditions},
	{"../../tests/oracle/testdata/async_control.a", TestFlowAsyncControl},
	{"../../tests/oracle/testdata/async_escaped_capture.a", TestFlowAsyncEscapedCapture},
	{"../../tests/oracle/testdata/async_frame_capture_safe.a", TestFlowAsyncFrameCaptureSafe},
	{"../../tests/oracle/testdata/async_fresh_holder.a", TestFlowAsyncFreshHolder},
	{"../../tests/oracle/testdata/async_live_values.a", TestFlowAsyncLiveValues},
	{"../../tests/oracle/testdata/async_methods.a", TestFlowAsyncMethods},
	{"../../tests/oracle/testdata/async_mutation.a", TestFlowAsyncMutation},
	{"../../tests/oracle/testdata/async_operand_order.a", TestFlowAsyncOperandOrder},
	{"../../tests/oracle/testdata/async_promise_expression.a", TestFlowAsyncPromiseExpression},
	{"../../tests/oracle/testdata/async_receiver.a", TestFlowAsyncReceiver},
	{"../../tests/oracle/testdata/async_snapshots.a", TestFlowAsyncSnapshots},
	{"../../tests/oracle/testdata/async_void_value.a", TestFlowAsyncVoidValue},
	{"../../tests/oracle/testdata/async_coverage_discard.a", TestFlowAsyncCoverageDiscard},
	{"../../tests/oracle/testdata/async_coverage_parameters.a", TestFlowAsyncCoverageParameters},
	{"../../tests/oracle/testdata/async_coverage_reject_eager.a", TestFlowAsyncCoverageRejectEager},
	{"../../tests/oracle/testdata/async_coverage_reject_empty.a", TestFlowAsyncCoverageRejectEmpty},
	{"../../tests/oracle/testdata/async_coverage_reject_nested.a", TestFlowAsyncCoverageRejectNested},
	{"../../tests/oracle/testdata/async_coverage_typeof.a", TestFlowAsyncCoverageTypeof},
	{"../../tests/oracle/testdata/async_coverage_unions.a", TestFlowAsyncCoverageUnions},
	{"../../tests/oracle/testdata/async_coverage_values.a", TestFlowAsyncCoverageValues},
	{"../../tests/oracle/testdata/async_nested.a", TestFlowAsyncNested},
	{"../../tests/oracle/testdata/async_plain.a", TestFlowAsyncPlain},
	{"../../tests/oracle/testdata/async_three.a", TestFlowAsyncThree},
	{"../../tests/oracle/testdata/async_throw.a", TestFlowAsyncThrow},
	{"../../tests/oracle/testdata/async_typeof.a", TestFlowAsyncTypeof},
}

func TestFlowAsyncCoverageDiscard(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_discard.a")
}

func TestFlowAsyncCoverageParameters(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_parameters.a")
}

func TestFlowAsyncCoverageRejectEager(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_reject_eager.a")
}

func TestFlowAsyncCoverageRejectEmpty(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_reject_empty.a")
}

func TestFlowAsyncCoverageRejectNested(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_reject_nested.a")
}

func TestFlowAsyncCoverageTypeof(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_typeof.a")
}

func TestFlowAsyncCoverageUnions(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_unions.a")
}

func TestFlowAsyncCoverageValues(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_coverage_values.a")
}

func TestFlowAsyncNested(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_nested.a")
}

func TestFlowAsyncPlain(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_plain.a")
}

func TestFlowAsyncThree(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_three.a")
}

func TestFlowAsyncThrow(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_throw.a")
}

func TestFlowAsyncTypeof(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/async_typeof.a")
}

func TestAsyncFlowUnitsCoverExistingFixtures(test *testing.T) {
	test.Parallel()
	seen := map[string]bool{}
	for _, unit := range asyncFlowUnits {
		if seen[unit.path] {
			test.Fatalf("duplicate async flow unit: %s", unit.path)
		}
		seen[unit.path] = true
		if unit.test == nil {
			test.Fatalf("missing async test: %s", unit.path)
		}
	}
	for _, path := range programs(test) {
		if strings.HasPrefix(filepath.Base(path), "async_") && !seen[filepath.ToSlash(path)] {
			test.Fatalf("async fixture has no bounded flow unit: %s", path)
		}
	}
}
