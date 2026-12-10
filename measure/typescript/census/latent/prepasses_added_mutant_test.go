package latent

import (
	"strings"
	"testing"
)

func TestLatentPrepassesAddedProductionMutantSygfnmc(test *testing.T) {
	test.Parallel()
	source := latentPrepassRead(test, "../../../../compiler/lower/lower.go")
	mutant := strings.Replace(
		source,
		"lowering.noteOmittedOptionals(modules)",
		"lowering.noteOmittedOptionals(modules)\n lowering.fakeCensusPrepass(modules)",
		1,
	)
	if mutant == source {
		test.Fatal("mutant did not add fakeCensusPrepass")
	}
	templates := map[string]string{}
	for _, path := range latentPrepassTemplates {
		templates[path] = latentPrepassRead(test, "../../../../"+path)
	}
	gaps := latentPrepassGaps(mutant, templates)
	if len(gaps) != len(templates) {
		test.Fatalf("mutant must fail every template: %v", gaps)
	}
	for _, gap := range gaps {
		if !strings.Contains(gap, "fakeCensusPrepass") {
			test.Fatal(gap)
		}
		test.Log("guard red as required: " + gap)
	}
}
