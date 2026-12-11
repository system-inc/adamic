package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

type unionViewStrictMutation struct {
	name, before, after, pin string
	rows                     []string
}

var unionViewStrictMutations = []unionViewStrictMutation{
	{
		"Fallback",
		"		if !handOff {",
		"		if true || !handOff {",
		"TestUnionViewStrictLowers/array_read",
		[]string{"array read was refused"},
	},
	{
		"Registered",
		"\t\t\treturn nil, true, lowering.notYet(\n\t\t\t\tnode,\n\t\t\t\t\"checked view field \"",
		"\t\t\tlowering.viewSources = append(lowering.viewSources, viewSource{})\n\t\t\treturn nil, true, lowering.notYet(\n\t\t\t\tnode,\n\t\t\t\t\"checked view field \"",
		"TestUnionViewStrictLowers/array_read",
		[]string{"array read met the compiler bug"},
	},
}

func unionViewStrictMutantBinary(test *testing.T, mutation unionViewStrictMutation) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"union-view-strict-"+mutation.name+".test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{
			{File: "go/compiler/lower/lowering_interface_cast.go", Before: mutation.before, After: mutation.after},
		},
	)
}

func TestProduct_UnionViewStrictFallbackMutant(test *testing.T) {
	test.Parallel()
	unionViewStrictMutantBinary(test, unionViewStrictMutations[0])
}

func TestProduct_UnionViewStrictRegisteredMutant(test *testing.T) {
	test.Parallel()
	unionViewStrictMutantBinary(test, unionViewStrictMutations[1])
}

// The mutants run one at a time, so at most one mutant binary competes with this package's own tests on a
// small box. Each pin fails fast under its mutant, so the walk stays far inside the test budget.
func TestUnionViewStrictMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, unionViewStrictMutation := range unionViewStrictMutations {
		// Not parallel: each subtest builds and runs a mutant binary of this package, and they share the box with
		// the package's own tests, so they run one at a time.
		test.Run(unionViewStrictMutation.name, func(test *testing.T) {
			binary := unionViewStrictMutantBinary(test, unionViewStrictMutation)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+strings.ReplaceAll(unionViewStrictMutation.pin, "/", "$/^")+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf(
					"%s union view strict mutant missed %s: %v\n%s\n%s",
					unionViewStrictMutation.name,
					unionViewStrictMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range unionViewStrictMutation.rows {
				if !strings.Contains(string(stdout), "union view strict row "+row) {
					test.Fatalf("%s union view strict mutant missed %s:\n%s", unionViewStrictMutation.name, row, stdout)
				}
			}
			test.Logf(
				"%s union view strict mutant caught by %s:\n%s",
				unionViewStrictMutation.name,
				unionViewStrictMutation.pin,
				stdout,
			)
		})
	}
}
