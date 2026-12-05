package fresh_test

import "testing"

func init() {
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_delete.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverDeleteAf3ecf551fb04,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_foreach.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverForeachAdacec7d03e89,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_effects.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverEffectsAd4b1b369096a,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../oracle/testdata/library_optional_receiver_result.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesOracleTestdataLibraryOptionalReceiverResultA7b753efbbcc5,
	)
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverDeleteAf3ecf551fb04(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_delete.a")
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverForeachAdacec7d03e89(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_foreach.a")
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverEffectsAd4b1b369096a(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_effects.a")
}

func TestFreshWritesOracleTestdataLibraryOptionalReceiverResultA7b753efbbcc5(test *testing.T) {
	test.Parallel()
	beginFreshUnit(test)
	checkFreshProgram(test, "../oracle/testdata/library_optional_receiver_result.a")
}
