package fresh_test

import (
	"path/filepath"
	"testing"
)

// Own each environment fixture as a bounded unit using the current corpus
// declarations and checks. Historical generated units keep their indices.
func init() {
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_array.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentArrayA0e055bb41e78,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_async.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentAsyncA8176bcb60b75,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_callback_escape.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCallbackEscapeA07d564404a0d,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_callbacks.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCallbacksAD8cee65434a8,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_capture.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCaptureA5421acbf403a,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_captured_parameter_escape.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCapturedParameterEscapeA569aafab78bc,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_captured_parameter_reassign.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCapturedParameterReassignA666598e2453b,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_captured_parameters.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCapturedParametersAB780a7b48fd0,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_alias_join.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageAliasJoinA2f8a067d4dd0,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_boundary64.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageBoundary64AB57831c8375e,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_bounded_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageBoundedCallA2a87b762c692,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_callback_exits.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageCallbackExitsA1e64cf73c6f4,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_callback_result.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageCallbackResultAE49466ed7914,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_callbacks_extra.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageCallbacksExtraA4b79f6e4ed4f,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_captured_parameter.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageCapturedParameterA49e5705d94c7,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_closure_self.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageClosureSelfAC0d80c8b36ca,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_collections.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageCollectionsA4bf77ec89e13,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_initializer_throw.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageInitializerThrowABde111a8d20b,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_local_containers.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageLocalContainersADdec1ff9b8e9,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_primitives.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoveragePrimitivesA69a8e83ae097,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_region_values.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageRegionValuesA4b2e8b2e9142,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_returned_values.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageReturnedValuesA5bf56442570d,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_coverage_values_exits.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentCoverageValuesExitsA508c02d732be,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_direct.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentDirectA8ed366904b7f,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_exits.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentExitsA5a0ca5eb2be2,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_field.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentFieldA7a4256284e41,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_global.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentGlobalA0d6039193c6e,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_keeping_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentKeepingCallACd762895c22a,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_large.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentLargeABa86c267160c,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_local_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentLocalCallA7b240654397f,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_loop.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentLoopAA4dc8d957131,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_map.a")
	freshCorpusTests[0] = append(freshCorpusTests[0], TestFreshWritesOracleTestdataEnvironmentMapA1ab1662b5b18)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_returned.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentReturnedA7754e385a1f6,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_set.a")
	freshCorpusTests[0] = append(freshCorpusTests[0], TestFreshWritesOracleTestdataEnvironmentSetA0a2fce7234d6)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_siblings.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentSiblingsA50e41100269f,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_unknown_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentUnknownCallA546fa412192e,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_unknown_callback.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentUnknownCallbackAD94a97336fb8,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/environment_virtual_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataEnvironmentVirtualCallA4ee3b36e7269,
	)
}

func TestFreshWritesOracleTestdataEnvironmentArrayA0e055bb41e78(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_array.a")
}
func TestFreshWritesOracleTestdataEnvironmentAsyncA8176bcb60b75(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_async.a")
}
func TestFreshWritesOracleTestdataEnvironmentCallbackEscapeA07d564404a0d(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_callback_escape.a")
}
func TestFreshWritesOracleTestdataEnvironmentCallbacksAD8cee65434a8(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_callbacks.a")
}
func TestFreshWritesOracleTestdataEnvironmentCaptureA5421acbf403a(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_capture.a")
}
func TestFreshWritesOracleTestdataEnvironmentCapturedParameterEscapeA569aafab78bc(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_captured_parameter_escape.a")
}
func TestFreshWritesOracleTestdataEnvironmentCapturedParameterReassignA666598e2453b(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_captured_parameter_reassign.a")
}
func TestFreshWritesOracleTestdataEnvironmentCapturedParametersAB780a7b48fd0(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_captured_parameters.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageAliasJoinA2f8a067d4dd0(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_alias_join.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageBoundary64AB57831c8375e(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_boundary64.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageBoundedCallA2a87b762c692(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_bounded_call.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageCallbackExitsA1e64cf73c6f4(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_callback_exits.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageCallbackResultAE49466ed7914(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_callback_result.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageCallbacksExtraA4b79f6e4ed4f(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_callbacks_extra.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageCapturedParameterA49e5705d94c7(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_captured_parameter.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageClosureSelfAC0d80c8b36ca(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_closure_self.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageCollectionsA4bf77ec89e13(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_collections.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageInitializerThrowABde111a8d20b(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_initializer_throw.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageLocalContainersADdec1ff9b8e9(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_local_containers.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoveragePrimitivesA69a8e83ae097(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_primitives.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageRegionValuesA4b2e8b2e9142(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_region_values.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageReturnedValuesA5bf56442570d(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_returned_values.a")
}
func TestFreshWritesOracleTestdataEnvironmentCoverageValuesExitsA508c02d732be(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_coverage_values_exits.a")
}
func TestFreshWritesOracleTestdataEnvironmentDirectA8ed366904b7f(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_direct.a")
}
func TestFreshWritesOracleTestdataEnvironmentExitsA5a0ca5eb2be2(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_exits.a")
}
func TestFreshWritesOracleTestdataEnvironmentFieldA7a4256284e41(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_field.a")
}
func TestFreshWritesOracleTestdataEnvironmentGlobalA0d6039193c6e(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_global.a")
}
func TestFreshWritesOracleTestdataEnvironmentKeepingCallACd762895c22a(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_keeping_call.a")
}
func TestFreshWritesOracleTestdataEnvironmentLargeABa86c267160c(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_large.a")
}
func TestFreshWritesOracleTestdataEnvironmentLocalCallA7b240654397f(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_local_call.a")
}
func TestFreshWritesOracleTestdataEnvironmentLoopAA4dc8d957131(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_loop.a")
}
func TestFreshWritesOracleTestdataEnvironmentMapA1ab1662b5b18(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_map.a")
}
func TestFreshWritesOracleTestdataEnvironmentReturnedA7754e385a1f6(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_returned.a")
}
func TestFreshWritesOracleTestdataEnvironmentSetA0a2fce7234d6(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_set.a")
}
func TestFreshWritesOracleTestdataEnvironmentSiblingsA50e41100269f(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_siblings.a")
}
func TestFreshWritesOracleTestdataEnvironmentUnknownCallA546fa412192e(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_unknown_call.a")
}
func TestFreshWritesOracleTestdataEnvironmentUnknownCallbackAD94a97336fb8(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_unknown_callback.a")
}
func TestFreshWritesOracleTestdataEnvironmentVirtualCallA4ee3b36e7269(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/environment_virtual_call.a")
}

func TestEnvironmentFreshUnitsCoverFixtures(test *testing.T) {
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
		for _, registered := range freshCorpusPaths {
			if registered == filepath.ToSlash(path) {
				found++
			}
		}
		if found != 1 {
			test.Fatalf("environment fixture needs exactly one bounded unit: %s has %d", path, found)
		}
	}
}
