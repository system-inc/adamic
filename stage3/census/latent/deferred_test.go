package latent_test

import (
	"os"
	"strings"
	"testing"
)

func TestLatentDeferredDriverHooksZb0q0zd(test *testing.T) {
	test.Parallel()
	for file, hooks := range map[string][]string{
		"lower.go.txt": {
			"scan.latentScan(file, &namespaceFacts)",
			"if l.latentDeferredUnit(node)",
			"latent.DeferredStop(ordinary, probe.refusal.deferred)",
			`finding.Phase = "deferred"`,
			"if len(latentFindings) != first",
		},
		"units.go.txt": {
			"fresh().latentScan(file, &namespaceFacts)",
			"if l.latentDeferredUnit(node)",
		},
		"speculative.go.txt": {"l.latentScan(file, &namespaceFacts)", "copy.latentDeferredUnit(node)"},
		"../predicates/tools/lower.go.txt": {
			"fresh().latentScan(file)",
			"if l.latentDeferredUnit(node)",
			"latent.DeferredStop(ordinary, probe.refusal.deferred)",
		},
	} {
		source, err := os.ReadFile(file)
		if err != nil {
			test.Fatal(err)
		}
		for _, hook := range hooks {
			if strings.Count(string(source), hook) != 1 {
				test.Errorf("%s: missing or repeated deferred hook %q", file, hook)
			}
		}
	}
}
