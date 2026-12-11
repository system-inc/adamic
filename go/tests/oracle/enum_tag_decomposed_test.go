package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A numeric enum holds any number, so a whole open Kind, or two or more of its members (what excluding
// one by !== leaves), reaches a discriminated union's tag slots only by tsc decomposing the union: each
// member it's built as promises one literal the value may not hold, and a switch's never read past them
// traps on valid input (#egmxf20). Every road is refused as an enum member slot, in .a and .ts alike, at
// the value written into the slot: a literal's property, a shorthand, a literal nested in another, an
// optional field's member, an array's element, two of three members (memberLiteralSlotWidened), and a
// variable bound to a literal, which no one member takes (widened's union arm). Mutants:
// openEnumTagDecomposed's check dropped from memberLiteralSlotWidened lowers the literal roads; dropped
// from widened's union arm, the variable lowers.
func TestEnumTagDecomposedIsRefused(test *testing.T) {
	test.Parallel()
	for name, position := range map[string]string{
		"literal":   "24:26",
		"shorthand": "23:20",
		"nested":    "26:35",
		"variable":  "25:18",
		"optional":  "24:20",
		"excluded":  "22:25",
		"array":     "23:37",
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(name+extension, func(test *testing.T) {
				test.Parallel()
				path, absolutePathError := filepath.Abs(
					filepath.Join(repository, "go/tests/oracle/testdata/enum_tag_decomposed", name+extension),
				)
				if absolutePathError != nil {
					test.Fatal(absolutePathError)
				}
				_, loweredError := lowered(test, path)
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) ||
					!strings.Contains(loweredError.Error(), "enum member slot") ||
					!strings.Contains(loweredError.Error(), name+extension+":"+position+":") {
					test.Fatalf(
						"want an enum member slot refused at %s%s:%s, got %v",
						name,
						extension,
						position,
						loweredError,
					)
				}
			})
		}
	}
}

// What stays open: one member literal written into its own slot, a slot typed the whole Kind taking the
// open value, a literal another member takes whole beside a member with a literal slot (control_mixed:
// the literal isn't built as that member, so its slot promises nothing; memberLiteralSlotWidened's
// takenWhole), and the open value compared by === with one member before it's written (control_narrowed:
// the program's own comparison of a const local proves the member, enumComparedMember, #snypn8c c3). Each
// lowers and agrees with Node on the JavaScript backend and natively under the leak check.
func TestEnumTagDecomposedControlsAgreeWithNode(test *testing.T) {
	test.Parallel()
	for name, stdout := range map[string]string{
		"control_literal":  "circle 1 square 20 7\n",
		"control_whole":    "tagged 7 2 tagged 7 3 named x\n",
		"control_mixed":    "7 7 0\n",
		"control_narrowed": "circle 1 open 7\n",
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(name+extension, func(test *testing.T) {
				test.Parallel()
				path, absolutePathError := filepath.Abs(
					filepath.Join(repository, "go/tests/oracle/testdata/enum_tag_decomposed", name+extension),
				)
				if absolutePathError != nil {
					test.Fatal(absolutePathError)
				}
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatal(loweredError)
				}
				truth := onNode(test, path)
				if truth.exitCode != 0 || string(truth.stdout) != stdout {
					test.Fatalf(
						"Node must print %q: exit %d, stdout %q, stderr %q",
						stdout,
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				backend := onJavaScriptBackend(test, program)
				if diff := disagreement(truth, backend); diff != "" {
					test.Fatalf(
						"javascript: %s; backend stdout %q stderr %q exit %d",
						diff,
						backend.stdout,
						backend.stderr,
						backend.exitCode,
					)
				}
				actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
				if leaked != "" {
					test.Fatalf("leaks: %s", leaked)
				}
				if comparable {
					if diff := disagreement(truth, actual); diff != "" {
						test.Fatalf(
							"native: %s; stdout %q stderr %q exit %d",
							diff,
							actual.stdout,
							actual.stderr,
							actual.exitCode,
						)
					}
				}
			})
		}
	}
}
