package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// The Catalog step's tests run the real bash, through the fixture's tool runner, over a script read from the test's
// own repository.

// parsingScript is a checker bash parses.
const parsingScript = "#!/usr/bin/env bash\nset -u\nif [ \"$#\" -gt 0 ]; then\n\techo \"$1\"\nfi\n"

// brokenScript is a checker bash can't parse: its `fi` on line 3 closes no `if`.
const brokenScript = "#!/usr/bin/env bash\necho one\nfi\necho two\n"

// checkScriptStep is the Catalog step as verify holds it.
var checkScriptStep = steward.Step{
	Name:        CheckScriptName,
	Phase:       report.PhaseTest,
	Run:         CheckScript,
	Description: CheckScriptDescription,
}

// scriptBase is a base whose checker parses, with a catalog note and an unrelated file beside it.
func scriptBase(test *testing.T) (gate_fixture.Repository, string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		checkScriptPath:                 parsingScript,
		patchesDirectory + "/README.md": "the catalog\n",
		"documentation.md":              "words\n",
	})
	return made, base
}

// verifyScript runs the Catalog step, then passes, over the change from base to candidate.
func verifyScript(made gate_fixture.Repository, base string, candidate string) gate_fixture.Verified {
	return made.Verify([]steward.Step{checkScriptStep, passes}, map[string]string{
		steward.VariableBaseCommit:   base,
		steward.VariableChangeCommit: candidate,
	})
}

// A change that leaves check.sh unparseable fails with a red on the line bash names, saying what to do. Mutant: bash's
// exit read as a pass whatever it is, and the broken script passes.
func TestAChangeThatBreaksCheckScriptsSyntaxFailsOnItsLine(test *testing.T) {
	test.Parallel()
	made, base := scriptBase(test)
	candidate := made.Commit(map[string]string{checkScriptPath: brokenScript})
	run := verifyScript(made, base, candidate)
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	want := []string{checkScriptPath + ":3 CatalogScriptSyntax"}
	if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
		test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
	if !strings.Contains(run.Findings[0].Message, "fix the syntax") {
		test.Errorf("the finding says %q, want it to say what to do", run.Findings[0].Message)
	}
	if len(run.Failures) != 1 {
		test.Errorf("the failures are %v, want one\n%s", run.Failures, run.Said())
	}
}

// A change that takes check.sh away fails naming it, since the whole gate runs it over every main.
func TestAChangeThatDeletesCheckScriptFails(test *testing.T) {
	test.Parallel()
	made, base := scriptBase(test)
	candidate := made.Commit(nil, checkScriptPath)
	run := verifyScript(made, base, candidate)
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	want := []string{checkScriptPath + " CatalogScriptMissing"}
	if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
}

// A change to check.sh that parses, or to another catalog path, runs the check and passes it.
func TestACatalogChangeWhoseScriptParsesPasses(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name  string
		files map[string]string
	}{
		{name: "the script, still parsing", files: map[string]string{checkScriptPath: parsingScript + "echo done\n"}},
		{name: "the catalog's note", files: map[string]string{patchesDirectory + "/README.md": "the catalog, again\n"}},
	} {
		made, base := scriptBase(test)
		candidate := made.Commit(example.files)
		run := verifyScript(made, base, candidate)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("%s: verify exited %d with findings or failures, want 0 and none\n%s", example.name,
				run.ExitCode, run.Said())
		}
		if got := endedOf(run, CheckScriptName); got != CheckScriptName+" Passed" {
			test.Errorf("%s: the step ended %q, want it Passed\n%s", example.name, got, run.Said())
		}
	}
}

// A change that touches nothing under go/command/steward/catalog/bugs gives the step no work, so it ends Skipped saying
// so, even over a base whose checker doesn't parse, and the command goes on. Mutant: every change read as touching the
// catalog, and the step runs bash over the broken script and fails.
func TestAChangeTouchingNoCatalogPathIsSkipped(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{checkScriptPath: brokenScript, "documentation.md": "words\n"})
	candidate := made.Commit(map[string]string{"documentation.md": "more words\n"})
	run := verifyScript(made, base, candidate)
	if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
		test.Errorf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
	}
	want := CheckScriptName + " Skipped no catalog path in this change"
	if got := endedOf(run, CheckScriptName); got != want {
		test.Errorf("the step ended %q, want %q\n%s", got, want, run.Said())
	}
}

// What bash -n says is read line by line, a red for each line it names, its first words kept; and words that name no
// line are one red on the script, all of them kept.
func TestSyntaxFindingsReadEachLineBashNames(test *testing.T) {
	test.Parallel()
	said := "bash: line 3: syntax error near unexpected token `fi'\nbash: line 3: `fi'\n" +
		"/dev/stdin: line 9: syntax error: unexpected end of file\n"
	if got, want := placesOf(syntaxFindings([]byte(said))), []string{
		checkScriptPath + ":3 CatalogScriptSyntax",
		checkScriptPath + ":9 CatalogScriptSyntax",
	}; !slices.Equal(got, want) {
		test.Errorf("the findings are %v, want %v", got, want)
	}
	unnamed := syntaxFindings([]byte("bash: something odd\n"))
	if len(unnamed) != 1 || unnamed[0].Line != nil || !strings.Contains(unnamed[0].Message, "something odd") {
		test.Errorf("words naming no line read as %+v, want one red on the script holding them", unnamed)
	}
}

// placesOf is each finding as `path:line Rule`, in order.
func placesOf(findings []report.Finding) []string {
	places := make([]string, 0, len(findings))
	for _, finding := range findings {
		reported := gate_fixture.Reported{File: finding.File, Line: finding.Line, Rule: finding.Rule}
		places = append(places, reported.Place())
	}
	return places
}
