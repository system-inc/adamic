package latent

import (
	"strings"
	"testing"
)

func TestLatentPrepassesDiscardedMutant(test *testing.T) {
	test.Parallel()
	path := "measure/typescript/census/latent/units.go.txt"
	source := latentPrepassRead(test, "../../../../"+path)
	mutant := strings.Replace(
		source,
		"orderErr = base.collectViewedElements(modules)",
		"base.collectViewedElements(modules)",
		1,
	)
	if mutant == source {
		test.Fatal("mutant did not discard collectViewedElements error")
	}
	methods, latentErrorPrepassesError := latentErrorPrepasses(
		// Reads: compiler/lower/*.go
		"../../../..",
		latentPrepassRead(test, "../../../../compiler/lower/lower.go"),
	)
	if latentErrorPrepassesError != nil {
		test.Fatal(latentErrorPrepassesError)
	}
	gaps := latentDiscardedPrepassErrors(methods, map[string]string{path: mutant})
	if !strings.Contains(strings.Join(gaps, "\n"), path+": production prepass collectViewedElements error discarded") {
		test.Fatalf("mutant survived: %v", gaps)
	}
	test.Logf("guard red as required: %s", strings.Join(gaps, "\n"))
}
