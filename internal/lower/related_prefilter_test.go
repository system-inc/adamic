package lower

import (
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// relatedPrefilterSource declares the types deriveRelated's prefilter pins read. View requires visible and extra;
// Actual holds both, and a hidden field; Far holds visible and not extra, and View holds neither zone nor hidden, so
// neither holds the other's required names; Box's static side is constructable, so the names can't judge it, and it
// lacks a View's extra while a View lacks its prototype; inner is a generic mapped type, whose names the checker reads
// through its constraint.
const relatedPrefilterSource = `interface View { visible: number; extra: string }
interface Target { target: true }
interface Actual { visible: number; extra: string; hidden: Target }
interface Far { visible: number; zone: boolean; hidden: Target }
class Box { static visible = 1 }
function wrap<T>(value: T): T {
	let inner!: { readonly [K in keyof T]: T[K] };
	console.log(typeof inner);
	return value;
}
declare const view: View;
declare const actual: Actual;
declare const far: Far;
declare const box: typeof Box;
`

// relatedPrefilterTypes is a finder over relatedPrefilterSource and its declared types, each name checked.
func relatedPrefilterTypes(t *testing.T, names ...string) (*cycleFinder, map[string]*checker.Type) {
	t.Helper()
	f, types := cycleIndexTypes(t, relatedPrefilterSource)
	for _, name := range names {
		if types[name] == nil {
			t.Fatalf("the source declares no %s", name)
		}
	}
	return f, types
}

// A plain pair mayShareAllocation refuses, Far and View, neither holding the other's required names, is answered
// unrelated with no ask of the checker, and the checker refuses it both ways too, so related is what it was (wall 11
// on #wavembw).
func TestRelatedPrefilterAnswersARefusedPairWithNoAsk(t *testing.T) {
	t.Parallel()
	f, types := relatedPrefilterTypes(t, "view", "far")
	if f.related(types["view"], types["far"]) {
		t.Error("related takes a Far and a View as one allocation, which the checker refuses both ways")
	}
	if f.relatedAsks != 0 {
		t.Errorf("deriveRelated asked the checker %d times of a pair mayShareAllocation refuses, want none", f.relatedAsks)
	}
	if f.mayShareAllocation(types["view"], types["far"]) {
		t.Fatal("mayShareAllocation relates Far and View, so the pair pins nothing")
	}
	if f.l.checker.IsTypeAssignableTo(types["far"], types["view"]) || f.l.checker.IsTypeAssignableTo(types["view"], types["far"]) {
		t.Fatal("the checker relates Far and View, so the refused pair pins nothing")
	}
}

// A pair mayShareAllocation lets through, Actual and View, is asked of the checker, which takes an Actual as a View,
// and answered related, so an Actual reaches a View. Mutant (related-prefilter.mutants.md, A): the prefilter always
// answering no, and related refuses the pair the checker relates.
func TestRelatedPrefilterKeepsARelatedPair(t *testing.T) {
	t.Parallel()
	f, types := relatedPrefilterTypes(t, "view", "actual")
	if !f.related(types["view"], types["actual"]) {
		t.Fatal("related doesn't take an Actual and a View as one allocation, which the checker relates")
	}
	if f.relatedAsks != 1 {
		t.Errorf("deriveRelated asked the checker %d times of Actual and View, want once", f.relatedAsks)
	}
	if !f.reaches(types["actual"], cycleNode{proven: types["view"]}) {
		t.Error("an Actual doesn't reach a View, which it can be seen as")
	}
}

// mayShareAllocation fails closed: a pair it can't read by its names answers maybe, and the checker is asked as
// before. A generic mapped type, inner, has no names to require, so it's asked beside Far; Box's static side, which a
// program with static storage doesn't take as a function, is constructable, and lacks a View's extra, which would be a
// no were it plain, and is asked too. A type with a call signature never reaches the prefilter: deriveRelated answers
// it unrelated first, as a function's type.
func TestRelatedPrefilterFailsClosedOnWhatItCantRead(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, one, other string
	}{
		{"a generic mapped type", "inner", "far"},
		{"a constructable type", "box", "view"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			f, types := relatedPrefilterTypes(t, row.one, row.other)
			// A static side is a function's type to the finder unless the program has static storage.
			f.l.staticGlobals = map[*ast.Symbol]int{types["box"].Symbol(): 0}
			if f.isFunction(types[row.one]) || f.isFunction(types[row.other]) {
				t.Fatalf("the finder takes %s or %s as a function's type, so deriveRelated never reaches the prefilter", f.l.checker.TypeToString(types[row.one]), f.l.checker.TypeToString(types[row.other]))
			}
			related := f.related(types[row.one], types[row.other])
			if f.relatedAsks != 1 {
				t.Errorf("deriveRelated asked the checker %d times, want once: what mayShareAllocation can't read, the checker decides", f.relatedAsks)
			}
			if !f.mayShareAllocation(types[row.one], types[row.other]) {
				t.Fatalf("mayShareAllocation(%s, %s) answers no, want maybe", f.l.checker.TypeToString(types[row.one]), f.l.checker.TypeToString(types[row.other]))
			}
			if assignable := f.l.checker.IsTypeAssignableTo(types[row.one], types[row.other]) || f.l.checker.IsTypeAssignableTo(types[row.other], types[row.one]); related != assignable {
				t.Errorf("related %t, but the checker answers %t", related, assignable)
			}
		})
	}
}

// A program whose types the prefilter drops pairs among lowers and agrees with Node (wall 11 on #wavembw).
func TestRelatedPrefilterProgramAgrees(t *testing.T) {
	t.Parallel()
	lowersAndAgreesWithNode(t, `interface View { visible: number; extra: string }
interface Target { target: boolean }
interface Actual { visible: number; extra: string; hidden: Target }
interface Far { visible: number; zone: boolean; hidden: Target }
const actual: Actual = { visible: 1, extra: "e", hidden: { target: true } };
const far: Far = { visible: 2, zone: true, hidden: { target: false } };
const view: View = actual;
console.log(String(view.visible) + view.extra + String(far.visible) + String(far.zone) + String(actual.hidden.target) + String(far.hidden.target));
`)
}
