package main

import (
	"strings"
	"testing"
)

// A program whose runs meet a first-link trap is classed apart, never agreeing nor a checked stop, even where Node
// and both backends write the same trap and stop alike, and it fails the run, named on its own line. The program
// beside it that agrees is still counted agreeing. Mutant: the first-link class dropped, and the trapped program
// counts agreeing, so the run passes.
func TestAgreementClassesAFirstLinkTrapApart(test *testing.T) {
	test.Parallel()
	const trap = "adamic: first-link trap: NotYet: Math.random at main.a:5:9"
	trapped := "stop: " + trap + "\nnative: echo '" + trap + "' >&2\nnative: exit 70\n"
	dir, sha, head := agreementFixture(
		test,
		[]agreementSource{{"corpus/agree.a", agreeingSource}, {"corpus/trapped.a", trapped}},
	)
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.Verdict != "fail" ||
		report.TrappedPrograms != 1 ||
		report.Agreeing != 1 ||
		report.CheckedStops != 0 ||
		report.Compared != 1 {
		test.Fatalf(
			"exit %d, %+v, want exit 1 with the trapped program apart and the other agreeing: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	judgments := map[string]string{}
	for _, judged := range report.Programs {
		judgments[judged.Path] = judged.Judgment
	}
	if judgments["corpus/trapped.a"] != "first-link trap" || judgments["corpus/agree.a"] != "agreeing" {
		test.Fatalf("judgments %v, want corpus/trapped.a a first-link trap and corpus/agree.a agreeing", judgments)
	}
	if line := stderrLine(
		observation.Stderr,
		"first-link trap corpus/trapped.a:",
	); !strings.Contains(line, firstLinkTrapPrefix) {
		test.Fatalf("the trapped program's line: %q in %s", line, observation.Stderr)
	}
}
