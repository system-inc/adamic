package lower

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/compiler/ir"
)

// mayReachGraph on a handful of types, Node selected as graphTypes would: a scalar, an object or a
// container of scalars, and a class whose methods hold nothing reach none; a graph type, what holds one,
// and what this can't see to the end of (unknown, a type parameter, a function, an interface's method)
// reach one (#x490w4a). Mutant: mayReachGraph always true, and every "reaches none" row reds.
func TestMayReachGraph(test *testing.T) {
	test.Parallel()
	finder, types := cycleIndexTypes(test, `interface Node { name: string; next: Node[] }
interface Visitor { visit(n: number): number }
class Counter { count = 0; bump(): void { this.count = this.count + 1; } }
declare const count: number;
declare const label: string;
declare const plain: { a: number };
declare const numbers: number[];
declare const pair: [number, string];
declare const table: Map<string, number>;
declare const counter: Counter;
declare const node: Node;
declare const holder: { n: Node };
declare const nodes: Node[];
declare const opaque: unknown;
declare const callback: (x: number) => number;
declare const visitor: Visitor;
function hold<T>(value: T): T { const held = value; return held; }
console.log(String(hold(count)));
`)
	finder.lowering.result.GraphTypes = map[int]bool{int(types["node"].Id()): true}
	judged := map[*checker.Type]bool{}
	for _, each := range []struct {
		name    string
		reaches bool
	}{
		{"count", false},
		{"label", false},
		{"plain", false},
		{"numbers", false},
		{"pair", false},
		{"table", false},
		{"counter", false},
		{"node", true},
		{"holder", true},
		{"nodes", true},
		{"opaque", true},
		{"held", true},
		{"callback", true},
		{"visitor", true},
	} {
		proven := types[each.name]
		if proven == nil {
			test.Errorf("%s: the fixture has no such declaration", each.name)
			continue
		}
		if got := finder.mayReachGraph(proven, judged); got != each.reaches {
			test.Errorf(
				"%s, %s: mayReachGraph says %t, want %t",
				each.name,
				finder.lowering.checker.TypeToString(proven),
				got,
				each.reaches,
			)
		}
	}
	if !finder.mayReachGraph(nil, judged) {
		test.Error("a type lowering didn't name reaches none: it must fail closed")
	}
}

// unknownClosureCalls is every function-value call of a lowered program whose targets are Unknown, Main's and
// every function's.
func unknownClosureCalls(program *ir.Program) []ir.CallClosure {
	calls := []ir.CallClosure{}
	visit := func(node any) bool {
		if call, isCall := node.(ir.CallClosure); isCall && program.ClosureTargets(call).Unknown {
			calls = append(calls, call)
		}
		return true
	}
	walk(program.Main, visit)
	for _, function := range program.Functions {
		walk(function.Body, visit)
	}
	return calls
}

// graphPlanned is whether graphFlows planned an allocation: its own site, the last of its GraphTypes, is set.
func graphPlanned(program *ir.Program, sites []int) bool {
	return len(sites) != 0 && program.GraphTypes[sites[len(sites)-1]]
}

// flow_unknown_scalar_arguments.a's plan: the interface method called through a parameter has Unknown targets,
// lowering names both its arguments' types, and the fresh { depth, flags } and [i & 3, i & 5] it's handed are
// left counted, since neither type can reach a graph type (#x490w4a). Performance measured them paying graph
// adoption on every call. internal/oracle's TestGraphOracleGraphRegionsFlowUnknownScalarArguments holds the
// program to Node and the counted build. Mutant 11 in graph-flow-exhaustive.mutants.md: mayReachGraph always
// true, and both are planned again.
func TestGraphFlowScalarArgumentsUnplanned(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../internal/oracle/testdata/graph_regions/flow_unknown_scalar_arguments.a")
	if readError != nil {
		test.Fatal(readError)
	}
	program, lowerSourceError := lowerSource(test, string(source))
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	if len(program.GraphTypes) == 0 {
		test.Fatal("no graph types selected: the fixture's cycle didn't make it a graph program")
	}
	visits := 0
	// The fixture's one call with Unknown targets is visitor.visit, so the count names it without reading its
	// callee, which only ClosureTargets may answer (compiler/ir's TestCallTargetReadersLower).
	for _, call := range unknownClosureCalls(program) {
		visits++
		if len(call.ArgumentTypeIds) != len(call.Arguments) {
			test.Fatalf(
				"a call with %d arguments names %d argument types",
				len(call.Arguments),
				len(call.ArgumentTypeIds),
			)
		}
		for position, id := range call.ArgumentTypeIds {
			if id == 0 {
				test.Errorf("argument %d of visitor.visit names no type", position)
			}
		}
	}
	if visits != 1 {
		test.Fatalf(
			"found %d calls of visitor.visit with Unknown targets, want one: the fixture no longer reaches the quiet demand",
			visits,
		)
	}
	contexts, pairs := 0, 0
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			switch value := node.(type) {
			case ir.ObjectLiteral:
				for _, field := range value.Fields {
					if field.Name == "depth" {
						contexts++
						if graphPlanned(program, value.GraphTypes) {
							test.Error(
								"the fresh { depth, flags } is planned into a graph region, though its type can't reach a graph type",
							)
						}
					}
				}
			case ir.ArrayLiteral:
				if value.Element == ir.Number && len(value.Elements) == 2 {
					pairs++
					if graphPlanned(program, value.GraphTypes) {
						test.Error(
							"the fresh [i & 3, i & 5] is planned into a graph region, though its type can't reach a graph type",
						)
					}
				}
			}
			return true
		})
	}
	if contexts != 1 || pairs != 1 {
		test.Fatalf("found %d { depth, flags } literals and %d number pairs, want one of each", contexts, pairs)
	}
}

// A scalar-only literal passed as a parameter whose type reaches Node is planned: { n: undefined } holds nothing by
// its own type, and the callee sees it as a Holder, through which it can write a graph pointer into it, as this
// one does. Stored in the cycle too, a counted literal would close a cycle reference counting can't free. That
// leak can't be built today, since lowering stops the write into an optional field it would take (#avybwv1), so
// this holds the plan: argumentTypeID keeps the parameter's type beside the argument's own (#x490w4a). Mutant 12
// in graph-flow-exhaustive.mutants.md, the parameter's type dropped, leaves the literal counted.
func TestGraphFlowWiderParameterPlanned(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, `interface Node { name: string; next: Node | undefined }
interface Holder { n: Node | undefined }
const a: Node = { name: 'a' + '', next: undefined };
const b: Node = { name: 'b' + '', next: a };
a.next = b;
function each(g: (x: Holder) => void): void { g({ n: undefined }); }
let seen = 0;
each((x: Holder): void => { x.n = a; seen += x.n === a ? 1 : 0; });
console.log(String(seen) + ' ' + String(a.next === b));
`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	literals := 0
	for _, call := range unknownClosureCalls(program) {
		walk(call.Arguments, func(node any) bool {
			if literal, isLiteral := node.(ir.ObjectLiteral); isLiteral {
				literals++
				if !graphPlanned(program, literal.GraphTypes) {
					test.Error(
						"the { n: undefined } passed as a Holder is left counted, though the callee can write a graph pointer into it",
					)
				}
			}
			return true
		})
	}
	if literals != 1 {
		test.Fatalf("found %d literals made as an argument to a call with Unknown targets, want one", literals)
	}
}

// A reduce whose callee is parenthesized, (a.next.reduce)(f, [b]), is a.next.reduce(f, [b]): it lowers, both of what
// its callback is handed are numbered, and Initial's [b], a Node[], is planned as it is without the parentheses
// (#x490w4a). Reading the receiver off the unskipped callee panicked on the ParenthesizedExpression.
func TestArrayReduceParenthesizedCallee(test *testing.T) {
	test.Parallel()
	planned := map[string]bool{}
	for _, call := range []string{"a.next.reduce(f, [b])", "(a.next.reduce)(f, [b])"} {
		program, lowerSourceError := lowerSource(test, strings.ReplaceAll(`interface Node { name: string; next: Node[] }
const a: Node = { name: 'a' + '', next: [] };
const b: Node = { name: 'b' + '', next: [a] };
a.next.push(b);
function fold(f: (acc: Node[], n: Node) => Node[]): Node[] { return REDUCE; }
console.log(String(fold((acc: Node[], n: Node): Node[] => (n === b ? acc : n.next)).length));
`, "REDUCE", call))
		if lowerSourceError != nil {
			test.Fatalf("%s: %v", call, lowerSourceError)
		}
		reduces := 0
		for _, function := range program.Functions {
			walk(function.Body, func(node any) bool {
				if reduce, isReduce := node.(ir.ArrayReduce); isReduce {
					reduces++
					if reduce.InitialTypeId == 0 || reduce.ArrayTypeId == 0 {
						test.Errorf(
							"%s: Initial is numbered %d and Array %d, want both named",
							call,
							reduce.InitialTypeId,
							reduce.ArrayTypeId,
						)
					}
					if literal, isLiteral := reduce.Initial.(ir.ArrayLiteral); isLiteral {
						planned[call] = graphPlanned(program, literal.GraphTypes)
					} else {
						test.Errorf("%s: Initial is a %T, want the [b] literal", call, reduce.Initial)
					}
				}
				return true
			})
		}
		if reduces != 1 {
			test.Fatalf("%s: found %d reduces, want one", call, reduces)
		}
	}
	if !planned["a.next.reduce(f, [b])"] || planned["(a.next.reduce)(f, [b])"] != planned["a.next.reduce(f, [b])"] {
		test.Errorf("Initial's [b] planned: %v, want planned alike with and without the parentheses", planned)
	}
}

// An argument the callee stores in the cycle stays planned: [] is a never[] where it's made, which the callee
// sees as the Node[] it pushes into and stores, and f3's toSorted copy is a Node[] by its own type (#41vb71c).
// Neither needs the parameter's type: never[] is a graph type in this program itself, related to Node[].
func TestGraphFlowUnknownArgumentSlotPlanned(test *testing.T) {
	test.Parallel()
	f3, readError := os.ReadFile("../../internal/oracle/testdata/graph_regions/flow_unknown_argument.a")
	if readError != nil {
		test.Fatal(readError)
	}
	for _, each := range []struct {
		name, source string
	}{
		{"an empty literal passed as a Node[]", `interface Node { name: string; next: Node[]; kids: Node[][] }
const a: Node = { name: 'a' + '', next: [], kids: [] };
const b: Node = { name: 'b' + '', next: [a], kids: [] };
a.next.push(b);
function each(g: (x: Node[]) => void): void { g([]); }
each((x: Node[]): void => { x.push(b); a.kids.push(x); });
const k = a.kids[0];
console.log(` + "`${a.kids.length} ${k === undefined ? -1 : k.length}`" + `);
`},
		{"f3's toSorted copy", string(f3)},
	} {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceError := lowerSource(test, each.source)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			// g's call is the one with Unknown targets whose argument is an array made there.
			arrays := 0
			for _, call := range unknownClosureCalls(program) {
				walk(call.Arguments, func(node any) bool {
					var sites []int
					switch value := node.(type) {
					case ir.ArrayLiteral:
						sites = value.GraphTypes
					case ir.ArraySlice:
						sites = value.GraphTypes
					default:
						return true
					}
					arrays++
					if !graphPlanned(program, sites) {
						test.Error("the array the callee stores in the cycle is left counted, a leak")
					}
					return false
				})
			}
			if arrays != 1 {
				test.Fatalf("found %d arrays made as an argument to a call with Unknown targets, want one", arrays)
			}
		})
	}
}

// A literal carrying a Node, held through a narrower name and handed on under it, is planned: context's static type
// { n: number } holds nothing by its declared properties, and neither does visit's parameter, but a { n: number } may
// really be any shape the program makes that can be seen as one, and lit's { n, node } is such a shape, so the
// argument can reach Node and is demanded at the call (#x490w4a). The alias is the point: assigning lit to a
// declared { n: number } makes no excess-property check, so nothing in the call's own types names the Node it
// carries. mayReachGraph gets there through reachLinks, whose shapeCandidates step (cycles.go:835) links a type to
// the shapes assignable to it. Mutant: mayReachGraph's queue of reachLinks dropped (graph_flow.go:589), so the
// argument is judged by its declared properties alone, and the literal is left counted.
func TestGraphFlowAliasedLiteralCarryingNodePlanned(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, `interface Node { name: string; next: Node | undefined }
interface Visitor { visit(context: { n: number }): number }
const a: Node = { name: 'a' + '', next: undefined };
const b: Node = { name: 'b' + '', next: undefined };
a.next = b;
b.next = a;
const first: Visitor = { visit(context: { n: number }): number { return context.n; } };
const second: Visitor = { visit(context: { n: number }): number { return context.n * 2; } };
function run(visitor: Visitor): number {
  const lit = { n: 1, node: a };
  const context: { n: number } = lit;
  return visitor.visit(context) + (lit.node === a ? 1 : 0);
}
console.log(String(run(first)) + ' ' + String(run(second)) + ' ' + String(a.next === b));
`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	if len(program.GraphTypes) == 0 {
		test.Fatal("no graph types selected: the cycle didn't make it a graph program")
	}
	// visitor.visit is the one call with Unknown targets, so the literal reaches the plan only through it.
	if calls := unknownClosureCalls(program); len(calls) != 1 {
		test.Fatalf("found %d calls with Unknown targets, want visitor.visit alone", len(calls))
	}
	literals := 0
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			literal, isLiteral := node.(ir.ObjectLiteral)
			if !isLiteral ||
				!slices.ContainsFunc(literal.Fields, func(field ir.Field) bool { return field.Name == "node" }) {
				return true
			}
			literals++
			// Its own type, the variable's and any contextual view come before its site. None is a graph type, so
			// nothing but the argument's demand can plan it, and the mutant has something to turn red.
			if len(literal.GraphTypes) != 0 {
				for _, id := range literal.GraphTypes[:len(literal.GraphTypes)-1] {
					if program.GraphTypes[id] {
						test.Errorf(
							"the { n, node } literal's type %d is a graph type itself, so its plan doesn't show the argument's reach",
							id,
						)
					}
				}
			}
			if !graphPlanned(program, literal.GraphTypes) {
				test.Error(
					"the { n, node } literal handed to visitor.visit as a { n: number } is left counted: the argument's reach must come from the shapes its value can have (shapeCandidates), not only its declared properties",
				)
			}
			return true
		})
	}
	if literals != 1 {
		test.Fatalf("found %d { n, node } literals, want one", literals)
	}
}

// What lowering does with a function value whose own parameter is wider than the slot its call names: narrow is
// a (h: { n: undefined }) => void holding a (h: Holder) => void that writes a Node into h.n, and each hands it a
// fresh { n: undefined } through a call with Unknown targets, a literal whose type and slot reach no graph type
// though the callee writes a graph pointer into it. Lowering must stop before that plan is asked, and invariance
// does: its walk of the mutable field n through the flipped parameter refuses the view of wide as narrow
// (J-8aa38vp, at 8:47). #avybwv1's stop on writing a possibly absent optional own field can't fire here, since it
// judges only an optional field (lowering_class.go's absentOptionalFieldWrite) and Holder's n isn't one, so the pin
// names invariance alone: if it ever stops holding, this says so instead of passing on another stop (Lower's should).
func TestGraphFlowWiderTargetParameterStops(test *testing.T) {
	test.Parallel()
	// invarianceWords end wideningRefusal's words for the field: Holder's n can be written a Node where the
	// { n: undefined } the call hands over reads undefined.
	const invarianceWords = "which can write Node | undefined where undefined is read"
	_, lowerSourceError := lowerSource(test, `interface Node { name: string; next: Node | undefined }
interface Holder { n: Node | undefined }
const a: Node = { name: 'a' + '', next: undefined };
const b: Node = { name: 'b' + '', next: a };
a.next = b;
function each(g: (h: { n: undefined }) => void): void { g({ n: undefined }); }
const wide = (h: Holder): void => { h.n = a; };
const narrow: (h: { n: undefined }) => void = wide;
each(narrow);
console.log(String(a.next === b));
`)
	var refused *Refused
	if lowerSourceError == nil {
		test.Fatal(
			"lowered a (h: Holder) => void seen as a (h: { n: undefined }) => void, whose fresh { n: undefined } argument the callee writes a Node into: want invariance's refusal",
		)
	}
	if !errors.As(lowerSourceError, &refused) || !strings.Contains(refused.What, invarianceWords) {
		test.Fatalf("got %v, want invariance's refusal naming %q", lowerSourceError, invarianceWords)
	}
}
