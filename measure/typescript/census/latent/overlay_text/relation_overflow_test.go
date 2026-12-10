package overlay_text

import (
	"os"
	"strings"
	"testing"
)

func TestLatentRelationOverflowHooksAndProductionWording(test *testing.T) {
	test.Parallel()
	// Reads: compiler/lower/*.go
	main := readMainLowerDeclaring(test, "lowering", "relationOverflowStop")
	// Reads: measure/typescript/census/latent/relation_overflow.go.txt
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
	// Reads: measure/typescript/census/latent/main.go.txt
	// Reads: measure/typescript/census/latent/make_overlay.py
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
			"'compiler/lower/latent_relation_overflow.go'",
			"territory.glob('relation_*_test.go.txt')",
			"template.name.removesuffix('.txt')",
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
