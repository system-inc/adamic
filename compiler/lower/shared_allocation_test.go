package lower

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/compiler/load"
)

// sharedAllocationSource declares one value of each type mayShareAllocation's pins read. Far is the plain type most
// rows are held against: it shares no name with any of them, so each holds a required name Far lacks and lacks Far's
// zone.
const sharedAllocationSource = `interface Plain { kind: number; name: string }
interface Sub extends Plain { extra: number }
interface Other { size: number; weight: number }
interface Far { zone: boolean }
interface Lengthy { length: number }
interface NodeLike { kind: number; parent: NodeLike | undefined }
interface Optional { note?: string; extra?: number }
interface AlsoOptional { label?: string }
interface Printable { toString(): string }
interface Indexed { [key: string]: number; count: number }
interface Callable { (): number; size: number }
interface Constructable { new (): Plain; size: number }
interface Box<T> { inner: T }
type Mapped = { readonly [K in keyof Other]: Other[K] };
type Mutable<T> = { -readonly [K in keyof T]: T[K] };
function wrap<T>(value: T): T {
	let inner!: { readonly [K in keyof T]: T[K] };
	console.log(typeof inner);
	return value;
}
declare const plain: Plain;
declare const sub: Sub;
declare const other: Other;
declare const far: Far;
declare const lengthy: Lengthy;
declare const nodeLike: NodeLike;
declare const nodes: NodeLike[];
declare const optional: Optional;
declare const alsoOptional: AlsoOptional;
declare const printable: Printable;
declare const either: Plain | Other;
declare const both: Plain & Other;
declare const indexed: Indexed;
declare const callable: Callable;
declare const constructable: Constructable;
declare const box: Box<number>;
declare const mapped: Mapped;
declare const mutable: Mutable<Plain>;
declare const partial: Partial<Plain>;
declare const picked: Pick<Plain, "kind">;
declare const frozen: Readonly<Plain>;
declare const map: Map<string, number>;
declare const error: Error;
declare const text: string;
declare const unit: "unit";
`

// sharedAllocationChecked is the checker's own answer for a pair, as deriveRelated reads one (each by its
// relatedShape, assignable either way), asked of IsTypeAssignableTo so a function's type is read too.
func sharedAllocationChecked(finder *cycleFinder, one, other *checker.Type) bool {
	oneShape, otherShape := finder.lowering.relatedShape(one), finder.lowering.relatedShape(other)
	return finder.lowering.checker.IsTypeAssignableTo(oneShape, otherShape) ||
		finder.lowering.checker.IsTypeAssignableTo(otherShape, oneShape)
}

// The finder's own relation for selection fails closed on every type it can't read by its names, and cuts only a
// pair the checker never relates (#nxb3xh1 head 6, Compiler's condition 1 and her ruling at 14:16). Each row holds
// mayShareAllocation's answer, both ways, beside the checker's own: a row it cuts is one the checker refuses both
// ways and deriveRelated refuses, and a row it relates names whether the checker does too, so the pins read the
// checker, not our reading of it. Primitives and literals are related, failing closed, never judged by an empty
// property list; unions and intersections are related, never judged as one object; Printable, whose one required
// name is the global Object type's toString, is related to every type here, as the checker relates them. The
// relation never asks the checker's relation; the test does, to hold it to the checker.
func TestMayShareAllocationFailsClosed(test *testing.T) {
	test.Parallel()
	finder, types := cycleIndexTypes(test, sharedAllocationSource)
	for _, row := range []struct {
		name, one, other string
		want, checked    bool
	}{
		{"a union", "either", "far", true, false},
		{"an intersection", "both", "far", true, false},
		{"a callable", "callable", "far", true, false},
		{"a constructable", "constructable", "far", true, false},
		{"a generic mapped type, inside a generic function", "inner", "far", true, false},
		{"a mapped type that isn't generic, cut", "mapped", "far", false, false},
		{"Mutable<Plain>, cut", "mutable", "far", false, false},
		{"Partial<Plain>, all optional, related", "partial", "far", true, false},
		{"Partial<Plain> beside Plain", "partial", "plain", true, true},
		{"Pick<Plain, kind>, cut where kind is missing", "picked", "other", false, false},
		{"Readonly<Plain> beside Plain", "frozen", "plain", true, true},
		{"a primitive", "text", "lengthy", true, true},
		{"a primitive against a type it shares no name with", "text", "far", true, false},
		{"a literal", "unit", "lengthy", true, true},
		{"an index signature, cut", "indexed", "far", false, false},
		{"a concrete reference, Node[] against a plain Node-like, cut", "nodes", "nodeLike", false, false},
		{"a generic reference instantiated, cut", "box", "far", false, false},
		{"a lib type, an Error, cut", "error", "far", false, false},
		{"a lib type, a Map, cut", "map", "far", false, false},
		{"a plain pair, each holding a required name the other lacks, cut", "plain", "other", false, false},
		{"a plain pair, the far one, cut", "plain", "far", false, false},
		{"a plain pair with only optional names", "optional", "alsoOptional", true, false},
		{"a plain type with only optional names beside one with required names", "optional", "plain", true, false},
		{"a plain pair, one holding every required name of the other", "sub", "plain", true, true},
		{"the same type", "far", "far", true, true},
	} {
		// Not parallel: the subtests ask the parent's one cycle finder, whose relation cache and checker answer one
		// goroutine at a time.
		test.Run(row.name, func(test *testing.T) {
			one, other := types[row.one], types[row.other]
			if one == nil || other == nil {
				test.Fatalf("the source declares no %s or no %s", row.one, row.other)
			}
			if got, back := finder.mayShareAllocation(
				one,
				other,
			), finder.mayShareAllocation(other, one); got != row.want || back != row.want {
				test.Fatalf(
					"mayShareAllocation(%s, %s) = %t, and the other way %t, want %t",
					finder.lowering.checker.TypeToString(one),
					finder.lowering.checker.TypeToString(other),
					got,
					back,
					row.want,
				)
			}
			if checked := sharedAllocationChecked(finder, one, other); checked != row.checked {
				test.Fatalf(
					"the checker relates %s and %s: %t, the row says %t",
					finder.lowering.checker.TypeToString(one),
					finder.lowering.checker.TypeToString(other),
					checked,
					row.checked,
				)
			}
			if !row.want && finder.deriveRelated(one, other) {
				test.Fatalf(
					"mayShareAllocation cut %s from %s, which deriveRelated relates",
					finder.lowering.checker.TypeToString(one),
					finder.lowering.checker.TypeToString(other),
				)
			}
		})
	}
	// Not parallel: the subtests ask the parent's one cycle finder, whose relation cache and checker answer one
	// goroutine at a time.
	test.Run("Object's toString, related to everything", func(test *testing.T) {
		printable := types["printable"]
		for name, proven := range types {
			// A generic mapped type is related to everything already, and the checker reads it through its
			// constraint, so it holds nothing here.
			if allocationGeneric(finder.lowering.checker, proven) {
				continue
			}
			if !finder.mayShareAllocation(printable, proven) || !finder.mayBeSeenAs(proven, printable) {
				test.Errorf("Printable isn't related to %s (%s)", name, finder.lowering.checker.TypeToString(proven))
			}
			if !finder.lowering.checker.IsTypeAssignableTo(finder.lowering.relatedShape(proven), printable) {
				test.Errorf(
					"the checker doesn't take %s (%s) as a Printable, so the row pins nothing there",
					name,
					finder.lowering.checker.TypeToString(proven),
				)
			}
		}
	})
	// The one-way form graphLinks' shapes road asks: a Sub may be seen as a Plain, and a Plain never as a Sub, which
	// requires extra, as the checker has it.
	// Not parallel: the subtests ask the parent's one cycle finder, whose relation cache and checker answer one
	// goroutine at a time.
	test.Run("one way", func(test *testing.T) {
		if !finder.mayBeSeenAs(types["sub"], types["plain"]) || finder.mayBeSeenAs(types["plain"], types["sub"]) {
			test.Fatalf(
				"mayBeSeenAs: Sub as Plain %t, Plain as Sub %t, want true and false",
				finder.mayBeSeenAs(types["sub"], types["plain"]),
				finder.mayBeSeenAs(types["plain"], types["sub"]),
			)
		}
		if finder.lowering.checker.IsTypeAssignableTo(types["plain"], types["sub"]) {
			test.Fatal("the checker takes a Plain as a Sub, so the cut pins nothing")
		}
	})
}

// The index answers what the relation does: for every node, the sweep's views are exactly the candidates
// mayShareAllocation relates it to, and the shapes road's shapes exactly those that mayBeSeenAs it, never a scan
// (Compiler's condition 2). Every declared value's type is a candidate and a shape here, the fail-closed ones
// among them, so each arm of the index meets each kind of group.
func TestMayShareAllocationIndexMatchesTheRelation(test *testing.T) {
	test.Parallel()
	finder, types := cycleIndexTypes(test, sharedAllocationSource)
	names := []string{}
	for name := range types {
		names = append(names, name)
	}
	slices.Sort(names)
	candidates := []cycleNode{}
	for _, name := range names {
		candidates = append(candidates, cycleNode{proven: types[name]})
		if types[name].Flags()&checker.TypeFlagsObject != 0 {
			finder.shapes = append(finder.shapes, types[name])
		}
	}
	finder.allocation = finder.allocationIndexOf(candidates)
	for _, name := range names {
		proven := types[name]
		if !finder.allocationView(proven) {
			continue
		}
		want := []cycleNode{}
		for _, view := range candidates {
			if finder.allocationView(view.proven) && finder.mayShareAllocation(proven, view.proven) {
				want = append(want, view)
			}
		}
		if got := finder.allocationViews(proven); !sameAllocationNodes(got, want) {
			test.Errorf(
				"views of %s: index %d, relation %d",
				finder.lowering.checker.TypeToString(proven),
				len(got),
				len(want),
			)
		}
		wantShapes := []*checker.Type{}
		for _, shape := range finder.shapes {
			if shape != proven && finder.mayBeSeenAs(shape, proven) {
				wantShapes = append(wantShapes, shape)
			}
		}
		if got := finder.allocationShapesSeenAs(proven); !sameAllocationTypes(got, wantShapes) {
			test.Errorf(
				"shapes seen as %s: index %d, relation %d",
				finder.lowering.checker.TypeToString(proven),
				len(got),
				len(wantShapes),
			)
		}
	}
	if finder.allocationTests == 0 {
		test.Fatal("the index made no name test, so no plain node was asked")
	}
}

// sharedAllocationPoint is a program whose class requires toString, which every object holds by the global Object
// type, so a Located is a Point to the checker, and a Far, which shares no name with either, is cut from both: the
// property test's row for Object's members.
const sharedAllocationPoint = "class Point {\n\tconstructor(readonly x: number) {}\n\ttoString(): string {\n\t\treturn `${this.x}`;\n\t}\n}\ninterface Located {\n\treadonly x: number;\n}\ninterface Far {\n\treadonly zone: boolean;\n}\nconst located: Located = { x: 2 };\nconst far: Far = { zone: true };\nconst point = new Point(1);\nconsole.log(`${point.toString()} ${located.x} ${far.zone}`);\n"

// Over real programs, every pair the sweep cuts and every shape the shapes road cuts is one the checker refuses
// (Lower's ask on #nxb3xh1 head 6): each program is lowered, its candidates gathered as graphTypes gathers them,
// and every candidate pair the index doesn't relate is asked of deriveRelated, every shape it doesn't take as a node
// of IsTypeAssignableTo. A cut the checker relates fails, naming both types. The programs are graph-region programs
// from the oracle and Point, whose toString only the global Object type gives a Located, beside the pins' own
// declared types, every group among them: index signatures, references, library and mapped types.
func TestMayShareAllocationCutsOnlyWhatTheCheckerRefuses(test *testing.T) {
	test.Parallel()
	paths := []string{}
	for _, fixture := range []string{
		"graph_regions_list.a",
		"graph_regions_cache.a",
		"graph_regions_structural_literal.a",
		"graph_regions_static.a",
		"graph_regions_entries.a",
		"graph_regions_literals.a",
		"graph_regions_coverage_maps.a",
	} {
		path, absolutePathError := filepath.Abs(filepath.Join("../../internal/oracle/testdata", fixture))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		paths = append(paths, path)
	}
	paths = append(paths, writeAgreementSource(test, "point.a", sharedAllocationPoint))
	cut := 0
	// The pins' declared types, mapped ones among them, every pair of them asked as the sweep and the shapes road
	// ask a pair.
	// Not parallel: each subtest adds to cut, the count the parent reads once every subtest has run.
	test.Run("the declared types", func(test *testing.T) {
		finder, types := cycleIndexTypes(test, sharedAllocationSource)
		for _, one := range types {
			for _, other := range types {
				if !finder.allocationView(one) || !finder.allocationView(other) {
					continue
				}
				if !finder.mayShareAllocation(one, other) {
					cut++
					if finder.deriveRelated(one, other) {
						test.Errorf(
							"mayShareAllocation cut %s from %s, which deriveRelated relates",
							finder.lowering.checker.TypeToString(one),
							finder.lowering.checker.TypeToString(other),
						)
					}
				}
				if one != other && !finder.mayBeSeenAs(one, other) {
					cut++
					if finder.lowering.checker.IsTypeAssignableTo(finder.lowering.relatedShape(one), other) {
						test.Errorf(
							"mayBeSeenAs cut %s from %s, which the checker takes as one",
							finder.lowering.checker.TypeToString(one),
							finder.lowering.checker.TypeToString(other),
						)
					}
				}
			}
		}
	})
	for _, path := range paths {
		// Not parallel: each subtest adds to cut, the count the parent reads once every subtest has run.
		test.Run(filepath.Base(path), func(test *testing.T) {
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			entry := loaded.Files()[0]
			check, release := loaded.Checker(context.Background(), entry)
			test.Cleanup(release)
			lowered, lowerCheckedError := lowerChecked(loaded, check, entry, nil, false, false)
			if lowerCheckedError != nil {
				test.Fatal(lowerCheckedError)
			}
			finder := lowered.cycleDiscovery(loaded.Files())
			candidates := finder.graphCandidates(loaded.Files())
			finder.allocation = finder.allocationIndexOf(candidates)
			pairs, shapes := 0, 0
			for _, node := range finder.allocation.views {
				related := map[cycleNode]bool{}
				for _, view := range finder.allocationViews(node.proven) {
					related[view] = true
				}
				for _, view := range finder.allocation.views {
					if related[view] {
						continue
					}
					pairs++
					if finder.deriveRelated(node.proven, view.proven) {
						test.Errorf(
							"the sweep cut %s from %s, which deriveRelated relates",
							check.TypeToString(node.proven),
							check.TypeToString(view.proven),
						)
					}
				}
				seen := map[*checker.Type]bool{}
				for _, shape := range finder.allocationShapesSeenAs(node.proven) {
					seen[shape] = true
				}
				for _, shape := range finder.shapes {
					if shape == node.proven || seen[shape] {
						continue
					}
					shapes++
					if check.IsTypeAssignableTo(lowered.relatedShape(shape), node.proven) {
						test.Errorf(
							"the shapes road cut %s from %s, which the checker takes as one",
							check.TypeToString(shape),
							check.TypeToString(node.proven),
						)
					}
				}
			}
			test.Logf(
				"%d candidates, %d views, %d cut pairs and %d cut shapes asked of the checker",
				len(candidates),
				len(finder.allocation.views),
				pairs,
				shapes,
			)
			cut += pairs + shapes
		})
	}
	if cut == 0 {
		test.Fatal("no program had a cut pair or shape, so the test pins nothing")
	}
}

// sameAllocationNodes is whether two lists hold the same nodes, each as often.
func sameAllocationNodes(one, other []cycleNode) bool {
	counts := map[cycleNode]int{}
	for _, node := range one {
		counts[node]++
	}
	for _, node := range other {
		counts[node]--
	}
	for _, count := range counts {
		if count != 0 {
			return false
		}
	}
	return true
}

// sameAllocationTypes is whether two lists hold the same types, each as often.
func sameAllocationTypes(one, other []*checker.Type) bool {
	nodes := func(types []*checker.Type) []cycleNode {
		each := []cycleNode{}
		for _, proven := range types {
			each = append(each, cycleNode{proven: proven})
		}
		return each
	}
	return sameAllocationNodes(nodes(one), nodes(other))
}
