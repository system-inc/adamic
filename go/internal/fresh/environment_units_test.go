package fresh_test

import (
	"path/filepath"
	"testing"
)

// Own each environment fixture as a bounded unit using the current corpus
// declarations and checks. Historical generated units keep their indices.
func init() {
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_array.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentArrayA831635c4d792,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_async.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentAsyncA8ab4b6472209,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_callback_escape.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCallbackEscapeAa8626d25eec6,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_callbacks.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCallbacksA642b67a26529,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_capture.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCaptureAa16e7208f318,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_captured_parameter_escape.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCapturedParameterEscapeA03dee5a37689,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_captured_parameter_reassign.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCapturedParameterReassignA1c624a17e9d6,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_captured_parameters.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCapturedParametersAe73e090f4f29,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_alias_join.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageAliasJoinA9199859db207,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_boundary64.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageBoundary64A1de4712e8c9d,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_bounded_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageBoundedCallAd09ac22028a5,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_callback_exits.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageCallbackExitsA043843d58b09,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_callback_result.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageCallbackResultA1f380beb9d73,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_callbacks_extra.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageCallbacksExtraAc09216e33855,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_captured_parameter.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageCapturedParameterA69e776100569,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_closure_self.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageClosureSelfA8224e7014763,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_collections.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageCollectionsAe1353d981c66,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_initializer_throw.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageInitializerThrowA8412308b7319,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_local_containers.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageLocalContainersA50d2aec16f16,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_primitives.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoveragePrimitivesA07426dedcfab,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_region_values.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageRegionValuesA733cdc978da4,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_returned_values.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageReturnedValuesA994bfe817679,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_coverage_values_exits.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentCoverageValuesExitsA9cba3e65826f,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_direct.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentDirectAd12157f6677d,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_exits.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentExitsAba8741383b3a,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_field.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentFieldA7fb0964c7713,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_global.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentGlobalA2346f9644ffa,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_keeping_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentKeepingCallA56d36b9a6b42,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_large.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentLargeAbb89a97a5c70,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_local_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentLocalCallA831ce3482cb8,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_loop.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentLoopA9b1b0d3c940f,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_map.a")
	freshCorpusTests[0] = append(freshCorpusTests[0], TestFreshWritesTestsOracleTestdataEnvironmentMapA6ed9d2a81a11)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_returned.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentReturnedAcae4c48f8912,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_set.a")
	freshCorpusTests[0] = append(freshCorpusTests[0], TestFreshWritesTestsOracleTestdataEnvironmentSetA4436bdebbcaa)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_siblings.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentSiblingsAf8c33e36a091,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_unknown_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentUnknownCallAe8b58774ff25,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_unknown_callback.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentUnknownCallbackA9b748a4d63fa,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/environment_virtual_call.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataEnvironmentVirtualCallAc4d3a7d16b35,
	)
}

func TestFreshWritesTestsOracleTestdataEnvironmentArrayA831635c4d792(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_array.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentAsyncA8ab4b6472209(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_async.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCallbackEscapeAa8626d25eec6(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_callback_escape.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCallbacksA642b67a26529(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_callbacks.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCaptureAa16e7208f318(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_capture.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCapturedParameterEscapeA03dee5a37689(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_captured_parameter_escape.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCapturedParameterReassignA1c624a17e9d6(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_captured_parameter_reassign.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCapturedParametersAe73e090f4f29(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_captured_parameters.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageAliasJoinA9199859db207(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_alias_join.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageBoundary64A1de4712e8c9d(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_boundary64.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageBoundedCallAd09ac22028a5(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_bounded_call.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageCallbackExitsA043843d58b09(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_callback_exits.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageCallbackResultA1f380beb9d73(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_callback_result.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageCallbacksExtraAc09216e33855(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_callbacks_extra.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageCapturedParameterA69e776100569(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_captured_parameter.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageClosureSelfA8224e7014763(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_closure_self.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageCollectionsAe1353d981c66(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_collections.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageInitializerThrowA8412308b7319(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_initializer_throw.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageLocalContainersA50d2aec16f16(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_local_containers.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoveragePrimitivesA07426dedcfab(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_primitives.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageRegionValuesA733cdc978da4(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_region_values.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageReturnedValuesA994bfe817679(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_returned_values.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentCoverageValuesExitsA9cba3e65826f(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_coverage_values_exits.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentDirectAd12157f6677d(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_direct.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentExitsAba8741383b3a(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_exits.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentFieldA7fb0964c7713(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_field.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentGlobalA2346f9644ffa(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_global.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentKeepingCallA56d36b9a6b42(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_keeping_call.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentLargeAbb89a97a5c70(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_large.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentLocalCallA831ce3482cb8(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_local_call.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentLoopA9b1b0d3c940f(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_loop.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentMapA6ed9d2a81a11(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_map.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentReturnedAcae4c48f8912(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_returned.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentSetA4436bdebbcaa(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_set.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentSiblingsAf8c33e36a091(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_siblings.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentUnknownCallAe8b58774ff25(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_unknown_call.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentUnknownCallbackA9b748a4d63fa(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_unknown_callback.a")
}
func TestFreshWritesTestsOracleTestdataEnvironmentVirtualCallAc4d3a7d16b35(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/environment_virtual_call.a")
}

func TestEnvironmentFreshUnitsCoverFixtures(test *testing.T) {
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
