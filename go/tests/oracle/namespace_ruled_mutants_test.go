package oracle

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"path/filepath"
	"testing"
)

// Ruling: Adamic.md#namespaces.namespace-as-value.
// Ruling: Adamic.md#namespaces.private-var.
func TestNamespaceRuledMutants(test *testing.T) {
	test.Parallel()
	for _, family := range []string{"live-write", "repeat-initializer", "primitive-tag"} {
		test.Run(family, func(test *testing.T) {
			test.Parallel()
			// Reads: go/tests/typescript/namespaces/live_export/live.a
			fixture := "go/tests/typescript/namespaces/live_export/live.a"
			if family == "repeat-initializer" {
				fixture = "go/tests/oracle/testdata/namespaces_repeated_var.a"
			}
			if family == "primitive-tag" {
				fixture = "go/tests/oracle/testdata/namespaces_observed_narrowing.a"
			}
			path, absolutePathError := filepath.Abs(filepath.Join(repository, fixture))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			changed := false
			if family == "primitive-tag" {
				for functionIndex := range program.Functions {
					if !program.Functions[functionIndex].CheckedUnionNarrow {
						continue
					}
					for statementIndex, statement := range program.Functions[functionIndex].Body {
						if guard, ok := statement.(ir.If); ok {
							guard.Condition = ir.BooleanConstant{Value: true}
							program.Functions[functionIndex].Body[statementIndex] = guard
							changed = true
						}
					}
				}
			} else {
				name := "isDebugging"
				if family == "repeat-initializer" {
					name = "value"
				}
				for index, statement := range program.Main {
					if assign, ok := statement.(ir.Assign); ok && program.Locals[assign.Local].Name == name {

						program.Main[index] = ir.Evaluate{Value: assign.Value}
						changed = true
						break
					}
				}
			}
			if !changed {
				test.Fatal("mutant changed nothing")
			}
			truth := onNode(test, path)
			if disagreement(truth, onJavaScriptBackend(test, program)) == "" {
				test.Fatal("mutant survived JavaScript differential")
			}
			observed, _ := nativelyUncached(test, program)
			if disagreement(truth, observed) == "" {
				test.Fatal("mutant survived sanitized native differential")
			}
			test.Log("caught by Node in JavaScript and sanitized native backends")
		})
	}
}
