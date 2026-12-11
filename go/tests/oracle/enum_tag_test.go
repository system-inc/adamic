package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// tsc's node shape compiles: kind tells the members apart, and the open flags field every member
// shares the same type of rests no refinement (#drwm5pj). Mutant: sharedByEveryMember returning
// false, which refuses it as an open enum tag.
func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/enum_tag_passenger.a", true, false})
	// A union whose tag can lie, refined only by steps its incoming types prove: a field compared
	// directly, a switch on it, a null test, an unrelated condition, and a comparison after one
	// member is left (#drwm5pj part 1). Mutant: enumTagRefinementProven returning false refuses it.
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/enum_tag_flow_admitted.a", true, false})
	// A typed local written before its test, const node: Node = make(), leaves the declared union,
	// so the kind test is the only step that narrows. Mutant: every assignment to the reference
	// refusing, as part 1 had it, refuses this.
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/enum_tag_flow_typed_local.a", true, false})
}

// A refinement by a tag that can't prove the layout is refused. An open numeric enum tag is
// refused wherever the refinement lands: on an intersection member, on a smaller union of members,
// and when the union's other member is an intersection. Tags from two enums that share a value
// are refused too. Each program prints text1 on Node, and main's native build printed 1, reading
// the string payload as the number its refined type promised. Each program's whole diagnostic is
// pinned in its .refused file. Mutants: enumRefusal counting and refining only plain object types,
// as it did, lowers the first three; enumTagsShareValue returning false lowers both cross_enum
// programs; keeping only the first enum seen for a value lowers cross_enum_union;
// sharedByEveryMember passing over intersection members lowers shared_beside_intersection.
// The other eight are part 1's walk (#drwm5pj): a refinement is admitted only when every step
// that narrowed it is a recognized comparison its incoming type proves. alias, destructured,
// const_key, switch_true, optional and getter_tag are steps it doesn't recognize; join reaches the
// read on a kind path that proves the layout and an alias path that doesn't; sequential narrows by
// kind and then by an open tag. Mutants: a step the walk doesn't recognize passing lowers the six,
// and all but getter_tag then print 1 natively where Node prints text1; a recognized comparison
// passing without judging its incoming type lowers sequential, intersection, subset_union,
// intersection_member, shared_beside_intersection and both cross_enum programs; a label walking
// only its first path lowers join, which then prints 1. assignment narrows the union to what
// was assigned, a step the walk doesn't recognize; a narrowing assignment counted as proof lowers it.
// predicate and predicate_literal are type predicates whose bodies compare an open enum tag, and
// filter and find believe them, so no refinement at the caller is there to refuse (#9xam9ds). Each
// prints text1 on Node. Mutants: the tag verifier taking the comparison without asking the
// parameter's union lowers predicate, a comparison with Kind.A, and main's native build stopped at
// a.value, a string where A promised a number; the flow proof doing so lowers predicate_literal, a
// comparison with 1 the checker narrows by, which then prints 1 natively.
// Ruling: Adamic.md#enums.tag-layout-proof.
func TestEnumTagRefinementsAreRefused(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/enum_tag_refused"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".a") {
			continue
		}
		programs++
		path := directory + "/" + name
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, absolute)
			var refused *lower.Refused
			if !errors.As(loweredError, &refused) {
				test.Fatalf("want a refusal, got %v", loweredError)
			}
			expected, readError := os.ReadFile(strings.TrimSuffix(absolute, ".a") + ".refused")
			if readError != nil {
				test.Fatal(readError)
			}
			got := strings.ReplaceAll(refused.Error(), strings.TrimSuffix(absolute, path), "")
			if got != strings.TrimSpace(string(expected)) {
				test.Fatalf("diagnostic: got %q, want %q", got, strings.TrimSpace(string(expected)))
			}
		})
	}
	if programs != 17 {
		test.Fatalf(
			"%d programs in %s, want 17: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
