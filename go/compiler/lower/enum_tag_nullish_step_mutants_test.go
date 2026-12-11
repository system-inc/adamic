package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Each mutant of enum_tag_walk_nullish_step.go and the pin rows it must turn red. The false side's
// exactness (after is before's nullish part and nothing else) has no mutant: under the walk it can't
// be the only guard. A proving step before a false side has already removed undefined and null, so
// before holds none there, and with no proving step before it, the first read after that false side
// has no proof of its own and is refused (enumTagRefinementProven's proved == 0). It stays as the
// ruling's own words, so the rule holds if the walk's proof count ever changes.
type nullishStepMutation struct {
	name, before, after, pin string
	rows                     []string
}

var nullishStepMutations = []nullishStepMutation{
	// The true side outside the local tests asks proves again, as before U8.
	{
		"Local",
		"if walk.tests == nil || walk.inLocalTests(at) {",
		"if true {",
		"TestEnumTagNullishStepLowers",
		[]string{"early_return,_then_the_read_re-tested", "a_resetting_call_before_the_re-test"},
	},
	// The non-null step outside the local tests counts a proof, as proves would count it: firstProof
	// moves back to the early return, and codeBetween then sees the call in its test.
	{
		"Proves",
		"\t\treturn true, true\n\t}\n\tif before.Flags()",
		"\t\twalk.proved++\n\t\tif at != nil && (walk.firstProof < 0 || at.Pos() < walk.firstProof) {\n\t\t\twalk.firstProof = at.Pos()\n\t\t}\n\t\treturn true, true\n\t}\n\tif before.Flags()",
		"TestEnumTagNullishStepLowers",
		[]string{"early_return,_then_the_read_re-tested", "a_resetting_call_before_the_re-test"},
	},
	// The false-side arm gone: a falsy test's false side refuses, as before U8.
	{
		"FalseSide",
		"\tif before.Flags()&checker.TypeFlagsUnion == 0 {\n",
		"\tif true {\n",
		"TestEnumTagNullishStepLowers",
		[]string{"early_return,_then_the_read_re-tested", "ternary_chain", "a_resetting_call_before_the_re-test"},
	},
}

func nullishStepMutantBinary(test *testing.T, mutation nullishStepMutation) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"nullish-step-"+mutation.name+".test",
		"./go/compiler/lower",
		nil,
		[]build_cache.Mutation{
			{File: "go/compiler/lower/enum_tag_walk_nullish_step.go", Before: mutation.before, After: mutation.after},
		},
	)
}
func TestProduct_NullishStepLocalMutant(test *testing.T) {
	test.Parallel()
	nullishStepMutantBinary(test, nullishStepMutations[0])
}
func TestProduct_NullishStepProvesMutant(test *testing.T) {
	test.Parallel()
	nullishStepMutantBinary(test, nullishStepMutations[1])
}
func TestProduct_NullishStepFalseSideMutant(test *testing.T) {
	test.Parallel()
	nullishStepMutantBinary(test, nullishStepMutations[2])
}

func TestNullishStepMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, nullishStepMutation := range nullishStepMutations {
		test.Run(nullishStepMutation.name, func(test *testing.T) {
			test.Parallel()
			binary := nullishStepMutantBinary(test, nullishStepMutation)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+nullishStepMutation.pin+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf(
					"%s mutant missed %s: %v\n%s\n%s",
					nullishStepMutation.name,
					nullishStepMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range nullishStepMutation.rows {
				if !strings.Contains(string(stdout), "--- FAIL: "+nullishStepMutation.pin+"/"+row+" ") {
					test.Fatalf(
						"%s mutant left %s/%s green:\n%s",
						nullishStepMutation.name,
						nullishStepMutation.pin,
						row,
						stdout,
					)
				}
			}
			test.Logf("%s mutant caught by %s", nullishStepMutation.name, nullishStepMutation.pin)
		})
	}
}
