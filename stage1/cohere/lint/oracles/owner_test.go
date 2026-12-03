package oracles

import (
	"context"
	"fmt"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(suite *testing.M) {
	if chdirError := os.Chdir(".."); chdirError != nil {
		panic(chdirError)
	}
	if _, staleError := registry.Stale("."); staleError != nil {
		panic(staleError)
	}
	if environmentError := resolveEnvironment(); environmentError != nil {
		panic(environmentError)
	}
	var temporaryDirectoryError error
	sharedDirectory, temporaryDirectoryError = os.MkdirTemp("", "lint-oracles-")
	if temporaryDirectoryError != nil {
		panic(temporaryDirectoryError)
	}
	oracleProducer = true
	code := suite.Run()
	// A directory left behind holds every oracle's stdout capture, so a failed removal fails the run.
	if removeError := os.RemoveAll(sharedDirectory); removeError != nil {
		panic(fmt.Errorf("removing the shared directory %s: %w", sharedDirectory, removeError))
	}
	os.Exit(code)
}
func TestProduct_LintGoOracle(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireManifestOracle(test, lintGoOracleProduct(test)) })
}
func TestProduct_CompleteSuggestionGoOracle(test *testing.T) {
	test.Parallel()
	timed(test, func() {
		requireManifestOracle(test, filepath.Join(
			completeSuggestionOracleProduct(context.Background(), test, completeSuggestionFixture(test, false)),
			"oracle",
		))
	})
}
func TestProduct_jsx_parser(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireOracleExecutable(test, jsxParserOracle(test), "--jsx-kinds") })
}
func TestProduct_jsx_membership(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireMembershipOracle(test, jsxMembershipOracle(test)) })
}
func TestProduct_SuggestionAlongsideGoOracle(test *testing.T) {
	test.Parallel()
	timed(test, func() {
		directory, _ := suggestionAlongsideFixture(test)
		requireManifestOracle(test, suggestionAlongsideOracleProduct(test, directory))
	})
}
func TestProduct_RulesAgreeCapture(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireOracleArtifacts(test, rulesAgreeCapture(test), "rows.json") })
}
func TestProduct_CompilerAgreementCheckerAllAnswer(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireCheckerAnswer(test) })
}
func TestProduct_ProfileCompilationOracleOutputs(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireProfileAnswers(test) })
}
func TestProduct_YepestaSetup(test *testing.T) {
	test.Parallel()
	timed(test, func() { requireYepestaBundle(test, yepestaPrepare(test)) })
}
func timed(test *testing.T, action func()) {
	start := time.Now()
	action()
	test.Logf("cold/fetch wall %.6fs", time.Since(start).Seconds())
}
