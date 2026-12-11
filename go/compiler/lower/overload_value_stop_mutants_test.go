package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// overloadValueStopRows are TestOverloadNarrowAsAValueStops' rows whose set has an overload served only per
// call, by narrowOverload's result check, read as a value into a narrower slot (#ytagqs5, Adamic's pin).
var overloadValueStopRows = []string{"module_const_into_a_narrower_slot", "nested_into_a_narrower_slot"}

// overloadValueStopMutantBinary builds the lower test binary with overloadSetValueStop's "an overloaded
// function as a value" return deleted, as lever 1 read loosely would delete it, a product.
func overloadValueStopMutantBinary(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"overload-value-stop.test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "go/compiler/lower/lowering_expression_calls.go",
			Before: "\t\t\treturn lowering.notYet(node, \"an overloaded function as a value\")\n",
			After:  "",
		}},
	)
}
func TestProduct_OverloadValueStopMutant(test *testing.T) {
	test.Parallel()
	overloadValueStopMutantBinary(test)
}

// Under the mutant each row goes red with its program lowering outright ("got <nil>"), so the red is the
// value stop's alone and not a stop some other road says.
func TestOverloadValueStopMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := overloadValueStopMutantBinary(test)
	for _, row := range overloadValueStopRows {
		test.Run(row, func(test *testing.T) {
			test.Parallel()
			pin := "TestOverloadNarrowAsAValueStops"
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+pin+"$/^"+row+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf("the mutant missed %s/%s: %v\n%s\n%s", pin, row, captureError, stdout, stderr)
			}
			if !strings.Contains(string(stdout), "--- FAIL: "+pin+"/"+row+" ") {
				test.Fatalf("the mutant left %s/%s green:\n%s", pin, row, stdout)
			}
			if !strings.Contains(string(stdout), "got <nil>") {
				test.Fatalf(
					"the mutant turned %s/%s red without lowering its program, so another road holds it:\n%s",
					pin,
					row,
					stdout,
				)
			}
			test.Logf("the mutant turns %s/%s red, its program lowering", pin, row)
		})
	}
}
