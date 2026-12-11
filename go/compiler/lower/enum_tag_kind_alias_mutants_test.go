package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

type kindAliasMutation struct {
	name, before, after, pin string
	rows                     []string
}

var kindAliasMutations = []kindAliasMutation{
	{
		"Initializer",
		"return walk.fieldRead(variable.Initializer)",
		"return ast.SkipParentheses(variable.Initializer).Name().Text()",
		"TestKindAliasFallbacksKeepFamilyOne/(other_reference|getter)",
		[]string{"other_reference", "getter"},
	},
	{
		"RunsFirst",
		"||\n\t\t!kindAliasRunsFirst(list.Parent, statement) {",
		"|| false && !kindAliasRunsFirst(list.Parent, statement) {",
		"TestKindAliasFallbacksKeepFamilyOne/(after|other_function|loop)",
		[]string{"after", "other_function", "loop"},
	},
	{
		"Rewritten",
		"if walk.kindAliasRewritten(",
		"if false && walk.kindAliasRewritten(",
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

func kindAliasMutantBinary(test *testing.T, mutation kindAliasMutation) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"kind-alias-"+mutation.name+".test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{
			{File: "go/compiler/lower/enum_tag_walk_kind_alias.go", Before: mutation.before, After: mutation.after},
		},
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
	for _, kindAliasMutation := range kindAliasMutations {
		test.Run(kindAliasMutation.name, func(test *testing.T) {
			test.Parallel()
			binary := kindAliasMutantBinary(test, kindAliasMutation)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+strings.ReplaceAll(kindAliasMutation.pin, "/", "$/^")+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf(
					"%s alias mutant missed %s: %v\n%s\n%s",
					kindAliasMutation.name,
					kindAliasMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range kindAliasMutation.rows {
				if !strings.Contains(string(stdout), "kind-alias fallback "+row+" was recognized") {
					test.Fatalf("%s alias mutant missed %s:\n%s", kindAliasMutation.name, row, stdout)
				}
			}
			test.Logf("%s alias mutant caught by %s:\n%s", kindAliasMutation.name, kindAliasMutation.pin, stdout)
		})
	}
}
