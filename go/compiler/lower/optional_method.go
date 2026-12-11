package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// An optional call of an optional method the program declares, object?.method?.(...) as tsc's
// performance.ts writes system?.cpuProfilingEnabled?.(), and object.method?.(...), as ruled on #tvq1eqm
// (documentation/rulings.md): the call short-circuits the whole chain. The receiver is evaluated once, by the
// call itself, and where it's undefined or null the chain is undefined and no argument is evaluated
// (ir.Property's Optional, the ?. before the method, which native tests as the null pointer both are
// in an object's slot). Otherwise the method is looked up once, before the arguments: where the object
// has none by that name, or its field holds undefined, the call is undefined too, with no argument
// evaluated (ir.CallClosure's Optional), and where it has one, that one is called with the receiver as
// this. The result is R | undefined, held as that type's undefined, never a zero.
//
// The receiver isn't a temporary of lowering's: a local declared inside an expression is held to the
// end of the statement around it, so in a short-circuit's arm (tsc's own, the right of ||) its C
// declaration sits in the arm's block and its release outside it. The call's own receiver is a C
// temporary of the emitter's, scoped with the arm.
//
// The call ends the chain: more of it after the call (o?.m?.().x) is property's NotYet, and a call
// through ?. of anything else (a function value, a library method, a method behind a longer chain or
// in parentheses) is optionalCall's. A present value that isn't a function, check 49, reaches the slot
// only through a cast to a checked view, whose real object may hold anything there, and such a read is
// stopped (unemittableCheckedViewRead), so the check has nothing to fire on; in .a the types prove it
// away.

// optionalMethod is an optional method call, lowered.
type optionalMethod struct {
	call ir.CallClosure
}

// optionalCallNotYet is what a call through ?. that isn't lowered stops as.
const optionalCallNotYet = "a call through ?. (an optional call)"

// An optional call of a function value, callback?.(...), as tsc's sys.ts pollWatchedFileQueue calls its
// optional parameter callbackOnWatchFileStat?.(...) and emitter.ts's printer its captured handlers
// (#036ve6w). The callee is read once, before the arguments (ir.CallClosure's Optional on a plain
// callee, which both emitters hold in one temporary): where it's undefined the call is undefined and no
// argument is evaluated, so an argument that writes the binding still calls what was read. Otherwise
// it's an ordinary call of that function value, with no this.

// optionalMethodResult is whether a call's undefined has a place in its result's representation: void
// has none to give, a number or a boolean has its missing pair, and a string, an object, an array, a
// map or a function its null reference. A Union's undefined isn't built here.
func optionalMethodResult(of ir.Type) bool {
	switch of {
	case 0, ir.MaybeNumber, ir.MaybeBoolean, ir.String, ir.Object, ir.Array, ir.Map, ir.Closure:
		return true
	}
	return false
}

// value is the call as a value, undefined where it stops; a void call is undefined after it's made,
// as expression lowers every void call.
func (optional optionalMethod) value() ir.Expression {
	if optional.call.Returns == 0 {
		return ir.Effects{Body: optional.statements(), Result: ir.Undefined{}}
	}
	return optional.call
}

// statements is the call as a statement, its value dropped.
func (optional optionalMethod) statements() []ir.Statement {
	return []ir.Statement{ir.Evaluate{Value: optional.call}}
}
