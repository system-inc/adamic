package lower

import (
	"slices"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// reachShapesPrefilterSource declares the types the shapes road's prefilter pins read. View requires visible and
// extra; Actual holds both, and a hidden field that reaches Target; Far holds visible and not extra; Callable holds
// visible and not extra, and has a call signature, so the names can't judge it; ExtraOne and ExtraTwo hold extra and
// not visible, so beside them visible is the rarer of a View's names, and shapeCandidates, which reads the rarest
// required name's shapes, hands the road Far or Callable; inner is a generic mapped type, whose names the checker reads
// through its constraint.
const reachShapesPrefilterSource = `interface View { visible: number; extra: string }
interface Target { target: true }
interface Actual { visible: number; extra: string; hidden: Target }
interface Far { visible: number; zone: boolean; hidden: Target }
interface Callable { (): number; visible: number; hidden: Target }
interface ExtraOne { extra: string; one: number }
interface ExtraTwo { extra: string; two: number }
function wrap<T>(value: T): T {
	let inner!: { readonly [K in keyof T]: T[K] };
	console.log(typeof inner);
	return value;
}
declare const view: View;
declare const target: Target;
declare const actual: Actual;
declare const far: Far;
declare const callable: Callable;
declare const extraOne: ExtraOne;
declare const extraTwo: ExtraTwo;
`

// reachShapesPrefilterLinks is reachLinks of node's type with shapes as the finder's shapes, and how many times the
// shapes road asked the checker.
func reachShapesPrefilterLinks(t *testing.T, node string, shapes ...string) ([]cycleNode, map[string]*checker.Type, *cycleFinder, int) {
	t.Helper()
	f, types := cycleIndexTypes(t, reachShapesPrefilterSource)
	for _, name := range append([]string{node}, shapes...) {
		if types[name] == nil {
			t.Fatalf("the source declares no %s", name)
		}
	}
	for _, name := range shapes {
		f.shapes = append(f.shapes, types[name])
	}
	links := f.reachLinks(cycleNode{proven: types[node]})
	return links, types, f, f.shapeAsks
}

// A shape mayBeSeenAs says no to, Far as a View, which lacks the extra a View requires, is never asked of the checker
// and never linked, though shapeCandidates hands it to the road, and the checker refuses it too, so the reach is what
// it was (wall 11 on #wavembw).
func TestReachShapesPrefilterLeavesADroppedPairOut(t *testing.T) {
	t.Parallel()
	links, types, f, asks := reachShapesPrefilterLinks(t, "view", "far", "extraOne", "extraTwo")
	if !slices.Contains(f.shapeCandidates(types["view"]), types["far"]) {
		t.Fatal("shapeCandidates doesn't hand the road Far, so the prefilter drops nothing here")
	}
	if f.l.checker.IsTypeAssignableTo(types["far"], types["view"]) {
		t.Fatal("the checker takes a Far as a View, so the dropped pair pins nothing")
	}
	if asks != 0 {
		t.Errorf("the shapes road asked the checker %d times of a pair mayBeSeenAs refuses, want none", asks)
	}
	if slices.Contains(links, cycleNode{proven: types["far"]}) {
		t.Error("View's links hold Far, which can't be seen as a View")
	}
}

// A shape mayBeSeenAs lets through, Actual as a View, is asked of the checker, which takes it, and linked, so what
// Actual holds is reached from a View. Mutant (reach-shapes-prefilter.mutants.md, A): the prefilter always answering
// no, and View no longer reaches Target.
func TestReachShapesPrefilterKeepsARelatedPair(t *testing.T) {
	t.Parallel()
	links, types, f, asks := reachShapesPrefilterLinks(t, "view", "actual")
	if asks != 1 {
		t.Errorf("the shapes road asked the checker %d times of Actual as a View, want once", asks)
	}
	if !slices.Contains(links, cycleNode{proven: types["actual"]}) {
		t.Fatal("View's links don't hold Actual, which the checker takes as a View")
	}
	if !f.reaches(types["view"], cycleNode{proven: types["target"]}) {
		t.Error("a View doesn't reach the Target an Actual seen as one holds")
	}
}

// mayBeSeenAs fails closed: a pair it can't read by its names answers maybe, and the checker is asked as before. A
// generic mapped node, inner, has no names to require, so Far is asked as one; a callable shape, Callable, lacks a
// View's extra, which would be a no were it plain, and is asked too. The checker refuses both here, so neither is
// linked.
func TestReachShapesPrefilterAsksWhatItCantRead(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, node, shape string
		others            []string
	}{
		{"a generic mapped node", "inner", "far", nil},
		{"a callable shape", "view", "callable", []string{"extraOne", "extraTwo"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			links, types, f, asks := reachShapesPrefilterLinks(t, row.node, append([]string{row.shape}, row.others...)...)
			if !slices.Contains(f.shapeCandidates(types[row.node]), types[row.shape]) {
				t.Fatalf("shapeCandidates doesn't hand the road %s, so nothing here is asked", row.shape)
			}
			if !f.mayBeSeenAs(types[row.shape], types[row.node]) {
				t.Fatalf("mayBeSeenAs(%s, %s) answers no, want maybe", f.l.checker.TypeToString(types[row.shape]), f.l.checker.TypeToString(types[row.node]))
			}
			if asks != 1 {
				t.Errorf("the shapes road asked the checker %d times, want once: what mayBeSeenAs can't read, the checker decides", asks)
			}
			linked := slices.Contains(links, cycleNode{proven: types[row.shape]})
			if assignable := f.l.checker.IsTypeAssignableTo(types[row.shape], types[row.node]); linked != assignable {
				t.Errorf("linked %t, but the checker answers %t", linked, assignable)
			}
		})
	}
}

// A program whose types the prefilter drops pairs among lowers and agrees with Node (wall 11 on #wavembw).
func TestReachShapesPrefilterProgramAgrees(t *testing.T) {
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
