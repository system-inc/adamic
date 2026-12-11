package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A real Map, Set or array is held as itself (ir.Map, ir.Array), but tsc lets it go anywhere its members
// fit, so a structural object type, held as an object or, where a primitive would fit it too, as a
// union, can be handed one. On main e4c3a163 such a value lowered (#nw6d7ws). `useShape(new Set(['k']))`
// with `v: { has(x: string): boolean }` and a Map seen as `interface Lookup { get(key: string): number |
// undefined }` exited 70 on the JavaScript backend (a Map or Set method called on undefined), and an array
// seen as `{ indexOf(x: number): number }` did too. Natively clang refused the C that put an adamic_map*
// or adamic_array* where an adamic_object* goes, and through a union-held shape (`{ indexOf(x: string):
// number }`, `{ readonly size: number } | string`) or a Map.forEach callback whose parameter is the shape,
// the native build ran and crashed (exit 139). The other direction, a value held other than as a map
// where a map is held, is lowering_container_fit.go's, which walks both.
const (
	shapeFitMapStop   = "a Map or Set going where a plain object type is held"
	shapeFitArrayStop = "an array going where a plain object type is held"
	// A WeakMap or WeakSet is a table the runtime keys by weak handles (ir.WeakCollection), with no object
	// layout at all, so a structural slot reads none of its members: it has no entry in shapeFitServed.
	shapeFitWeakStop = "a WeakMap or WeakSet going where a plain object type is held"
)

// shapeFitServed is every member a container's value is read by correctly through a structural slot, keyed
// by how the value is held and how the slot is: one table, a pin per entry (Adamic's ruling on #nw6d7ws).
// An array going where `{ readonly length: number }` is held, a union since a string fits it too, reads
// its length on every backend (TestContainerIsNotYetWhereAShapeIsHeld's length controls). Through a slot
// held as an object nothing works natively, not even length (the C hands an array to an object
// parameter), so an object-held slot has no entry, and a Map or Set has none at all.
var shapeFitServed = map[[2]ir.Type]map[string]bool{
	{ir.Array, ir.Union}: {"length": true},
}

// shapeFitProtocols are the library's and the prelude's interfaces a library call takes a container
// through, read by that call's own lowering and never kept as an object: new Set(xs)'s and new Map(xs)'s
// Iterable<T>, and the prelude's ReadonlySetLike<U> that Set's union, intersection, difference and
// predicates take (librarySetMethod takes only a concrete library Set there). They're exempt as a library
// call's own argument, and Iterable as a program function's too where a Map, a Set or an array is handed
// straight into its Iterable<T> parameter, whose one use is a for-of over it (lowering_iterable_builtins.go,
// #8vcnjma), which judges what the container steps instead. In any other slot of a program's own they're
// judged like any other shape, and each has a pin showing a container there stops.
var shapeFitProtocols = []string{"Iterable", "ReadonlySetLike"}

// shapeFit judges a value of type value going where target is held when the value is held as a map or
// an array and the slot is a structural object type, held as an object or a union: the stop, or "" when
// every member the type declares is served for that pair. judged is false for any other pair, which the
// walk goes on into. A union-held slot declaring no members ({}) reads nothing of the value and isn't
// judged; an object-held one is handed the container as an object all the same. libraryArgument says the
// value is a library call's own argument, where a shapeFitProtocols slot is that call's, or a container
// handed into a program function's Iterable<T> parameter (iterableBuiltin).
func (lowering *lowering) shapeFit(
	value *checker.Type,
	target *checker.Type,
	libraryArgument bool,
) (stop string, judged bool) {
	held, valueKnown := lowering.representation(value)
	slot, slotKnown := lowering.representation(target)
	if !valueKnown ||
		!slotKnown ||
		(held != ir.Map && held != ir.Array && held != ir.WeakCollection) ||
		(slot != ir.Object && slot != ir.Union) {
		return "", false
	}
	if target.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 ||
		lowering.isArrayType(target) ||
		checker.IsTupleType(target) {
		return "", false
	}
	if libraryArgument && lowering.shapeFitProtocol(target) {
		return "", true
	}
	members := lowering.checker.GetPropertiesOfType(target)
	if slot == ir.Union && len(members) == 0 {
		return "", true
	}
	stop = shapeFitArrayStop
	if held == ir.Map {
		stop = shapeFitMapStop
	}
	if held == ir.WeakCollection {
		stop = shapeFitWeakStop
	}
	if len(members) == 0 {
		return stop, true
	}
	// A NodeArray going where a closed range type is held, which the program bit holds as a Union, is served:
	// every read and write of pos and end through it asks the kind first (range_fields.go, #hae423v). Any other
	// array, and any target with a member beyond pos and end, is judged below as before.
	if held == ir.Array && slot == ir.Union && lowering.rangeHeldAsUnion(lowering.concrete(target)) {
		if _, _, layout := lowering.nodeArrayLayoutOf(
			lowering.checker.GetNonNullableType(lowering.concrete(value)),
		); layout {
			return "", true
		}
	}
	for _, member := range members {
		if !shapeFitServed[[2]ir.Type{held, slot}][member.Name()] {
			return stop, true
		}
	}
	return "", true
}

// shapeFitPromiseStop is promiseWhereObjectGoes' stop, with the fix in its words.
const shapeFitPromiseStop = "a Promise going where a plain object type is held (keep it typed Promise<T>, or await it)"

// promiseWhereObjectGoes is the stop for a value held as an async promise (ir.Promise) going where a slot
// held as an object is, or "" when it isn't one. tsc lets a Promise<T> go anywhere its members fit, a
// structural PromiseLike<T> above all, but the runtime holds a promise as an adamic_async_promise with no
// object layout, so on main 1c1d6568 `const viewed: PromiseLike<number> = Promise.resolve(7)` and a
// PromiseLike<number> parameter handed one lowered, and clang refused the C that put an
// adamic_async_promise* where an adamic_object* goes (#v5b6pzp, J-q0gnv3p). A slot held as a union is judged
// too, and so is an object literal's property value: each compiles and reads typeof right, but every read after
// it types the value by the slot, an object, and `'then' in` such a value panicked natively ("in on an
// unsupported runtime value") where Node prints true (J-63e7k28, Lower's probes on #v5b6pzp). A union with a
// member held as a promise takes it as that member, so `number | Promise<number>` isn't stopped. unknown is
// lowering_promise_into_void.go's, a type that names no promise. It's asked at the value's own site, never in
// containerWhereOtherGoes' walk, which keeps every promise out on purpose (a Promise's then instantiates anew
// at each step). A promise nested in a field the view reads is the writable-field view rule's to stop, as
// J-q0gnv3p's nested probe did. It pairs with lowering_async.go's "await of thenables" check: that one stops a
// value not held as a promise that has a then, so once this stops the view, a PromiseLike-typed value can
// only be a program's own object, and awaiting one stops there. They meet without overlap, and neither
// subsumes the other (Lower's read on #v5b6pzp). An await's operand is exempt: tsc gives it a contextual
// PromiseLike<T> slot (async_plain.a's `return await empty()`), but the await reads it as a promise
// (awaitExpression) and stores it nowhere, so no object is made of it. So is an async function's return
// expression, a statement return's or an arrow's body: tsc gives it T | PromiseLike<T>, and a promise there is
// adoption, which checkAsyncReturn (lowering_async.go) stops in its own words after the value is lowered. One stop per
// road, in the words of the rule that owns it (Lower's ruling on #v5b6pzp).
func (lowering *lowering) promiseWhereObjectGoes(node *ast.Node, target *checker.Type) string {
	parent := node.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		parent = parent.Parent
	}
	if parent != nil && parent.Kind == ast.KindAwaitExpression {
		return ""
	}
	if lowering.function != nil &&
		lowering.function.Async &&
		parent != nil &&
		(parent.Kind == ast.KindReturnStatement ||
			parent.Kind == ast.KindArrowFunction && ast.SkipParentheses(parent.Body()) == ast.SkipParentheses(node)) {
		return ""
	}
	value := lowering.checker.GetTypeAtLocation(node)
	held, valueKnown := lowering.representation(value)
	slot, slotKnown := lowering.representation(target)
	if !valueKnown || !slotKnown || held != ir.Promise {
		return ""
	}
	switch {
	case slot == ir.Object:
		return shapeFitPromiseStop
	case slot == ir.Union && target.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range target.Types() {
			if kept, known := lowering.representation(
				member,
			); known && kept == ir.Promise && lowering.checker.IsTypeAssignableTo(value, member) {
				return ""
			}
		}
		for _, member := range target.Types() {
			// The object keyword is NonPrimitive, not Object, and boxes a promise all the same (Lower's read). Today
			// promise_into_void.go stops `number | object` first, as a type that names no promise, so this is defense.
			if member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection|
				checker.TypeFlagsNonPrimitive) != 0 &&
				lowering.checker.IsTypeAssignableTo(value, member) {
				return shapeFitPromiseStop
			}
		}
	case slot == ir.Union &&
		target.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection|checker.TypeFlagsNonPrimitive) != 0:
		// A structural type held as a union because a primitive fits it too boxes the promise the same way.
		return shapeFitPromiseStop
	}
	return ""
}

// shapeFitReached is the converse's stop past containerFitDepth, where the walk no longer knows which
// position meets which: a map or an array a value of type value can hold anywhere (eachReached), assignable
// to a structural slot a value of type target can hold anywhere that it can't go to (shapeFit), or ""
// when none is. A mention past containerMentionDepth stops, so it fails closed. It's asked both ways
// round, since a function's parameters carry the other way.
func (lowering *lowering) shapeFitReached(value *checker.Type, target *checker.Type) string {
	var containers []*checker.Type
	var shapes []*checker.Type
	exhausted := lowering.eachReached(value, 0, map[*checker.Type]bool{}, func(reached *checker.Type) bool {
		if held, known := lowering.representation(reached); known && (held == ir.Map || held == ir.Array) {
			containers = append(containers, reached)
		}
		return false
	})
	exhausted = lowering.eachReached(target, 0, map[*checker.Type]bool{}, func(reached *checker.Type) bool {
		if slot, known := lowering.representation(reached); known && (slot == ir.Object || slot == ir.Union) {
			shapes = append(shapes, reached)
		}
		return false
	}) || exhausted
	if exhausted {
		// What lies past the bound is unread, so it may hold a container and a shape that meet.
		for _, container := range containers {
			if held, _ := lowering.representation(container); held == ir.Map {
				return shapeFitMapStop
			}
		}
		return shapeFitArrayStop
	}
	for _, container := range containers {
		for _, shape := range shapes {
			if !lowering.checker.IsTypeAssignableTo(container, shape) {
				continue
			}
			if stop, judged := lowering.shapeFit(container, shape, false); judged && stop != "" {
				return stop
			}
		}
	}
	return ""
}

// shapeFitProtocol is whether a type is an instantiation of one of shapeFitProtocols as the library or
// the prelude declares it, never a program's own interface of the same name.
func (lowering *lowering) shapeFitProtocol(proven *checker.Type) bool {
	symbol := proven.Symbol()
	if proven.Flags()&checker.TypeFlagsObject == 0 ||
		proven.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		symbol == nil ||
		len(symbol.Declarations()) == 0 ||
		!slices.Contains(shapeFitProtocols, symbol.Name()) {
		return false
	}
	file := ast.GetSourceFileOfNode(symbol.Declarations()[0])
	return load.IsLibrary(file) || load.IsPrelude(file)
}
