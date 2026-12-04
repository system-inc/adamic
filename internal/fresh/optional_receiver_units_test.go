package fresh_test

import "testing"

func init() {
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_delete.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverDeleteAF3ecf551fb04,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_foreach.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverForeachADacec7d03e89,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_effects.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverEffectsAD4b1b369096a,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_result.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverResultA7b753efbbcc5,
	)
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverDeleteAF3ecf551fb04(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_delete.a")
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverForeachADacec7d03e89(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_foreach.a")
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverEffectsAD4b1b369096a(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_effects.a")
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverResultA7b753efbbcc5(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_result.a")
}
