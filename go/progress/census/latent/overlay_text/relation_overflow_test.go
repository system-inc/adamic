package overlay_text

import (
	"os"
	"strings"
	"testing"
)

func TestLatentRelationOverflowHooksAndProductionWording(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	main := readMainLowerDeclaring(test, "lowering", "relationOverflowStop")
	// Reads: go/progress/census/latent/relation_overflow.go.txt
	helper, readError := os.ReadFile("../relation_overflow.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	const wording = `"a type relation the checker gave up on as too complex, whose answer lowering read (" + overflow + ")"`
	if strings.Count(main, wording) != 1 {
		test.Fatal("production overflow NotYet wording changed; reconcile the census finding")
	}
	if !strings.Contains(string(helper), strings.ReplaceAll(wording, "overflow", "answer")) {
		test.Fatal("census does not use production overflow NotYet wording")
	}
	// Reads: go/progress/census/latent/main.go.txt
	// Reads: go/progress/census/latent/make_overlay.py
	for file, needles := range map[string][]string{
		"../relation_overflow.go.txt": {
			"program.RelationOverflow(typeChecker)",
			"finding.PieceAtom = latentPieceOrigin",
			"report.Findings = append",
		},
		"../lower.go.txt": {
			"relations := latentRelationReport(ctx, program)",
			"relations.End = latentReadRelationOverflow(ctx, program)",
			"relations.Complete(records)",
			"latentCheckUnitRelation(program, checker, &unit)",
		},
		"../units.go.txt":       {"latentCheckUnitRelation(program, checker, &unit)"},
		"../speculative.go.txt": {"latentCheckUnitRelation(program, checker, &unit)"},
		"../main.go.txt": {
			`"relation_overflow": relations`,
			`"findings": relations.Findings`,
			"writeRecord(header)",
			`"status": "relation_report"`,
		},
		"../make_overlay.py": {
			"'go/compiler/lower/latent_relation_overflow.go'",
			"'go/progress/census/latent/tool/relation_overflow_test.go', (territory / 'relation_overflow_test.go.txt')",
		},
	} {
		source, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		for _, needle := range needles {
			if strings.Count(string(source), needle) != 1 {
				test.Errorf("%s: missing or repeated overflow hook %q", file, needle)
			}
		}
	}
}
