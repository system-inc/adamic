package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/childguard"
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
		"			return nil, true, l.notYet(node, \"checked view field \"",
		"			l.viewSources = append(l.viewSources, viewSource{})\n			return nil, true, l.notYet(node, \"checked view field \"",
		"TestUnionViewStrictLowers/array_read",
		[]string{"array read met the compiler bug"},
	},
}

func unionViewStrictMutantBinary(test *testing.T, m unionViewStrictMutation) string {
	test.Helper()
	return buildcache.GoTestMutated(
		test,
		"",
		"union-view-strict-"+m.name+".test",
		"./internal/lower",
		nil,
		[]buildcache.Mutation{{File: "internal/lower/interface_cast.go", Before: m.before, After: m.after}},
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
	for _, m := range unionViewStrictMutations {
		test.Run(m.name, func(test *testing.T) {
			binary := unionViewStrictMutantBinary(test, m)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+strings.ReplaceAll(m.pin, "/", "$/^")+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := childguard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf(
					"%s union view strict mutant missed %s: %v\n%s\n%s",
					m.name,
					m.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range m.rows {
				if !strings.Contains(string(stdout), "union view strict row "+row) {
					test.Fatalf("%s union view strict mutant missed %s:\n%s", m.name, row, stdout)
				}
			}
			test.Logf("%s union view strict mutant caught by %s:\n%s", m.name, m.pin, stdout)
		})
	}
}
