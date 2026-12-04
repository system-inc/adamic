package flow

import "testing"

func init() {
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/library_optional_receiver_delete.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataLibraryOptionalReceiverDeleteAf3ecf551fb04,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/library_optional_receiver_foreach.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataLibraryOptionalReceiverForeachAdacec7d03e89,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/library_optional_receiver_effects.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataLibraryOptionalReceiverEffectsAd4b1b369096a,
		)
	}
	flowCorpusPaths = append(flowCorpusPaths, "../oracle/testdata/library_optional_receiver_result.a")
	for family := range flowCorpusTests {
		flowCorpusTests[family] = append(
			flowCorpusTests[family],
			TestFlowProgramOracleTestdataLibraryOptionalReceiverResultA7b753efbbcc5,
		)
	}
}

func TestFlowProgramOracleTestdataLibraryOptionalReceiverDeleteAf3ecf551fb04(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/library_optional_receiver_delete.a")
}

func TestFlowProgramOracleTestdataLibraryOptionalReceiverForeachAdacec7d03e89(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/library_optional_receiver_foreach.a")
}

func TestFlowProgramOracleTestdataLibraryOptionalReceiverEffectsAd4b1b369096a(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/library_optional_receiver_effects.a")
}

func TestFlowProgramOracleTestdataLibraryOptionalReceiverResultA7b753efbbcc5(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/library_optional_receiver_result.a")
}
