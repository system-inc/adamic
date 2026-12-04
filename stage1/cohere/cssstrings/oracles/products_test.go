package oracles

import (
	"os"
	"testing"
)

func TestMain(suite *testing.M) {
	if chdirError := os.Chdir(".."); chdirError != nil {
		panic(chdirError)
	}
	EnableProductProduction()
	os.Exit(suite.Run())
}
func TestProduct_CssStringsGoOracle(test *testing.T) { test.Parallel(); Printer(test) }
func TestProduct_CssStringsGoAnswers(test *testing.T) {
	test.Parallel()
	corpus := Enumerate(test)
	printer := Printer(test)
	FullAnswers(test, printer, nil, Input(corpus.Texts), Identity(test, printer))
}
func TestProduct_CssStringsGoBatchAnswers(test *testing.T) {
	test.Parallel()
	corpus := Enumerate(test)
	printer := Printer(test)
	BatchAnswers(test, printer, Identity(test, printer), BatchCases(corpus))
}
func TestProduct_CssStringsGoRawAnswers(test *testing.T) {
	test.Parallel()
	corpus := Enumerate(test)
	printer := Printer(test)
	RawAnswers(test, printer, Identity(test, printer), RawCases(corpus))
}
