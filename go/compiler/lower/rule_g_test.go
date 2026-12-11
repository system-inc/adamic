package lower

import (
	"strings"
	"testing"
)

// Rule G (#7fd51gk): a generic function seen as a generic slot is related as tsc relates it, the slot's
// type parameters held opaque and the source instantiated in their context. @types/node's own setTimeout,
// seen through sys.ts's timer slot, is TArgs instantiated as A, so its callback relates to the slot's.
func TestASetTimeoutProviderIsRelatedThroughTheNoInferSlot(test *testing.T) {
	test.Parallel()
	source := `import { setTimeout } from 'node:timers';
interface Timers {
	setTimeout?<A extends unknown[]>(callback: (...args: NoInfer<A>) => void, ms: number, ...args: A): unknown;
}
const timers: Timers = { setTimeout };
console.log(timers.setTimeout === undefined ? "none" : "some");
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			if lowerSourceAsError == nil {
				return
			}
			for _, refusal := range []string{
				"seen as one taking",
				"falls back to a constraint holding any",
				"a generic method setTimeout",
			} {
				if strings.Contains(lowerSourceAsError.Error(), refusal) {
					test.Fatalf("the provider's relation to the slot stopped: %v", lowerSourceAsError)
				}
			}
		})
	}
}

// A generic method whose constraint differs from the view's but whose parameters are the view's is the
// same method once related (Language's i2 on #q6gs98r), so it lowers.
func TestAGenericMethodWithANarrowerConstraintAndTheViewsParametersLowers(test *testing.T) {
	test.Parallel()
	source := genericMethodAnimals + `interface Handler { handle<T>(x: Animal): string; }
class StringHandler { handle<T extends string>(x: Animal): string { return x.name; } }
const h: Handler = new StringHandler();
console.log(h.handle(new Cat()));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceAsError := lowerSourceAs(test, source, extension); lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
		})
	}
}

// A type parameter the slot doesn't fix falls back to its constraint, and one holding any would let the
// walk accept anything (rule G's condition 3): the provider's own NoInfer leaves T no candidate (a slot's
// NoInfer doesn't, since inference reads the slot's types as sources), so T is any[], and the provider
// would hand the slot's callback whatever its caller passed. Against a generic slot tsc refuses that itself
// (any[] isn't assignable to the slot's A), so the pin is the generic-to-plain branch, which tsc accepts. A generic
// function value stops earlier, at its own NotYet, so the pin is a class's method.
func TestAGenericFunctionWhoseSlotDoesntFixItsTypeParameterIsNotYet(test *testing.T) {
	test.Parallel()
	source := `interface Slot {
	run(callback: (...args: string[]) => void): void;
}
class Provider {
	run<T extends any[]>(callback: (...args: NoInfer<T>) => void): void {}
}
const slot: Slot = new Provider();
console.log("made");
`
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError == nil ||
		!strings.Contains(lowerSourceAsError.Error(), "falls back to a constraint holding any") {
		test.Fatalf("got %v, want the unfixed type parameter named as NotYet", lowerSourceAsError)
	}
}

// A written any in a cast target never authorizes the view (Adamic.md#casts.explicit-any), under rule G as on main: a
// table of per-kind generic functions cast to Record<Kind, Visit<any>>, tsc's forEachChildTable's shape
// (parser.ts:1253), stays NotYet at the cast by refuseAnyRelation (lowering_any_relations.go), though rule G
// relates <T>(node: any) against <T>(node: NodeA) without refusing (Adamic's ruling on #7fd51gk). The
// table here is exported, so nothing proves it never written and ruling 17's dispatch declines it
// (lowering_dispatch_cast.go's proof); TestAGenericTableDispatchIsRuling17s holds the unexported twin.
func TestAGenericTableCastThroughAWrittenAnyStaysNotYet(test *testing.T) {
	test.Parallel()
	source := `enum Kind { A = 1, B = 2 }
interface Node { readonly kind: Kind; }
interface NodeA extends Node { readonly kind: Kind.A; readonly a: number; }
interface NodeB extends Node { readonly kind: Kind.B; readonly b: string; }
type Nodes = NodeA | NodeB;
type Visit<TNode> = <T>(node: TNode, cb: (node: Node) => T | undefined) => T | undefined;
type Table = { [TNode in Nodes as TNode["kind"]]: Visit<TNode>; };
export const table: Table = {
	[Kind.A]: function visitA<T>(node: NodeA, cb: (node: Node) => T | undefined): T | undefined { return node.a > 0 ? cb(node) : undefined; },
	[Kind.B]: function visitB<T>(node: NodeB, cb: (node: Node) => T | undefined): T | undefined { return node.b.length > 0 ? cb(node) : undefined; },
};
function each<T>(node: Node, cb: (node: Node) => T | undefined): T | undefined {
	const fn = (table as Record<Kind, Visit<any>>)[node.kind];
	return fn === undefined ? undefined : fn(node, cb);
}
const a: NodeA = { kind: Kind.A, a: 1 };
console.log(String(each(a, (node: Node): number => node.kind)));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			if lowerSourceAsError == nil {
				test.Fatal("lowered, but the cast views the table's functions through a written any")
			}
			if !strings.Contains(lowerSourceAsError.Error(), ":13:14: ") ||
				!strings.Contains(lowerSourceAsError.Error(), "a member typed any") {
				test.Fatalf("got %v, want the cast at 13:14 stopped for its written any", lowerSourceAsError)
			}
		})
	}
}

// The unexported twin of TestAGenericTableCastThroughAWrittenAnyStaysNotYet is ruling 17's dispatch, tsc's
// forEachChild shape (#d1chbm7): the never-written proof holds the table, so the view's written any proves
// nothing and needs to prove nothing, and the cast's stop goes. Its entries are generic function expressions, as
// tsc's are, which stop next, at 9:12. Mutant, red: dispatchCastOperand answering false, so 13:14's stop comes back.
func TestAGenericTableDispatchIsRuling17s(test *testing.T) {
	test.Parallel()
	source := `enum Kind { A = 1, B = 2 }
interface Node { readonly kind: Kind; }
interface NodeA extends Node { readonly kind: Kind.A; readonly a: number; }
interface NodeB extends Node { readonly kind: Kind.B; readonly b: string; }
type Nodes = NodeA | NodeB;
type Visit<TNode> = <T>(node: TNode, cb: (node: Node) => T | undefined) => T | undefined;
type Table = { [TNode in Nodes as TNode["kind"]]: Visit<TNode>; };
const table: Table = {
	[Kind.A]: function visitA<T>(node: NodeA, cb: (node: Node) => T | undefined): T | undefined { return node.a > 0 ? cb(node) : undefined; },
	[Kind.B]: function visitB<T>(node: NodeB, cb: (node: Node) => T | undefined): T | undefined { return node.b.length > 0 ? cb(node) : undefined; },
};
function each<T>(node: Node, cb: (node: Node) => T | undefined): T | undefined {
	const fn = (table as Record<Kind, Visit<any>>)[node.kind];
	return fn === undefined ? undefined : fn(node, cb);
}
const a: NodeA = { kind: Kind.A, a: 1 };
console.log(String(each(a, (node: Node): number => node.kind)));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			if lowerSourceAsError == nil ||
				!strings.Contains(lowerSourceAsError.Error(), ":9:12: ") ||
				!strings.Contains(lowerSourceAsError.Error(), "a generic function expression") {
				test.Fatalf(
					"got %v, want the dispatch admitted and the first generic entry, 9:12, stopping",
					lowerSourceAsError,
				)
			}
		})
	}
}
