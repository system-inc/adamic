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
func TestProduct_CSSNumbersGoOracle(test *testing.T) { test.Parallel(); Printer(test) }
func TestProduct_CssNumbersGoAnswers(test *testing.T) {
	test.Parallel()
	corpus := Enumerate(test)
	printer := Printer(test)
	FullAnswers(test, printer, nil, Input(corpus.Texts), Identity(test, printer))
}
func TestProduct_CssNumbersGoBatchAnswers(test *testing.T) {
	test.Parallel()
	corpus := Enumerate(test)
	printer := Printer(test)
	BatchAnswers(test, printer, Identity(test, printer), BatchCases(corpus))
}
func TestProduct_CssNumbersGoRawAnswers(test *testing.T) {
	test.Parallel()
	corpus := Enumerate(test)
	printer := Printer(test)
	RawAnswers(test, printer, Identity(test, printer), RawCases(corpus))
}
