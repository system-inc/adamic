package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// arrayStoredConstraintMutantBinary builds the lower test binary with arrayStoredPropertyNames' old clause restored:
// every intersection holding a type parameter is counted as stored as an array at once, its parameters' constraints
// never read, as before Adamic.md#enums.array-is-array-axiom's amendment (Nov 27, @system_adamic on #67fpbxv), a
// product.
func arrayStoredConstraintMutantBinary(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"array-stored-constraint.test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "go/compiler/lower/lowering_library_array_predicate.go",
			Before: "\t\t\t\tbounded = append(bounded, proven)\n",
			After:  "\t\t\t\tadd(proven)\n",
		}},
	)
}
func TestProduct_ArrayStoredConstraintMutant(test *testing.T) {
	test.Parallel()
	arrayStoredConstraintMutantBinary(test)
}

// Under the mutant each of TestArrayPredicateConstraintAdmitsNode's rows goes red with its program refused at the stop
// it met before the amendment, by its position and its words, so the red is Cloned's names keeping Node out of
// Array.isArray's domain again, and not a stop some other road says.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayStoredConstraintMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := arrayStoredConstraintMutantBinary(test)
	for _, row := range arrayPredicateConstraintRows {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			pin := "TestArrayPredicateConstraintAdmitsNode"
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+pin+"$/^"+row.name+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf("the mutant missed %s/%s: %v\n%s\n%s", pin, row.name, captureError, stdout, stderr)
			}
			if !strings.Contains(string(stdout), "--- FAIL: "+pin+"/"+row.name+" ") {
				test.Fatalf("the mutant left %s/%s green:\n%s", pin, row.name, stdout)
			}
			if stop := "main.ts" +
				row.where +
				": stage 0 can't lower " +
				row.what +
				" yet"; !strings.Contains(string(stdout), stop) {
				test.Fatalf(
					"the mutant turned %s/%s red without its old stop %q, so another road holds it:\n%s",
					pin,
					row.name,
					stop,
					stdout,
				)
			}
			test.Logf("the mutant turns %s/%s red at its old stop, %s", pin, row.name, row.where)
		})
	}
}
