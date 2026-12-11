package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// forIn takes a snapshot of a fixed plain object's actual keys. Shapes cannot gain or lose fields,
// and prototypes cannot be mutated, so this is JavaScript's enumeration throughout the loop.
func (lowering *lowering) forIn(node *ast.Node) ([]ir.Statement, error) {
	statement := node.AsForInOrOfStatement()
	proven := lowering.checker.GetTypeAtLocation(statement.Expression)
	if lowering.isArrayType(proven) || checker.IsTupleType(proven) {
		return nil, lowering.notYet(
			statement.Expression,
			"for...in over an array (holes and own enumerable properties are not represented; use for...of for elements)",
		)
	}
	// Structural types can hide an array, and synthetic undefined spread fields are not real keys.
	// Require a plain literal origin, including aliases. This deliberately refuses parameters and
	// calls until their possible shapes and property presence can be proved.
	isRecord := lowering.recordElement(proven) != nil
	_, construction := lowering.constructionJson(ast.SkipParentheses(statement.Expression))
	// A readonly view held as the object it views enumerates what Object.keys over it does: the
	// object's own keys, array indexes first, absent slots and # names left out (adamic_object_keys).
	// No prototype carries an enumerable name in a closed program, and an array is never held as one.
	view := lowering.readonlyObjectView(proven)
	if !isRecord &&
		!construction &&
		!view &&
		!lowering.plainEnumerableObject(statement.Expression, map[*ast.Symbol]bool{}) {
		return nil, lowering.notYet(
			statement.Expression,
			"for...in without a proven fixed plain-object origin (arrays, prototypes and absent synthetic fields cannot be enumerated soundly)",
		)
	}
	object, expressionError := lowering.expression(statement.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if object.Type() != ir.Object && object.Type() != ir.Record {
		return nil, lowering.notYet(statement.Expression, "for...in over a value that is not a plain object")
	}
	loop := ir.ForOf{Iterable: ir.ObjectKeys{Object: object}, Element: ir.String}
	var recordLocal int
	if isRecord {
		recordLocal = len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "record", Type: ir.Record, Function: lowering.functionIndex},
		)
		// forInKeys, not keys: the list is the loop's iterable and nothing else, never the program's to
		// change, so natively every loop over the record may read the same one until its key set changes
		// (runtime record.c's adamic_record_for_in_keys). Object.keys stays keys, a new array.
		loop.Iterable = ir.RecordCall{
			Method:    "forInKeys",
			Arguments: []ir.Expression{ir.Read{Local: recordLocal, Of: ir.Record}},
			Returns:   ir.Array,
		}
	}
	initializer := statement.Initializer
	var assignment ir.Statement
	var declareLocalError error
	if initializer.Kind == ast.KindVariableDeclarationList {
		if initializer.Flags&ast.NodeFlagsBlockScoped == 0 {
			return nil, &Refused{Where: lowering.program.Where(initializer), What: "var", Fix: "use const or let"}
		}
		declarations := initializer.AsVariableDeclarationList().Declarations.Nodes
		if len(declarations) != 1 || !ast.IsIdentifier(declarations[0].Name()) {
			return nil, lowering.notYet(initializer, "a for...in binding that is not one plain name")
		}
		loop.Local, declareLocalError = lowering.declareLocal(declarations[0].Name())
	} else {
		target := ast.SkipParentheses(initializer)
		local, found := lowering.local(target)
		if !ast.IsIdentifier(target) || !found || lowering.result.Locals[local].Type != ir.String {
			return nil, lowering.notYet(initializer, "a for...in assignment that is not a string variable")
		}
		loop.Local = len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "key", Type: ir.String, Function: lowering.functionIndex},
		)
		assignment = ir.Assign{
			Local:   local,
			Value:   ir.Read{Local: loop.Local, Of: ir.String},
			Checked: lowering.checked(local),
		}
	}
	if declareLocalError != nil {
		return nil, declareLocalError
	}
	body, statementError := lowering.statement(statement.Statement)
	if statementError != nil {
		return nil, statementError
	}
	if assignment != nil {
		loop.Body = append(loop.Body, assignment)
	}
	loop.Body = append(loop.Body, body...)
	if isRecord {
		loop.Body = []ir.Statement{ir.If{Condition: ir.RecordCall{Method: "hasOwn", Arguments: []ir.Expression{
			ir.Read{Local: recordLocal, Of: ir.Record},
			ir.Read{Local: loop.Local, Of: ir.String},
		}, Returns: ir.Boolean}, Then: loop.Body}}
		return []ir.Statement{ir.Declare{Local: recordLocal, Value: object}, loop}, nil
	}
	return []ir.Statement{loop}, nil
}

// plainEnumerableObject reports whether written, past parentheses, is an object a for...in lists the keys of
// soundly: an enum object, an object literal whose every key is proven, a cast or a choice of such, or a
// variable every assignment of which is one.
//
// Mutates: visiting is the chain of aliases being followed, each marked on the way in and cleared on the
// way out, so an alias that reaches itself stops.
func (lowering *lowering) plainEnumerableObject(written *ast.Node, visiting map[*ast.Symbol]bool) bool {
	node := ast.SkipParentheses(written)
	// Enum objects have a complete fixed shape, including numeric reverse keys.
	if lowering.enumObject(node) != nil {
		return true
	}
	if node.Kind == ast.KindAsExpression {
		return lowering.plainEnumerableObject(node.AsAsExpression().Expression, visiting)
	}
	if node.Kind == ast.KindConditionalExpression {
		branch := node.AsConditionalExpression()
		return lowering.plainEnumerableObject(branch.WhenTrue, visiting) &&
			lowering.plainEnumerableObject(branch.WhenFalse, visiting)
	}
	if node.Kind == ast.KindObjectLiteralExpression {
		for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
			switch property.Kind {
			case ast.KindSpreadAssignment:
				source := property.AsSpreadAssignment().Expression
				for _, field := range lowering.checker.GetPropertiesOfType(lowering.checker.GetTypeAtLocation(source)) {
					if field.Flags()&ast.SymbolFlagsOptional != 0 {
						return false
					}
				}
				if !lowering.plainEnumerableObject(source, visiting) {
					return false
				}
			case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
				// The key as the literal's own lowering names it (objectLiteral: methodName, then numericFieldName),
				// so a computed key is read as the literal it's proven to be or not at all. Node.Text on a computed
				// name panics ("Unhandled case in Node.Text: *ast.ComputedPropertyName", #ttkhftg), and a key the
				// literal can't name isn't a proven shape: the for...in stops in this rule's words. A symbol key
				// is never one for...in enumerates, so it isn't proven either.
				name, known := lowering.methodName(property)
				if !known {
					name, known = lowering.numericFieldName(node, property)
				}
				if !known ||
					name == iteratorSlot ||
					strings.ContainsRune(name, 0) ||
					(property.Kind == ast.KindPropertyAssignment && name == "__proto__") {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !ast.IsIdentifier(node) {
		return false
	}
	// Optional structural fields can be absent in the runtime shape; writing them would add keys.
	for _, field := range lowering.checker.GetPropertiesOfType(lowering.checker.GetTypeAtLocation(node)) {
		if field.Flags()&ast.SymbolFlagsOptional != 0 {
			return false
		}
	}
	symbol := lowering.symbol(node)
	if symbol == nil || visiting[symbol] || len(symbol.Declarations()) != 1 {
		return false
	}
	declaration := symbol.Declarations()[0]
	if declaration.Kind != ast.KindVariableDeclaration || declaration.AsVariableDeclaration().Initializer == nil {
		return false
	}
	visiting[symbol] = true
	defer delete(visiting, symbol)
	if !lowering.plainEnumerableObject(declaration.AsVariableDeclaration().Initializer, visiting) {
		return false
	}
	// Every assignment must have another proved plain-object origin. An alias may be assigned in
	// another module, but imported bindings are immutable and writes into object fields keep shape.
	safe := true
	var visit ast.Visitor
	visit = func(inner *ast.Node) bool {
		if !safe {
			return true
		}
		if inner.Kind == ast.KindBinaryExpression {
			binary := inner.AsBinaryExpression()
			if ast.IsIdentifier(ast.SkipParentheses(binary.Left)) &&
				lowering.symbol(ast.SkipParentheses(binary.Left)) == symbol &&
				binary.OperatorToken.Kind == ast.KindEqualsToken {
				safe = lowering.plainEnumerableObject(binary.Right, visiting)
			}
			if binary.OperatorToken.Kind == ast.KindEqualsToken && !ast.IsIdentifier(ast.SkipParentheses(binary.Left)) {
				var target ast.Visitor
				target = func(part *ast.Node) bool {
					if ast.IsIdentifier(part) && lowering.valueSymbol(part) == symbol {
						safe = false
					}
					return part.ForEachChild(target)
				}
				if binary.Left.Kind == ast.KindArrayLiteralExpression ||
					binary.Left.Kind == ast.KindObjectLiteralExpression {
					binary.Left.ForEachChild(target)
				}
			}
		}
		return inner.ForEachChild(visit)
	}
	ast.GetSourceFileOfNode(declaration).AsNode().ForEachChild(visit)
	return safe
}
