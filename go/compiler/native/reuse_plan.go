package native

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
)

// Reuse in place (Perceus, documentation/memory.md): a value whose count is 1, consumed to build one of the
// same shape, takes over its memory instead of being freed while a copy is allocated.
//
// In stage 0 the one place a value is consumed to build one of its own shape is the spread,
// { ...source, field: value }, whose result always has the source's shape. Uniqueness is checked at
// runtime, as Perceus does: the count is exactly 1. What the compiler proves is that taking the
// memory is invisible, and it proves that here, where the plan is made:
//
//   - The source is a variable this function owns a count of: a local, or a consumed parameter
//     (below). A borrowed parameter's count is its caller's, so a count of 1 there means the caller
//     still holds it, and it's never reused.
//   - The source is dead after the instruction (liveness over go/internal/flow's graph), or the
//     instruction itself gives its variable a new value: nothing reads the old object again.
//   - In the instruction, the source is read only by the spread and by reads of its fields inside
//     the literal, and each field the literal replaces is read at most once. So while the fields'
//     values are evaluated, nothing but this literal can reach the object (its count is 1, and it
//     isn't handed to anything), nothing can change it, and JavaScript's order (the spread's fields
//     read first) holds without a copy. A replaced field's one read can then move its value out
//     instead of retaining it, which is what lets a recursive call down a uniquely held tree reuse
//     the next node too.
//
// A parameter that's such a source is consumed: its caller hands over a reference (a statement's
// temporary is handed over as it is, anything else retained), and the callee lets go of it on every
// way out but the one where its memory became the result. An argument a call takes that way is
// moved rather than retained when nothing reads its variable after the call: a local that's dead
// there, or a global that the statement is assigning anew and that nothing the call can reach
// touches, which is program 9's tree = insert(tree, value).
type reusePlan struct {
	// consumed are the parameters a caller hands over a reference to.
	consumed map[int]bool

	// spreads are, per statement, the variables whose spread there takes over their object when it's
	// unique.
	spreads map[*ir.Statement]map[int]bool

	// moves are, per statement, the variables whose one read there, as an argument a consumed
	// parameter takes, moves their value out.
	moves map[*ir.Statement]map[int]bool

	// arrays are, per statement, the variables whose array there, when it's unique, is taken over:
	// by a map that writes its results in place, or by a literal that spreads it first and appends
	// the rest to it.
	arrays map[*ir.Statement]map[int]bool

	// lending are the arrays a variable borrows an element from (planElementBorrows), never moved.
	lending map[int]bool

	// unconsumable are parameters that are never consumed, whatever their bodies do: every position of
	// a virtual signature one of whose implementations suspends. A suspending function's entry retains
	// what it's handed, so it can't take a count over, and implementations share one convention.
	unconsumable map[int]bool
}

// reusable reports whether a spread of source in an instruction may take over source's object.
func (plan *reusePlan) reusable(
	program *ir.Program,
	function int,
	comparators map[int]bool,
	instruction *flow.Instruction,
	live map[flow.DeclarationId]bool,
	source int,
) bool {
	if !plan.owned(program, function, comparators, instruction, live, source, ir.Object) {
		return false
	}
	return plan.readOnlyInside(instruction, source)
}

// owned reports whether source is a variable of the type given that this function owns a count of
// (a local, or a parameter that can be consumed), dead after the instruction or given a new value
// by it.
func (plan *reusePlan) owned(
	program *ir.Program,
	function int,
	comparators map[int]bool,
	instruction *flow.Instruction,
	live map[flow.DeclarationId]bool,
	source int,
	valueType ir.Type,
) bool {
	local := program.Locals[source]
	if local.Global || local.Captured || local.ExpressionAssigned || local.Type != valueType {
		return false
	}
	if local.Function != function {
		// A variable of an enclosing function: a closure reaches it through a cell, never here.
		return false
	}
	if isParameter(program, source) {
		// Only a parameter nothing assigns, of a named function its callers call directly, can be
		// handed over: a closure is called from runtime loops, and a comparator from the sort.
		if !local.Borrowed ||
			program.Functions[function].Closure ||
			comparators[function] ||
			plan.unconsumable[source] {
			return false
		}
	} else if local.Borrowed {
		// A variable borrowed from an array (element_borrow.go): its count is the array's.
		return false
	}
	return !live[flow.DeclarationId(source+1)] || overwrites(program, instruction, source)
}

// readOnlyInside reports whether, in an instruction, source is read only by one object spread and by
// reads of its fields inside that literal, a replaced field read at most once.
func (plan *reusePlan) readOnlyInside(instruction *flow.Instruction, source int) bool {
	expression := evaluated(instruction)
	spreads := 0
	var literal *ir.ObjectLiteral
	for _, each := range spreadsOf(expression) {
		if read, _ := variableRead(each.Spread); read.Local == source {
			spreads++
			copied := each
			literal = &copied
		}
	}
	if spreads != 1 {
		return false
	}
	replaced := map[string]bool{}
	for _, field := range literal.Fields {
		replaced[field.Name] = true
	}
	inside := 0
	fieldReads := map[string]int{}
	for _, field := range literal.Fields {
		walk(field.Value, func(expression ir.Expression) {
			// A field read only reads. A method's callee (Property.Method) calls code with the source
			// as this, which can keep it or read a field take has moved out, so it stays a read of its
			// own and the source isn't reused (reuse_spread_method.a, reuse_spread_method_alias.a).
			if property, ok := expression.(ir.Property); ok && !property.Method {
				if read, ok := variableRead(property.Object); ok && read.Local == source {
					inside++
					fieldReads[property.Name]++
				}
			}
		})
	}
	for name, count := range fieldReads {
		if replaced[name] && count > 1 {
			return false
		}
	}
	// The spread's read, plus the field reads inside the literal, must be all of them.
	return readsOf(expression, source) == 1+inside
}

// movable reports whether an argument that reads a variable may move its value into a consumed
// parameter: nothing reads the variable's current value after.
func (plan *reusePlan) movable(
	program *ir.Program,
	instruction *flow.Instruction,
	live map[flow.DeclarationId]bool,
	read ir.Read,
) bool {
	local := program.Locals[read.Local]
	if local.Captured || local.ExpressionAssigned || read.Checked || readsOf(evaluated(instruction), read.Local) != 1 {
		return false
	}
	if plan.lending[read.Local] {
		// A variable borrows an element of this array, with no count of its own: moving the array
		// to a callee that lets go of it would free the element under the borrower.
		return false
	}
	if local.Borrowed && !plan.consumed[read.Local] {
		// A borrowed parameter's count is its caller's: there's nothing here to move, and handing
		// it on as if there were gives the caller's object to a callee that may reuse or free it.
		return false
	}
	if !local.Global {
		return !live[flow.DeclarationId(read.Local+1)] || overwrites(program, instruction, read.Local)
	}
	if flow.CanThrow(program, instruction) {
		// A global moved out and then a throw: whoever takes it, in this function or a caller, may
		// read the global and find it `NULL`.
		return false
	}
	// A global: only when this statement assigns it anew, and nothing that runs while it's moved out
	// reads or writes it, or calls something this can't see into (a closure, or a callback). That's
	// every call in the statement, not only the callee: another argument, evaluated after this one
	// is moved, may read the global.
	assign, ok := (*instruction.At).(ir.Assign)
	if !ok || assign.Local != read.Local {
		return false
	}
	reached := false
	seen := map[int]bool{}
	walk(evaluated(instruction), func(expression ir.Expression) {
		if reachesGlobal(program, expression, read.Local, seen) {
			reached = true
		}
	})
	return !reached
}

// callConsumes requires a count to be handed over at this position for every
// implementation. MethodTargets joins conventions before moves are planned.
func (plan *reusePlan) callConsumes(program *ir.Program, call ir.Call, position int) bool {
	for _, target := range program.CallTargets(call) {
		parameters := program.Functions[target].Parameters
		if position >= len(parameters) || !plan.consumed[parameters[position]] {
			return false
		}
	}
	return true
}
