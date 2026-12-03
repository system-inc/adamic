package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/childguard"
)

type kindAliasMutation struct {
	name, before, after, pin string
	rows                     []string
}

var kindAliasMutations = []kindAliasMutation{
	{
		"Initializer",
		"return w.fieldRead(variable.Initializer)",
		"return ast.SkipParentheses(variable.Initializer).Name().Text()",
		"TestKindAliasFallbacksKeepFamilyOne/(other_reference|getter)",
		[]string{"other_reference", "getter"},
	},
	{
		"RunsFirst",
		"|| !kindAliasRunsFirst(list.Parent, statement) {",
		"|| false && !kindAliasRunsFirst(list.Parent, statement) {",
		"TestKindAliasFallbacksKeepFamilyOne/(after|other_function|loop)",
		[]string{"after", "other_function", "loop"},
	},
	{
		"Rewritten",
		"if w.kindAliasRewritten(",
		"if false && w.kindAliasRewritten(",
		"TestKindAliasFallbacksKeepFamilyOne/(assigned|destructured|shorthand)",
		[]string{"assigned", "destructured", "shorthand"},
	},
	{
		"Let",
		"list.Flags&ast.NodeFlagsBlockScoped != ast.NodeFlagsConst",
		"list.Flags&ast.NodeFlagsBlockScoped == 0",
		"TestKindAliasFallbacksKeepFamilyOne/let",
		[]string{"let"},
	},
}

func kindAliasMutantBinary(test *testing.T, m kindAliasMutation) string {
	test.Helper()
	return buildcache.GoTestMutated(
		test,
		"",
		"kind-alias-"+m.name+".test",
		"./internal/lower",
		nil,
		[]buildcache.Mutation{{File: "internal/lower/enum_tag_kind_alias.go", Before: m.before, After: m.after}},
	)
}
func TestProduct_KindAliasInitializerMutant(test *testing.T) {
	test.Parallel()
	kindAliasMutantBinary(test, kindAliasMutations[0])
}
func TestProduct_KindAliasRunsFirstMutant(test *testing.T) {
	test.Parallel()
	kindAliasMutantBinary(test, kindAliasMutations[1])
}
func TestProduct_KindAliasRewrittenMutant(test *testing.T) {
	test.Parallel()
	kindAliasMutantBinary(test, kindAliasMutations[2])
}
func TestProduct_KindAliasLetMutant(test *testing.T) {
	test.Parallel()
	kindAliasMutantBinary(test, kindAliasMutations[3])
}

func TestKindAliasMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, m := range kindAliasMutations {
		test.Run(m.name, func(test *testing.T) {
			test.Parallel()
			binary := kindAliasMutantBinary(test, m)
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
				test.Fatalf("%s alias mutant missed %s: %v\n%s\n%s", m.name, m.pin, captureError, stdout, stderr)
			}
			for _, row := range m.rows {
				if !strings.Contains(string(stdout), "kind-alias fallback "+row+" was recognized") {
					test.Fatalf("%s alias mutant missed %s:\n%s", m.name, row, stdout)
				}
			}
			test.Logf("%s alias mutant caught by %s:\n%s", m.name, m.pin, stdout)
		})
	}
}
