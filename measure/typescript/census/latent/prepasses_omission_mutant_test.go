package latent

import (
	"strings"
	"testing"
)

func TestLatentPrepassesOmissionMutantSygfnmc(test *testing.T) {
	test.Parallel()
	path := "measure/typescript/census/latent/lower.go.txt"
	source := latentPrepassRead(test, "../../../../"+path)
	mutant := strings.Replace(source, "l.noteOmittedOptionals(modules)", "", 1)
	if mutant == source {
		test.Fatal("mutant did not delete noteOmittedOptionals")
	}
	gaps := latentPrepassGaps(
		latentPrepassRead(test, "../../../../compiler/lower/lower.go"),
		map[string]string{path: mutant},
	)
	if len(gaps) == 0 || !strings.Contains(strings.Join(gaps, "\n"), path+": production prepass noteOmittedOptionals") {
		test.Fatalf("mutant survived: %v", gaps)
	}
	test.Logf("guard red as required: %s", strings.Join(gaps, "\n"))
}
