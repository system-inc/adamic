package flow

import (
	"path/filepath"
	"testing"
)

// Own each environment fixture as a bounded unit using the current corpus
// declarations and checks. Historical generated units keep their indices.
func init() {
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_array.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentArrayA0e055bb41e78,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_async.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentAsyncA8176bcb60b75,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_callback_escape.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCallbackEscapeA07d564404a0d,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_callbacks.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCallbacksAd8cee65434a8,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_capture.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCaptureA5421acbf403a,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_captured_parameter_escape.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCapturedParameterEscapeA569aafab78bc,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_captured_parameter_reassign.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCapturedParameterReassignA666598e2453b,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_captured_parameters.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCapturedParametersAb780a7b48fd0,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_alias_join.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageAliasJoinA2f8a067d4dd0,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_boundary64.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageBoundary64Ab57831c8375e,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_bounded_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageBoundedCallA2a87b762c692,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_callback_exits.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageCallbackExitsA1e64cf73c6f4,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_callback_result.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageCallbackResultAe49466ed7914,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_callbacks_extra.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageCallbacksExtraA4b79f6e4ed4f,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_captured_parameter.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageCapturedParameterA49e5705d94c7,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_closure_self.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageClosureSelfAc0d80c8b36ca,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_collections.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageCollectionsA4bf77ec89e13,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_initializer_throw.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageInitializerThrowAbde111a8d20b,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_local_containers.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageLocalContainersAddec1ff9b8e9,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_primitives.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoveragePrimitivesA69a8e83ae097,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_region_values.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageRegionValuesA4b2e8b2e9142,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_returned_values.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageReturnedValuesA5bf56442570d,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_coverage_values_exits.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentCoverageValuesExitsA508c02d732be,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_direct.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentDirectA8ed366904b7f,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_exits.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentExitsA5a0ca5eb2be2,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_field.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentFieldA7a4256284e41,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_global.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentGlobalA0d6039193c6e,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_keeping_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentKeepingCallAcd762895c22a,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_large.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentLargeAba86c267160c,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_local_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentLocalCallA7b240654397f,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_loop.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentLoopAa4dc8d957131,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_map.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentMapA1ab1662b5b18,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_returned.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentReturnedA7754e385a1f6,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_set.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentSetA0a2fce7234d6,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_siblings.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentSiblingsA50e41100269f,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_unknown_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentUnknownCallA546fa412192e,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_unknown_callback.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentUnknownCallbackAd94a97336fb8,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/environment_virtual_call.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataEnvironmentVirtualCallA4ee3b36e7269,
		)
	}
}

func TestFlowProgramOracleTestdataEnvironmentArrayA0e055bb41e78(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_array.a")
}
func TestFlowProgramOracleTestdataEnvironmentAsyncA8176bcb60b75(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_async.a")
}
func TestFlowProgramOracleTestdataEnvironmentCallbackEscapeA07d564404a0d(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_callback_escape.a")
}
func TestFlowProgramOracleTestdataEnvironmentCallbacksAd8cee65434a8(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_callbacks.a")
}
func TestFlowProgramOracleTestdataEnvironmentCaptureA5421acbf403a(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_capture.a")
}
func TestFlowProgramOracleTestdataEnvironmentCapturedParameterEscapeA569aafab78bc(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_captured_parameter_escape.a")
}
func TestFlowProgramOracleTestdataEnvironmentCapturedParameterReassignA666598e2453b(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_captured_parameter_reassign.a")
}
func TestFlowProgramOracleTestdataEnvironmentCapturedParametersAb780a7b48fd0(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_captured_parameters.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageAliasJoinA2f8a067d4dd0(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_alias_join.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageBoundary64Ab57831c8375e(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_boundary64.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageBoundedCallA2a87b762c692(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_bounded_call.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageCallbackExitsA1e64cf73c6f4(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_callback_exits.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageCallbackResultAe49466ed7914(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_callback_result.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageCallbacksExtraA4b79f6e4ed4f(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_callbacks_extra.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageCapturedParameterA49e5705d94c7(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_captured_parameter.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageClosureSelfAc0d80c8b36ca(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_closure_self.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageCollectionsA4bf77ec89e13(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_collections.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageInitializerThrowAbde111a8d20b(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_initializer_throw.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageLocalContainersAddec1ff9b8e9(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_local_containers.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoveragePrimitivesA69a8e83ae097(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_primitives.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageRegionValuesA4b2e8b2e9142(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_region_values.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageReturnedValuesA5bf56442570d(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_returned_values.a")
}
func TestFlowProgramOracleTestdataEnvironmentCoverageValuesExitsA508c02d732be(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_coverage_values_exits.a")
}
func TestFlowProgramOracleTestdataEnvironmentDirectA8ed366904b7f(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_direct.a")
}
func TestFlowProgramOracleTestdataEnvironmentExitsA5a0ca5eb2be2(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_exits.a")
}
func TestFlowProgramOracleTestdataEnvironmentFieldA7a4256284e41(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_field.a")
}
func TestFlowProgramOracleTestdataEnvironmentGlobalA0d6039193c6e(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_global.a")
}
func TestFlowProgramOracleTestdataEnvironmentKeepingCallAcd762895c22a(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_keeping_call.a")
}
func TestFlowProgramOracleTestdataEnvironmentLargeAba86c267160c(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_large.a")
}
func TestFlowProgramOracleTestdataEnvironmentLocalCallA7b240654397f(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_local_call.a")
}
func TestFlowProgramOracleTestdataEnvironmentLoopAa4dc8d957131(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_loop.a")
}
func TestFlowProgramOracleTestdataEnvironmentMapA1ab1662b5b18(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_map.a")
}
func TestFlowProgramOracleTestdataEnvironmentReturnedA7754e385a1f6(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_returned.a")
}
func TestFlowProgramOracleTestdataEnvironmentSetA0a2fce7234d6(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_set.a")
}
func TestFlowProgramOracleTestdataEnvironmentSiblingsA50e41100269f(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_siblings.a")
}
func TestFlowProgramOracleTestdataEnvironmentUnknownCallA546fa412192e(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_unknown_call.a")
}
func TestFlowProgramOracleTestdataEnvironmentUnknownCallbackAd94a97336fb8(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_unknown_callback.a")
}
func TestFlowProgramOracleTestdataEnvironmentVirtualCallA4ee3b36e7269(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/environment_virtual_call.a")
}

func TestEnvironmentFlowUnitsCoverFixtures(test *testing.T) {
	test.Parallel()
	// Reads: internal/oracle/testdata/*.a
	paths, globError := filepath.Glob("../oracle/testdata/environment_*.a")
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
