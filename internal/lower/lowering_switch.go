package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

type switchGroup struct {
	tests     []ir.Expression
	body      []ir.Statement
	isDefault bool
}

// switchBodyLeaves recognizes bodies that cannot reach a following group. Missing a form only
// selects the general lowering; it never removes a possible fallthrough edge.
func switchBodyLeaves(body []ir.Statement) bool {
	if len(body) == 0 {
		return false
	}
	switch statement := body[len(body)-1].(type) {
	case ir.Break, ir.Continue, ir.Return, ir.Throw, ir.Panic:
		return true
	case ir.Block:
		return switchBodyLeaves(statement.Body)
	case ir.If:
		return switchBodyLeaves(statement.Then) && switchBodyLeaves(statement.Else)
	case ir.Try:
		return (statement.HasFinally && switchBodyLeaves(statement.Finally)) ||
			(switchBodyLeaves(statement.Body) && (!statement.HasCatch || switchBodyLeaves(statement.Catch)))
	default:
		// Any other last statement may run on into the next group.
	}
	return false
}

// fallthroughSwitch first chooses the entry group in source test order, with default only as a
// fallback. The entered body and every later body then run in one breakable switch, until an abrupt
// exit leaves it. Bodies are emitted once, so their locals, ownership and flow points are not cloned.
func (lowering *lowering) fallthroughSwitch(
	value ir.Expression,
	groups []switchGroup,
	unmatchedCheck ir.Statement,
) []ir.Statement {
	entry := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "switch_entry", Type: ir.Number, Function: lowering.functionIndex},
	)
	dispatch := ir.Switch{Value: value}
	if unmatchedCheck != nil {
		// An open enum can reach a checker-never default only when no case matched.
		// Falling through from a matched case must still execute the default body.
		dispatch.Default = []ir.Statement{unmatchedCheck}
	}
	bodies := []ir.Statement{}
	for index, group := range groups {
		position := ir.NumberConstant{Value: float64(index)}
		choose := []ir.Statement{ir.Assign{Local: entry, Value: position}}
		if len(group.tests) > 0 {
			dispatch.Cases = append(dispatch.Cases, ir.Case{Tests: group.tests, Body: choose})
		}
		if group.isDefault {
			// Each branch owns its statement addresses, including instrumentation points.
			dispatch.Default = append(dispatch.Default, ir.Assign{Local: entry, Value: position})
		}
		if len(group.body) > 0 {
			bodies = append(bodies, ir.If{
				Condition: ir.Binary{
					Operator: ir.LessOrEqual,
					Left:     ir.Read{Local: entry, Of: ir.Number},
					Right:    position,
				},
				Then: group.body,
			})
		}
	}
	return []ir.Statement{ir.Block{Body: []ir.Statement{
		ir.Declare{Local: entry, Value: ir.NumberConstant{Value: float64(len(groups))}},
		dispatch,
		ir.Switch{Value: ir.BooleanConstant{Value: true}, Default: bodies},
	}}}
}

// switchStatement preserves ordered case expression evaluation.
func (lowering *lowering) switchStatement(node *ast.Node) ([]ir.Statement, error) {
	statement := node.AsSwitchStatement()
	if enumSwitchError := lowering.enumSwitch(node); enumSwitchError != nil {
		return nil, enumSwitchError
	}
	value, expressionError := lowering.expression(statement.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	nullishNumeric := lowering.nullishNumericSwitch(statement, value.Type())
	storage, switchBindingsError := lowering.switchBindings(statement.CaseBlock)
	if switchBindingsError != nil {
		return nil, switchBindingsError
	}
	original := value
	held := -1
	if len(storage) > 0 || nullishNumeric {
		// The discriminant runs outside the case block's lexical environment.
		held = len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "switch_value", Type: value.Type(), Function: lowering.functionIndex},
		)
		value = ir.Read{Local: held, Of: value.Type()}
	}
	lowered := ir.Switch{Value: value}
	groups := []switchGroup{}
	prefix := []ir.Statement{}
	identity := lowering.enumIdentity(lowering.checker.GetTypeAtLocation(statement.Expression))
	checkedDefault := lowering.numericEnum(identity) &&
		lowering.enumSwitchCovered(node) &&
		!lowering.enumDefaultUnreachable(node)
	var neverCheck ir.Statement
	if checkedDefault {
		if enumSwitchScrutineeGapError := lowering.enumSwitchScrutineeGap(
			statement.Expression,
		); enumSwitchScrutineeGapError != nil {
			return nil, enumSwitchScrutineeGapError
		}
		// The unmatched edge is never to the checker, including an implicit default. Hold the
		// scrutinee once so the check names the original value without repeating its effects.
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "enum_switch_value", Type: value.Type(), Function: lowering.functionIndex},
		)
		prefix = append(prefix, ir.Declare{Local: local, Value: value})
		value = ir.Read{Local: local, Of: value.Type()}
		lowered.Value = value
		neverCheck = ir.Evaluate{Value: lowering.enumNeverCheck(statement.Expression, value, identity)}
		lowered.Default = []ir.Statement{neverCheck}
	}
	tests := []ir.Expression{}
	defaultPending := false
	for _, clause := range statement.CaseBlock.AsCaseBlock().Clauses.Nodes {
		isDefault := clause.Kind == ast.KindDefaultClause
		if isDefault &&
			len(tests) == 0 &&
			lowering.enumDefaultUnreachable(node) &&
			(len(groups) == 0 || switchBodyLeaves(groups[len(groups)-1].body)) {
			continue
		}
		if !isDefault {
			test, caseLabelError := lowering.caseLabel(clause.AsCaseOrDefaultClause().Expression)
			if caseLabelError != nil {
				return nil, caseLabelError
			}

			// Adamic, Nov 24 2026, #bbssdcy item 15: numeric switches may hold nullish
			// values and use numeric constants or undefined as labels. Other mixed storage stays out.
			compatible := test.Type() == value.Type()
			if nullishNumeric {
				compatible = nullishNumericLabel(test)
			}
			if !compatible {
				return nil, lowering.notYet(clause, "a case whose type differs from the switch's")
			}
			tests = append(tests, test)
		}
		body, statementsError := lowering.statements(clause.AsCaseOrDefaultClause().Statements.Nodes)
		if statementsError != nil {
			return nil, statementsError
		}
		defaultPending = defaultPending || isDefault
		if len(body) == 0 {
			// Empty labels enter the next body, including labels on either side of default.
			continue
		}
		groups = append(groups, switchGroup{tests: tests, body: body, isDefault: defaultPending})
		if defaultPending {
			lowered.Default = body
		}
		if len(tests) > 0 {
			// Default is a fallback position, but its grouped tests still compete in source order.
			lowered.Cases = append(lowered.Cases, ir.Case{Tests: tests, Body: body})
		}
		tests = []ir.Expression{}
		defaultPending = false
	}
	if len(tests) > 0 {
		// A trailing empty label matches and leaves the switch without running default.
		lowered.Cases = append(lowered.Cases, ir.Case{Tests: tests})
	}
	if len(tests) > 0 || defaultPending {
		groups = append(groups, switchGroup{tests: tests, isDefault: defaultPending})
	}
	result := []ir.Statement{lowered}
	if nullishNumeric {
		guard := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "switch_nullish", Type: ir.Boolean, Function: lowering.functionIndex},
		)
		prefix = append(prefix, ir.Declare{Local: guard, Value: ir.Binary{
			Operator: ir.Or, Left: ir.IsNull{Value: value}, Right: ir.IsUndefined{Value: value},
		}})
		nullish := ir.Read{Local: guard, Of: ir.Boolean}
		for _, group := range groups {
			for index, label := range group.tests {
				group.tests[index] = nullishNumericTest(value, nullish, label)
			}
		}
		result = lowering.fallthroughSwitch(ir.BooleanConstant{Value: true}, groups, neverCheck)
	} else if checkedDefault {
		result = lowering.fallthroughSwitch(value, groups, neverCheck)
	} else {
		for index, group := range groups {
			if (group.isDefault && len(group.tests) > 0) ||
				(index+1 < len(groups) && len(group.body) > 0 && !switchBodyLeaves(group.body)) {
				result = lowering.fallthroughSwitch(value, groups, nil)
				break
			}
		}
	}
	result = append(prefix, result...)
	if held >= 0 {
		body := []ir.Statement{ir.Declare{Local: held, Value: original}}
		body = append(body, storage...)
		body = append(body, result...)
		result = []ir.Statement{ir.Block{Body: body}}
	}
	return result, nil
}
