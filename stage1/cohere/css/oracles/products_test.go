package oracles

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

func TestProduct_CssParserPostCssAnswers_0(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 0)
}

func TestProduct_CssParserPostCssAnswers_1(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 1)
}

func TestProduct_CssParserPostCssAnswers_2(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 2)
}

func TestProduct_CssParserPostCssAnswers_3(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 3)
}

func TestProduct_CssParserPostCssAnswers_4(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 4)
}

func TestProduct_CssParserPostCssAnswers_5(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 5)
}

func TestProduct_CssParserPostCssAnswers_6(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 6)
}

func TestProduct_CssParserPostCssAnswers_7(test *testing.T) {
	test.Parallel()
	ParserPostCssAnswers(test, 7)
}

func TestProduct_CssPrinterParserOracle(test *testing.T) {
	test.Parallel()
	requireComparisonOracle(test, ComparisonOracle(test, false))
}

func TestProduct_CssPrinterOracle(test *testing.T) {
	test.Parallel()
	requireComparisonOracle(test, ComparisonOracle(test, true))
}

// requireComparisonOracle proves a Go comparison oracle exists and runs: the test binary lists no tests (#n1g5604).
func requireComparisonOracle(test *testing.T, binary string) {
	test.Helper()
	build_cache.RequireArtifacts(
		test,
		filepath.Dir(binary),
		build_cache.Artifact{Name: filepath.Base(binary), Executable: true, Arguments: []string{"-test.list=^$"}},
	)
}

func TestProduct_CssParserGoOracle(test *testing.T) { test.Parallel(); cssParserOracle(test) }

func TestProduct_CssParserCorpus(test *testing.T) { test.Parallel(); prepareCssParserTopCorpus(test) }

func TestProduct_CssCompositionCorpusOracle(test *testing.T) {
	test.Parallel()
	CompositionOracle(
		test,
		"css-composition-corpus-oracle",
		"testdata/composition_corpus_side_test.go",
		"internal/format/css/postcss/adamic_port_side_test.go",
		"./internal/format/css/postcss",
	)
}

func TestProduct_CssCompositionGoOracle(test *testing.T) {
	test.Parallel()
	CompositionOracle(
		test,
		"css-composition-go-oracle",
		"testdata/compose_side_test.go",
		"internal/format/css/adamic_compose_side_test.go",
		"./internal/format/css",
	)
}
