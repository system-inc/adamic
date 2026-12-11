package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// typescript-go reads a switch's clauses as two kinds, CaseClause and DefaultClause, where it once had one merged
// node whose test was nil on a default. A default has no test to read, so each lowering site takes it by its own arm.
// The mutant plants the wrong arm by exact source text: kindSetBody.switchBody's default arm is never taken, so the
// default falls to the arm that refuses any clause it can't read as a case, as a merged node read through the case
// arm would. TestKindSetBodyGrammar/switch, whose predicate ends in a default, must go red.
var caseDefaultSplitMutation = build_cache.Mutation{
	File: "go/compiler/lower/kind_set_body.go",
	Before: "} else if clause.Kind == ast.KindDefaultClause {\n" +
		"\t\t\tif hasDefault {\n" +
		"\t\t\t\treturn false\n" +
		"\t\t\t}\n" +
		"\t\t\thasDefault = true\n" +
		"\t\t\tstatements = clause.CaseOrDefaultClauseData().Statements.Nodes",
	After: "} else if false && clause.Kind == ast.KindDefaultClause {\n" +
		"\t\t\tif hasDefault {\n" +
		"\t\t\t\treturn false\n" +
		"\t\t\t}\n" +
		"\t\t\thasDefault = true\n" +
		"\t\t\tstatements = clause.CaseOrDefaultClauseData().Statements.Nodes",
}

func caseDefaultSplitMutantBinary(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"case-default-split.test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{caseDefaultSplitMutation},
	)
}

func TestProduct_CaseDefaultSplitMutant(test *testing.T) {
	test.Parallel()
	caseDefaultSplitMutantBinary(test)
}

func TestCaseDefaultSplitMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := caseDefaultSplitMutantBinary(test)
	command := exec.CommandContext(
		test.Context(),
		binary,
		"-test.run",
		"^TestKindSetBodyGrammar$/^switch$",
		"-test.count=1",
		"-test.v",
	)
	stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
	var exit *exec.ExitError
	if !errors.As(captureError, &exit) ||
		exit.ExitCode() != 1 ||
		!strings.Contains(string(stdout), "kind-set grammar switch: ") {
		test.Fatalf(
			"the default-as-case mutant missed TestKindSetBodyGrammar/switch: %v\n%s\n%s",
			captureError,
			stdout,
			stderr,
		)
	}
	test.Logf("the default-as-case mutant is caught by TestKindSetBodyGrammar/switch:\n%s", stdout)
}
