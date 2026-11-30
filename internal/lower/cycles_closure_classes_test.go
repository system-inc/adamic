package lower

import (
	"reflect"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// closureClassesFixture is a finder over source whose function values are the named types, in order, each
// capturing a local of its own: value index i captures local i, which is cell i+1.
func closureClassesFixture(t *testing.T, source string, values ...string) (*cycleFinder, map[string]*checker.Type) {
	t.Helper()
	f, types := cycleIndexTypes(t, source)
	for _, name := range values {
		if types[name] == nil {
			t.Fatalf("the source declares no %s", name)
		}
	}
	l := f.l
	l.localTypes = map[int]*checker.Type{}
	for index, name := range values {
		l.result.Locals = append(l.result.Locals, ir.Local{Name: name + "Held", Function: -1, Captured: true})
		l.localTypes[index] = types["count"]
		l.result.Functions = append(l.result.Functions, ir.Function{Environment: []int{index}})
		l.closureRecords = append(l.closureRecords, closureRecord{proven: types[name], function: index})
	}
	return f, types
}

// closureClassesIdenticalSource declares two arrows of one shape, first and second, each a type of its own, and a
// function type they're both assignable to.
const closureClassesIdenticalSource = `declare const count: number;
const first = (value: number): number => value + count;
const second = (value: number): number => value * count;
declare const target: (value: number) => number;
`

// Two capturing arrows of one shape, each its own type, are one class, so relating them to a function type asks
// the checker once, and both values' cells link, in closureRecords' order (wall 11 on #wavembw).
func TestClosureClassesAskIdenticalClosuresOnce(t *testing.T) {
	t.Parallel()
	f, types := closureClassesFixture(t, closureClassesIdenticalSource, "first", "second")
	if types["first"] == types["second"] {
		t.Fatal("the two arrows share one type, so nothing here is classed")
	}
	links := f.closureLinksTo(types["target"])
	if f.closureQueries != 1 {
		t.Errorf("relating two arrows of one shape to %s asked %d queries, want 1", f.l.checker.TypeToString(types["target"]), f.closureQueries)
	}
	if want := []cycleNode{{cell: 1}, {cell: 2}}; !reflect.DeepEqual(links, want) {
		t.Errorf("links: got %v, want %v", links, want)
	}
	if perRecord := closureLinksPerRecord(f.l, types["target"]); !reflect.DeepEqual(links, perRecord) {
		t.Errorf("links: classed %v, per value %v", links, perRecord)
	}
}

// closureClassesMethodSource declares a method's type, method, and a function type of the same parameters and
// return, plain, which the checker holds identical, and a rest arrow, rest, assignable to the method's type, whose
// parameters relate bivariantly, and not to the function type, whose parameters relate strictly (head 1's shape,
// count_types_classes.go and internal/oracle/testdata/arguments_length_no_reader.a).
const closureClassesMethodSource = `declare const count: number;
interface View { read(value?: number): string }
declare const method: View["read"];
declare const plain: (value?: number) => string;
const rest = (...items: number[]): string => items.join(",") + count;
`

// A method-typed proven and a function-typed proven of one shape are two classes, so each gets its own answer: the
// rest arrow's cell links from the method's type and not from the function type, related in either order. Mutant
// (closure-link-classes.mutants.md, A): the class key reduced to TypeToString, the two share one class, and the
// second related takes the first's answer.
func TestClosureClassesKeepMethodApartFromFunction(t *testing.T) {
	t.Parallel()
	for _, order := range [][]string{{"method", "plain"}, {"plain", "method"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			t.Parallel()
			f, types := closureClassesFixture(t, closureClassesMethodSource, "rest")
			check := f.l.checker
			// Without identity the classing would never merge them, and without the relation telling them apart a
			// merge would answer rightly, so either way this test would prove nothing.
			if !checker.Checker_isTypeIdenticalTo(check, types["method"], types["plain"]) {
				t.Fatalf("the checker doesn't hold %s identical to %s", check.TypeToString(types["method"]), check.TypeToString(types["plain"]))
			}
			if !check.IsTypeAssignableTo(types["rest"], types["method"]) || check.IsTypeAssignableTo(types["rest"], types["plain"]) {
				t.Fatalf("%s isn't assignable to the method's type and not to the function type, so nothing tells the two apart", check.TypeToString(types["rest"]))
			}
			want := map[string][]cycleNode{"method": {{cell: 1}}, "plain": {}}
			for _, name := range order {
				links := f.closureLinksTo(types[name])
				if !reflect.DeepEqual(links, want[name]) {
					t.Errorf("links to %s (%s): got %v, want %v", name, check.TypeToString(types[name]), links, want[name])
				}
			}
			if f.closureProvenClass[types["method"]] == f.closureProvenClass[types["plain"]] {
				t.Errorf("the method's type and the function type share class %d", f.closureProvenClass[types["method"]])
			}
		})
	}
}

// With closureLinksCompare set, closureLinksTo asks every closure type against proven beside its class answers and
// panics where one differs: over the closure group programs, TestClosureArmRelatesEachCapturingTypeOnce's values and
// TestClosureArmMatchesThePerValueArm's lowered program, and the two programs above, nothing differs.
// Not parallel: closureLinksCompare reaches every lowering in the package while it's set.
func TestClosureClassesCompareWithEveryPair(t *testing.T) {
	closureLinksCompare.Store(true)
	defer closureLinksCompare.Store(false)
	compared := func(t *testing.T, f *cycleFinder, provens ...*checker.Type) {
		t.Helper()
		for _, proven := range provens {
			func() {
				defer func() {
					if failure := recover(); failure != nil {
						t.Errorf("%v", failure)
					}
				}()
				f.closureLinksTo(proven)
			}()
		}
	}
	t.Run("the closure arm's values", func(t *testing.T) {
		f, types := closureArmFixture(t)
		compared(t, f, types["one"], types["other"], types["none"])
	})
	t.Run("the closure arm's program", func(t *testing.T) {
		var lowered *lowering
		func() {
			defer func() {
				if failure := recover(); failure != nil {
					t.Fatalf("lowering the program: %v", failure)
				}
			}()
			lowered, _ = closureArmProgram(t)
		}()
		provens := []*checker.Type{}
		for _, closure := range lowered.closureRecords {
			provens = append(provens, closure.proven)
		}
		compared(t, &cycleFinder{l: lowered}, provens...)
	})
	t.Run("two arrows of one shape", func(t *testing.T) {
		f, types := closureClassesFixture(t, closureClassesIdenticalSource, "first", "second")
		compared(t, f, types["target"], types["first"], types["second"])
	})
	t.Run("a method's type and a function type", func(t *testing.T) {
		f, types := closureClassesFixture(t, closureClassesMethodSource, "rest")
		compared(t, f, types["method"], types["plain"], types["rest"])
	})
}
