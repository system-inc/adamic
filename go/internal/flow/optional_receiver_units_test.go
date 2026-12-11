package flow

import "testing"

func init() {
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_delete.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverDeleteA93fc1253e9fb,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_foreach.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverForeachA945c09c67af6,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_effects.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverEffectsA94d89b159845,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_result.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverResultA028e9827abcb,
		)
	}
}

func TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverDeleteA93fc1253e9fb(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/library_optional_receiver_delete.a")
}

func TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverForeachA945c09c67af6(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/library_optional_receiver_foreach.a")
}

func TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverEffectsA94d89b159845(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/library_optional_receiver_effects.a")
}

func TestFlowProgramTestsOracleTestdataLibraryOptionalReceiverResultA028e9827abcb(test *testing.T) {
	test.Parallel()
	checkAllFlowProgram(test, "../../tests/oracle/testdata/library_optional_receiver_result.a")
}
