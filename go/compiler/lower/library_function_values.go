package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// A library function that reads no receiver is a function value as it stands (#4q1b2er head 2):
// Date.now is `() => number`, and calling it through any binding gives the clock, so reading it as a
// value loses nothing, unlike a method whose this is its object. tsc's performanceCore.ts picks it as
// timestamp's fallback (`nativePerformanceTime ? () => nativePerformanceTime.now() : Date.now`).
//
// Only an allowlisted member whose direct call already lowers is admitted, and only where it's read
// into a slot that sees it exactly as itself: the same parameters and the same result, `() => number`.
// The function value returns an unboxed number, which a wider slot (`() => unknown`, `() => number |
// string`) would read as boxed. It lowers to one function value whose body is the direct call, made
// before anything runs and held by a global of its own, as a module function's (functionValue) and
// Error.captureStackTrace's (nodeCaptureStackTraceValue) are, so Date.now read twice is === as Node
// says. An === operand is not a slot, so `f === Date.now` stays refused, and that refusal is what keeps
// the backends agreeing: the JavaScript backend's value is a wrapper, not Date.now itself, so whoever
// lifts it must make the comparison hold on both. Every other read stays refused as a method read as a
// value. Intl.Collator's compare is not one of these, since it's its collator's own: lowering_library_intl.go
// reads it from the collator's slot (#9tw2b9z), into an exact slot as this does.

// libraryFunctionValue is an allowlisted receiver-free library member: its global and name, its
// ECMAScript length, and its direct call.
type libraryFunctionValue struct {
	global, name string
	length       int
	call         func() ir.Expression
}

// libraryFunctionValues are the members a function value can stand for.
var libraryFunctionValues = []libraryFunctionValue{
	{global: "Date", name: "now", length: 0, call: dateNowCall},
}
