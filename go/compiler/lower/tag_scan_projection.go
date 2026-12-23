package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// tagScanAllocationMarker names the one field of a projected allocation that carries the tag asked about.
const tagScanAllocationMarker = "tagged allocation"

type tagScanProducer struct {
	node *ast.Node
	why  string
}

// tagScanProjection is the private IR program one reach question builds (tagScanReach.reason).
type tagScanProjection struct {
	producers map[tagScanProducer]bool
	reach     *tagScanReach
	program   ir.Program
	locals    map[*ast.Symbol]ir.Read
	results   map[*ast.Node]ir.Read
}

func (projection *tagScanProjection) local() ir.Read {
	local := ir.Read{Local: len(projection.program.Locals), Of: ir.Object}
	projection.program.Locals = append(projection.program.Locals, ir.Local{Type: ir.Object})
	return local
}

func (projection *tagScanProjection) assign(local ir.Read, value ir.Expression) {
	projection.program.Main = append(projection.program.Main, ir.Assign{Local: local.Local, Value: value})
}

// Record the frontier without changing its representation in the graph.
func (projection *tagScanProjection) unknown(node *ast.Node, why string) ir.Expression {
	if node != nil {
		projection.producers[tagScanProducer{node, why}] = true
	}
	return ir.Read{}
}

func (projection *tagScanProjection) value(node *ast.Node) ir.Expression {
	unwrapped := tagScanUnwrap(node)
	if unwrapped == nil {
		return ir.Read{}
	}
	typeChecker := projection.reach.scan.checker
	switch unwrapped.Kind {
	case ast.KindNullKeyword:
		return ir.Null{}
	case ast.KindIdentifier:
		symbol := projection.reach.valueSymbol(unwrapped)
		if unwrapped.Text() == "undefined" && (symbol == nil || symbol == typeChecker.GetUndefinedSymbol() ||
			symbol.ValueDeclaration() != nil &&
				load.IsLibrary(ast.GetSourceFileOfNode(symbol.ValueDeclaration()))) {
			return ir.Undefined{}
		}
		return projection.binding(unwrapped, symbol)
	case ast.KindPropertyAccessExpression:
		if initializer := projection.reach.localField(unwrapped); initializer != nil {
			return projection.value(initializer)
		}
	case ast.KindObjectLiteralExpression, ast.KindNewExpression:
		if projection.reach.tagged(unwrapped) {
			return ir.ObjectLiteral{Fields: []ir.Field{{Name: tagScanAllocationMarker, Value: ir.Null{}}}}
		}
		if unwrapped.Kind == ast.KindObjectLiteralExpression {
			literal := typeChecker.GetTypeAtLocation(unwrapped)
			if property := typeChecker.GetPropertyOfType(literal, projection.reach.scan.tag); property != nil &&
				!tagScanLiteralType(typeChecker.GetTypeOfSymbol(property)) {
				return projection.unknown(unwrapped, "allocation tag is not a known literal")
			}
			unsupported := false
			for _, property := range unwrapped.AsObjectLiteralExpression().Properties.Nodes {
				if property.Kind == ast.KindSpreadAssignment ||
					property.Name() != nil && property.Name().Kind == ast.KindComputedPropertyName {
					projection.unknown(property, property.Kind.String())
					unsupported = true
				}
			}
			if unsupported {
				return ir.Read{}
			}
			return ir.ObjectLiteral{}
		}
	case ast.KindArrayLiteralExpression:
		return ir.ObjectLiteral{}
	case ast.KindConditionalExpression:
		branch := unwrapped.AsConditionalExpression()
		return ir.Conditional{WhenTrue: projection.value(branch.WhenTrue), WhenNot: projection.value(branch.WhenFalse)}
	case ast.KindBinaryExpression:
		binary := unwrapped.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsToken, ast.KindCommaToken:
			return projection.value(binary.Right)
		case ast.KindBarBarToken,
			ast.KindAmpersandAmpersandToken,
			ast.KindQuestionQuestionToken,
			ast.KindBarBarEqualsToken,
			ast.KindAmpersandAmpersandEqualsToken,
			ast.KindQuestionQuestionEqualsToken:
			return ir.Conditional{WhenTrue: projection.value(binary.Left), WhenNot: projection.value(binary.Right)}
		}
	case ast.KindCallExpression:
		callee := tagScanUnwrap(unwrapped.Expression())
		arguments := unwrapped.Arguments()
		if name := tagScanAccessName(callee); name != nil && name.Text() == "create" &&
			len(arguments) == 1 && tagScanUnwrap(arguments[0]).Kind == ast.KindNullKeyword &&
			projection.reach.scan.builtinMember(callee, name) == "Object.create" {
			return ir.ObjectLiteral{}
		}
		if owner := projection.reach.function(callee); owner != nil {
			if len(projection.reach.writes[projection.reach.valueSymbol(callee)]) != 0 {
				return projection.unknown(unwrapped, "callee binding is reassigned")
			}
			if reason := projection.reach.untrackedReturn(owner); reason != "" {
				return projection.unknown(unwrapped, reason)
			}
			index, returned := projection.reach.returnedParameter(owner, callee)
			if returned && index < len(arguments) {
				// Spreads before or at the parameter can shift its argument.
				for _, argument := range arguments[:index+1] {
					if argument.Kind == ast.KindSpreadElement {
						return projection.unknown(argument, "spread in call returning a parameter")
					}
				}
				return projection.value(arguments[index])
			}
			return projection.result(owner)
		}
	}
	return projection.unknown(unwrapped, unwrapped.Kind.String())
}

func (projection *tagScanProjection) binding(reference *ast.Node, symbol *ast.Symbol) ir.Expression {
	if symbol == nil || symbol.ValueDeclaration() == nil {
		return projection.unknown(reference, "identifier without a resolved declaration")
	}
	if local, exists := projection.locals[symbol]; exists {
		return local
	}
	local := projection.local()
	projection.locals[symbol] = local
	for _, write := range projection.reach.writes[symbol] {
		if write.source == nil {
			projection.assign(local, projection.unknown(write.site, write.site.Kind.String()+" assignment target"))
		} else {
			projection.assign(local, projection.value(write.source))
		}
	}
	declaration := symbol.ValueDeclaration()
	switch declaration.Kind {
	case ast.KindVariableDeclaration:
		list := declaration.Parent
		statement := list.Parent
		switch {
		case declaration.Initializer() != nil:
			projection.assign(local, projection.value(declaration.Initializer()))
		case tagScanAmbient(declaration):
			projection.assign(local, projection.unknown(declaration, "ambient variable"))
		case list.Kind == ast.KindVariableDeclarationList && list.Flags&ast.NodeFlagsConst == 0:
			projection.assign(local, ir.Undefined{})
		default:
			projection.assign(local, projection.unknown(declaration, "variable without initializer"))
		}
		if (tagScanAmbient(declaration) && declaration.Initializer() != nil) || len(symbol.Declarations()) != 1 ||
			statement.Kind == ast.KindForInStatement || statement.Kind == ast.KindForOfStatement ||
			statement.Kind == ast.KindVariableStatement && list.Flags&ast.NodeFlagsConst == 0 &&
				(statement.Parent.Kind == ast.KindSourceFile &&
					!ast.IsExternalModule(ast.GetSourceFileOfNode(declaration)) ||
					ast.HasSyntacticModifier(statement, ast.ModifierFlagsExport)) {
			projection.assign(local, projection.unknown(declaration, "variable binding with untracked writes"))
		}
	case ast.KindParameter:
		projection.parameter(local, declaration)
	default:
		projection.assign(local, projection.unknown(declaration, declaration.Kind.String()))
	}
	return local
}

func (projection *tagScanProjection) parameter(local ir.Read, declaration *ast.Node) {
	owner := declaration.Parent
	if owner.Kind != ast.KindFunctionDeclaration || owner.Body() == nil {
		projection.assign(local, projection.unknown(declaration, "parameter of an unprojected callable"))
		return
	}
	position := 0
	for _, parameter := range owner.Parameters() {
		if parameter == declaration {
			break
		}
		if !ast.IsThisParameter(parameter) {
			position++
		}
	}
	if projection.reach.escaped[owner] || tagFixedHasOutsideCallers(owner) ||
		ast.IsThisParameter(declaration) || declaration.AsParameterDeclaration().DotDotDotToken != nil {
		projection.assign(local, projection.unknown(declaration, "parameter with untracked callers or arguments"))
	}
	if len(projection.reach.calls[owner]) == 0 && declaration.Initializer() == nil {
		projection.unknown(declaration, "parameter without tracked arguments")
	}
	if initializer := declaration.Initializer(); initializer != nil {
		projection.assign(local, projection.value(initializer))
	}
	for _, call := range projection.reach.calls[owner] {
		arguments := call.Arguments()
		if position >= len(arguments) {
			projection.assign(local, projection.unknown(call, "call omits the projected argument"))
			continue
		}
		var value *ast.Node
		for index, argument := range arguments[:position+1] {
			if argument.Kind == ast.KindSpreadElement {
				projection.unknown(argument, "spread argument")
				break
			}
			if index == position {
				value = argument
			}
		}
		projection.assign(local, projection.value(value))
	}
}

// Escapes affect parameter sources. A direct call to this body still has
// exactly the return expressions below as result producers.
func (projection *tagScanProjection) result(owner *ast.Node) ir.Expression {
	if local, exists := projection.results[owner]; exists {
		return local
	}
	local := projection.local()
	projection.results[owner] = local
	for _, result := range projection.reach.returns[owner] {
		if result == nil {
			projection.assign(local, projection.unknown(owner.Name(), "function can return without a value"))
		} else {
			projection.assign(local, projection.value(result))
		}
	}
	return local
}
