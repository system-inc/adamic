package fresh_test

import "testing"

func init() {
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_delete.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverDeleteA93fc1253e9fb,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_foreach.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverForeachA945c09c67af6,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_effects.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverEffectsA94d89b159845,
	)
	freshCorpusPaths = append(freshCorpusPaths, "../../tests/oracle/testdata/library_optional_receiver_result.a")
	freshCorpusTests[0] = append(
		freshCorpusTests[0],
		TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverResultA028e9827abcb,
	)
}

func TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverDeleteA93fc1253e9fb(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/library_optional_receiver_delete.a")
}

func TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverForeachA945c09c67af6(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/library_optional_receiver_foreach.a")
}

func TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverEffectsA94d89b159845(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/library_optional_receiver_effects.a")
}

func TestFreshWritesTestsOracleTestdataLibraryOptionalReceiverResultA028e9827abcb(test *testing.T) {
	test.Parallel()
	checkFreshProgram(test, "../../tests/oracle/testdata/library_optional_receiver_result.a")
}
