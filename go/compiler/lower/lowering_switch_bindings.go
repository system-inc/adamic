package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// initializeLocal runs a lexical declaration. Switch bindings already have storage: writing the
// value initializes them only after the initializer has finished, including any calls it makes.
func (lowering *lowering) initializeLocal(local int, value ir.Expression) []ir.Statement {
	ready := lowering.result.Locals[local].Ready
	if ready == 0 {
		return []ir.Statement{ir.Declare{Local: local, Value: value}}
	}
	if value == nil {
		// No initializer still ends the dead zone. Storage already holds its zero representation.
		return []ir.Statement{ir.Assign{Local: ready - 1, Value: ir.BooleanConstant{Value: true}}}
	}
	return []ir.Statement{
		ir.Assign{Local: local, Value: value},
		ir.Assign{Local: ready - 1, Value: ir.BooleanConstant{Value: true}},
	}
}

// switchBindings creates the one lexical environment shared by every case. Every variable's
// storage and readiness cell exists before a function can capture it. Functions are hoisted and
// initialized at entry; let and const remain unready until execution reaches their declarations.
func (lowering *lowering) switchBindings(block *ast.Node) ([]ir.Statement, error) {
	var storage []ir.Statement
	var functions []*ast.Node
	var bind func(*ast.Node) error
	bind = func(name *ast.Node) error {
		if name.Kind == ast.KindArrayBindingPattern || name.Kind == ast.KindObjectBindingPattern {
			for _, element := range name.AsBindingPattern().Elements.Nodes {
				if !skipped(element) {
					if bindError := bind(element.Name()); bindError != nil {
						return bindError
					}
				}
			}
			return nil
		}
		local, declareLocalError := lowering.declareLocal(name)
		if declareLocalError != nil {
			return declareLocalError
		}
		ready := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: name.Text() + "_ready", Type: ir.Boolean, Function: lowering.functionIndex},
		)
		lowering.result.Locals[local].Ready = ready + 1
		storage = append(
			storage,
			ir.Declare{Local: ready, Value: ir.BooleanConstant{Value: false}},
			ir.Declare{Local: local},
		)
		return nil
	}
	for _, clause := range block.AsCaseBlock().Clauses.Nodes {
		for _, statement := range clause.CaseOrDefaultClauseData().Statements.Nodes {
			switch statement.Kind {
			case ast.KindVariableStatement:
				for _, declaration := range statement.AsVariableStatement().DeclarationList.AsVariableDeclarationList().
					Declarations.Nodes {
					if bindError := bind(declaration.Name()); bindError != nil {
						return nil, bindError
					}
				}
			case ast.KindFunctionDeclaration:
				if bindError := bind(statement.Name()); bindError != nil {
					return nil, bindError
				}
				functions = append(functions, statement)
			}
		}
	}
	for _, declaration := range functions {
		value, functionExpressionError := lowering.functionExpression(declaration)
		if functionExpressionError != nil {
			return nil, functionExpressionError
		}
		local := lowering.locals[lowering.symbol(declaration.Name())]
		storage = append(storage, lowering.initializeLocal(local, value)...)
	}
	return storage, nil
}
