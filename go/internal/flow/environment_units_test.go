package flow

import (
	"path/filepath"
	"testing"
)

// Own each environment fixture as a bounded unit using the current corpus
// declarations and checks. Historical generated units keep their indices.
func init() {
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_array.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentArrayA831635c4d792,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_async.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentAsyncA8ab4b6472209,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_callback_escape.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCallbackEscapeAa8626d25eec6,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_callbacks.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCallbacksA642b67a26529,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_capture.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCaptureAa16e7208f318,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_captured_parameter_escape.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCapturedParameterEscapeA03dee5a37689,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_captured_parameter_reassign.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCapturedParameterReassignA1c624a17e9d6,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_captured_parameters.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCapturedParametersAe73e090f4f29,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_alias_join.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageAliasJoinA9199859db207,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_boundary64.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageBoundary64A1de4712e8c9d,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_bounded_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageBoundedCallAd09ac22028a5,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_callback_exits.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageCallbackExitsA043843d58b09,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_callback_result.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageCallbackResultA1f380beb9d73,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_callbacks_extra.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageCallbacksExtraAc09216e33855,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_captured_parameter.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageCapturedParameterA69e776100569,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_closure_self.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageClosureSelfA8224e7014763,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_collections.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageCollectionsAe1353d981c66,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_initializer_throw.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageInitializerThrowA8412308b7319,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_local_containers.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageLocalContainersA50d2aec16f16,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_primitives.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoveragePrimitivesA07426dedcfab,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_region_values.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageRegionValuesA733cdc978da4,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_returned_values.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageReturnedValuesA994bfe817679,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_coverage_values_exits.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentCoverageValuesExitsA9cba3e65826f,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_direct.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentDirectAd12157f6677d,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_exits.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentExitsAba8741383b3a,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_field.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentFieldA7fb0964c7713,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_global.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentGlobalA2346f9644ffa,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_keeping_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentKeepingCallA56d36b9a6b42,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_large.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentLargeAbb89a97a5c70,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_local_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentLocalCallA831ce3482cb8,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_loop.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentLoopA9b1b0d3c940f,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_map.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentMapA6ed9d2a81a11,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_returned.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentReturnedAcae4c48f8912,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_set.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentSetA4436bdebbcaa,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_siblings.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentSiblingsAf8c33e36a091,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_unknown_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentUnknownCallAe8b58774ff25,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_unknown_callback.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentUnknownCallbackA9b748a4d63fa,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/environment_virtual_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataEnvironmentVirtualCallAc4d3a7d16b35,
		)
	}
}

func TestFlowProgramTestsOracleTestdataEnvironmentArrayA831635c4d792(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_array.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentAsyncA8ab4b6472209(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_async.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCallbackEscapeAa8626d25eec6(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_callback_escape.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCallbacksA642b67a26529(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_callbacks.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCaptureAa16e7208f318(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_capture.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCapturedParameterEscapeA03dee5a37689(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_captured_parameter_escape.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCapturedParameterReassignA1c624a17e9d6(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_captured_parameter_reassign.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCapturedParametersAe73e090f4f29(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_captured_parameters.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageAliasJoinA9199859db207(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_alias_join.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageBoundary64A1de4712e8c9d(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_boundary64.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageBoundedCallAd09ac22028a5(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_bounded_call.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageCallbackExitsA043843d58b09(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_callback_exits.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageCallbackResultA1f380beb9d73(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_callback_result.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageCallbacksExtraAc09216e33855(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_callbacks_extra.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageCapturedParameterA69e776100569(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_captured_parameter.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageClosureSelfA8224e7014763(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_closure_self.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageCollectionsAe1353d981c66(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_collections.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageInitializerThrowA8412308b7319(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_initializer_throw.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageLocalContainersA50d2aec16f16(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_local_containers.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoveragePrimitivesA07426dedcfab(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_primitives.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageRegionValuesA733cdc978da4(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_region_values.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageReturnedValuesA994bfe817679(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_returned_values.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentCoverageValuesExitsA9cba3e65826f(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_coverage_values_exits.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentDirectAd12157f6677d(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_direct.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentExitsAba8741383b3a(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_exits.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentFieldA7fb0964c7713(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_field.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentGlobalA2346f9644ffa(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_global.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentKeepingCallA56d36b9a6b42(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_keeping_call.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentLargeAbb89a97a5c70(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_large.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentLocalCallA831ce3482cb8(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_local_call.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentLoopA9b1b0d3c940f(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_loop.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentMapA6ed9d2a81a11(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_map.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentReturnedAcae4c48f8912(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_returned.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentSetA4436bdebbcaa(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_set.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentSiblingsAf8c33e36a091(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_siblings.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentUnknownCallAe8b58774ff25(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_unknown_call.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentUnknownCallbackA9b748a4d63fa(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_unknown_callback.a")
}
func TestFlowProgramTestsOracleTestdataEnvironmentVirtualCallAc4d3a7d16b35(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/environment_virtual_call.a")
}

func TestEnvironmentFlowUnitsCoverFixtures(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/testdata/*.a
	paths, globError := filepath.Glob("../../tests/oracle/testdata/environment_*.a")
	if globError != nil {
		test.Fatal(globError)
	}
	if len(paths) == 0 {
		test.Fatal("environment fixture inventory is empty")
	}
	for _, path := range paths {
		found := 0
		for _, registered := range flowCorpusPaths {
			if registered == filepath.ToSlash(path) {
				found++
			}
		}
		if found != 1 {
			test.Fatalf("environment fixture needs exactly one bounded unit: %s has %d", path, found)
		}
	}
}
