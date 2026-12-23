package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// Helpers are ordinary functions in the IR. Their operands are evaluated before any copying,
// including an operand that changes the receiver, as JavaScript requires.
type libraryArrayBuilder struct {
	lowering   *lowering
	function   int
	parameters []int
	arguments  []ir.Expression
	body       []ir.Statement
}

func (builder *libraryArrayBuilder) local(name string, of ir.Type) int {
	local := len(builder.lowering.result.Locals)
	builder.lowering.result.Locals = append(
		builder.lowering.result.Locals,
		ir.Local{Name: name, Type: of, Function: builder.function},
	)
	return local
}

func (builder *libraryArrayBuilder) read(local int) ir.Expression {
	return ir.Read{Local: local, Of: builder.lowering.result.Locals[local].Type}
}

func (builder *libraryArrayBuilder) declare(name string, value ir.Expression) int {
	local := builder.local(name, value.Type())
	builder.body = append(builder.body, ir.Declare{Local: local, Value: value})
	return local
}

func (builder *libraryArrayBuilder) finish(name string, result ir.Expression) ir.Expression {
	if builder.function != len(builder.lowering.result.Functions) {
		// Invariant: a helper takes the next function's index when it's begun and adds itself when it's finished, so
		// one finished in between holds its index, and this one's locals and calls would name the other.
		panic("lower: a helper named " + name + " was begun before another was finished")
	}
	builder.body = append(builder.body, ir.Return{Value: result})
	builder.lowering.result.Functions = append(
		builder.lowering.result.Functions,
		ir.Function{Name: name, Parameters: builder.parameters, Returns: result.Type(), Body: builder.body},
	)
	return ir.Call{Function: builder.function, Arguments: builder.arguments, Returns: result.Type()}
}
