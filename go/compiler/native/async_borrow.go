package native

import "github.com/system-inc/adamic/go/compiler/ir"

// A direct alias can borrow a stable slot in the same suspension frame. Both
// slots survive every await, and neither is writable by a closure. Repeated
// declarations in loops are writes too, even when the source binding is const.
func asyncBorrowedSlots(program *ir.Program, function int) map[int]bool {
	body := program.Functions[function].Body
	assigned := assignedLocals(body)
	declarations := map[int]int{}
	repeated := map[int]bool{}
	type source struct {
		local   int
		payload bool
	}
	aliases := map[int]source{}
	var visit func([]ir.Statement, bool)
	visit = func(body []ir.Statement, loop bool) {
		for _, statement := range body {
			if declaration, ok := statement.(ir.Declare); ok {
				declarations[declaration.Local]++
				repeated[declaration.Local] = repeated[declaration.Local] || loop
				switch initializer := declaration.Value.(type) {
				case ir.Read:
					aliases[declaration.Local] = source{local: initializer.Local}
				case ir.Await:
					if read, ok := initializer.Value.(ir.Read); ok {
						aliases[declaration.Local] = source{local: read.Local, payload: true}
					}
				default:
					// Every other initializer makes a value of its own, aliasing no local.
				}
			}
			_, isLoop := statement.(ir.Loop)
			walkStatement(statement, func(ir.Expression) {
				// A declaration sits in a statement list, which reaches visit below; an expression alone has none.
			}, func(inner []ir.Statement) { visit(inner, loop || isLoop) })
		}
	}
	visit(body, false)
	stable := func(local int) bool {
		binding := program.Locals[local]
		return binding.Function == function &&
			!binding.Global &&
			!binding.Captured &&
			!binding.ExpressionAssigned &&
			!assigned[local] &&
			!repeated[local] &&
			declarations[local] <= 1 &&
			binding.Type.IsReference()
	}
	borrowed := map[int]bool{}
	for local, source := range aliases {
		if stable(local) &&
			stable(source.local) &&
			(source.payload && program.Locals[source.local].Type == ir.Promise ||
				!source.payload && program.Locals[local].Type == program.Locals[source.local].Type) {
			borrowed[local] = true
		}
	}
	return borrowed
}
