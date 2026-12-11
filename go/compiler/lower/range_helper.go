package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// rangeHelper is a helper function in the IR, as libraryArrayBuilder's are, evaluating each operand once as an
// argument. It differs in when it takes its function index: at finish, not at the start. Its arms are built by
// lowering calls (unsetSpecialization, propertyRead) that may add helper functions of their own in between,
// which would leave an index taken at the start naming one of theirs. Until finish its parameters name no
// function.
type rangeHelper struct {
	lowering   *lowering
	parameters []int
	arguments  []ir.Expression
}

func (helper *rangeHelper) read(index int) ir.Expression {
	local := helper.parameters[index]
	return ir.Read{Local: local, Of: helper.lowering.result.Locals[local].Type}
}

// finish adds the helper with body and returns its call: a value of returns, or nothing when returns is 0.
func (helper *rangeHelper) finish(name string, body []ir.Statement, returns ir.Type) ir.Call {
	function := len(helper.lowering.result.Functions)
	for _, local := range helper.parameters {
		helper.lowering.result.Locals[local].Function = function
	}
	helper.lowering.result.Functions = append(
		helper.lowering.result.Functions,
		ir.Function{Name: name, Parameters: helper.parameters, Returns: returns, Body: body},
	)
	return ir.Call{Function: function, Arguments: helper.arguments, Returns: returns}
}
