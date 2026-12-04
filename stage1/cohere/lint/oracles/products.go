package oracles

import (
	"context"
	"testing"
)

func LintGoOracle(test *testing.T) string { ensureEnvironment(test); return lintGoOracleProduct(test) }
func CompleteSuggestionOracle(callerContext context.Context, test *testing.T, directory string) string {
	ensureEnvironment(test)
	return completeSuggestionOracleProduct(callerContext, test, directory)
}
func JsxParserOracle(test *testing.T) string { ensureEnvironment(test); return jsxParserOracle(test) }
func JsxMembershipOracle(test *testing.T) string {
	ensureEnvironment(test)
	return jsxMembershipOracle(test)
}
func RulesAgreeCapture(test *testing.T) string {
	ensureEnvironment(test)
	return rulesAgreeCapture(test)
}
func ShardsAgreeCapture(test *testing.T) []string {
	ensureEnvironment(test)
	return testShardsAgreeUpstream(test)
}
func ProfileOracleOutputs(test *testing.T, oracle, manifestPath string) ([]byte, []byte) {
	ensureEnvironment(test)
	return compilationOracleOutputs(test, oracle, manifestPath)
}
func YepestaSetup(test *testing.T) string { ensureEnvironment(test); return yepestaPrepare(test) }

type CheckerRow struct{ Path, Key, Rule string }

func CheckerAllAnswer(test *testing.T, rows []CheckerRow) []byte {
	ensureEnvironment(test)
	owned := make([]compilerAgreementCase, len(rows))
	for index, row := range rows {
		owned[index] = compilerAgreementCase{path: row.Path, key: row.Key, rule: row.Rule}
	}
	return compilerAgreementCheckerAllAnswer(test, owned)
}
func SuggestionAlongsideOracle(test *testing.T, directory string) string {
	ensureEnvironment(test)
	return suggestionAlongsideOracleProduct(test, directory)
}
func FindProfileOracleOutputs(test *testing.T) {
	ensureEnvironment(test)
	prepareProfileOracleOutputs(test)
}
func FindSuggestionAlongsideOracle(test *testing.T) {
	ensureEnvironment(test)
	directory, _ := suggestionAlongsideFixture(test)
	suggestionAlongsideOracleProduct(test, directory)
}
