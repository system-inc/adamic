package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

func typedArrayName(kind ir.Type) string {
	switch kind {
	case ir.Uint16Array:
		return "Uint16Array"
	case ir.Uint8Array:
		return "Uint8Array"
	case ir.Int32Array:
		return "Int32Array"
	case ir.Float64Array:
		return "Float64Array"
	}
	return "typed array"
}

// typedArrayKind is a library typed array's kind, and 0 for a node:buffer Buffer. It stays
// Buffer-blind on purpose: what asks it is what a Buffer doesn't share with a Uint8Array. Its
// methods (toString, from libraryNodeBuffer), its writes (buffer_set, which drops a write out of
// bounds as Node does, where a typed write panics) and every relation (sameKeeping), where a
// Buffer and a Uint8Array are different objects at every depth though both are held as one.
func (l *lowering) typedArrayKind(proven *checker.Type) ir.Type {
	for _, kind := range []ir.Type{ir.Uint8Array, ir.Uint16Array, ir.Int32Array, ir.Float64Array} {
		if l.isLibraryType(proven, typedArrayName(kind)) {
			return kind
		}
	}
	return 0
}

// typedArrayStorage is how a value's elements are held: a typed array's kind, and Uint8Array for a
// Buffer, which is one natively as it is on Node. Element reads, length and for-of ask this, since
// they read the storage alike; everything else asks typedArrayKind.
func (l *lowering) typedArrayStorage(proven *checker.Type) ir.Type {
	if l.nodeBufferType(proven, "Buffer") {
		return ir.Uint8Array
	}
	return l.typedArrayKind(proven)
}

// Reject unsupported buffer facilities while their library identity is still visible.
func (l *lowering) typedArrayUnsupported(node *ast.Node) error {
	if node.Kind == ast.KindTypeReference {
		proven := l.checker.GetTypeAtLocation(node)
		if l.isLibraryType(proven, "SharedArrayBuffer") {
			return l.notYet(node, "sharing typed arrays across parallel tasks")
		}
		for _, name := range []string{
			"ArrayBuffer",
			"DataView",
			"Int8Array",
			"Uint8ClampedArray",
			"Int16Array",
			"Uint32Array",
			"Float32Array",
			"BigInt64Array",
			"BigUint64Array",
		} {
			if l.isLibraryType(proven, name) {
				return l.notYet(node, "typed array facility "+name)
			}
		}
	}
	if node.Kind == ast.KindNewExpression {
		made := node.AsNewExpression()
		if l.isLibraryGlobal(made.Expression, "SharedArrayBuffer") {
			return l.notYet(node, "sharing typed arrays across parallel tasks")
		}
		if l.isLibraryGlobal(made.Expression, "ArrayBuffer") {
			if made.Arguments != nil && len(made.Arguments.Nodes) > 1 {
				return l.notYet(node, "resizable ArrayBuffer buffers")
			}
			return l.notYet(node, "ArrayBuffer")
		}
		if l.isLibraryGlobal(made.Expression, "DataView") {
			return l.notYet(node, "DataView")
		}
		for _, name := range []string{
			"Int8Array",
			"Uint8ClampedArray",
			"Int16Array",
			"Uint32Array",
			"Float32Array",
			"BigInt64Array",
			"BigUint64Array",
		} {
			if l.isLibraryGlobal(made.Expression, name) {
				return l.notYet(node, "typed array element type "+name)
			}
		}
	}
	if node.Kind == ast.KindPropertyAccessExpression {
		access := node.AsPropertyAccessExpression()
		if kind := l.typedArrayKind(
			l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression)),
		); kind != 0 && access.Name().Text() == "buffer" {
			return l.notYet(node, "constructing a view over another view's buffer")
		}
	}
	return nil
}

func init() { refusalRules.register(1600, "typedArrayUnsupported", (*lowering).typedArrayUnsupported) }

func (l *lowering) typedArrayExpression(node *ast.Node) (ir.Expression, bool, error) {
	if typedArrayUnsupportedError := l.typedArrayUnsupported(node); typedArrayUnsupportedError != nil {
		return nil, true, typedArrayUnsupportedError
	}
	switch node.Kind {
	case ast.KindNewExpression:
		made := node.AsNewExpression()
		for _, kind := range []ir.Type{ir.Uint8Array, ir.Uint16Array, ir.Int32Array, ir.Float64Array} {
			if !l.isLibraryGlobal(made.Expression, typedArrayName(kind)) {
				continue
			}
			var arguments []*ast.Node
			if made.Arguments != nil {
				arguments = made.Arguments.Nodes
			}
			if len(arguments) > 1 {
				return nil, true, l.notYet(node, "constructing a typed array view over a buffer")
			}
			if len(arguments) == 0 {
				return ir.TypedArrayNew{Of: kind, Source: ir.NumberConstant{Value: 0}}, true, nil
			}
			if literal := ast.SkipParentheses(arguments[0]); literal.Kind == ast.KindArrayLiteralExpression &&
				len(literal.AsArrayLiteralExpression().Elements.Nodes) == 0 {
				return ir.TypedArrayNew{
					Of:        kind,
					Source:    ir.ArrayLiteral{Element: ir.Number},
					FromArray: true,
				}, true, nil
			}
			source, expressionError := l.expression(arguments[0])
			if expressionError != nil {
				return nil, true, expressionError
			}
			if source.Type() == ir.Number {
				return ir.TypedArrayNew{Of: kind, Source: source}, true, nil
			}
			if source.Type() != ir.Array {
				return nil, true, l.notYet(node, "constructing a typed array from other than a length or number[]")
			}
			element, elementTypeError := l.elementType(arguments[0])
			if elementTypeError != nil {
				return nil, true, elementTypeError
			}
			if element != ir.Number {
				return nil, true, l.notYet(node, "constructing a typed array from other than number[]")
			}
			return ir.TypedArrayNew{Of: kind, Source: source, FromArray: true}, true, nil
		}
	case ast.KindPropertyAccessExpression:
		access := node.AsPropertyAccessExpression()
		receiver := l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression))
		kind := l.typedArrayStorage(receiver)
		if kind == 0 || (l.nodeBufferType(receiver, "Buffer") && access.Name().Text() != "length") {
			// A Buffer's other members are its own (library_node_buffer.go).
			break
		}
		// A guarded optional chain's steps read as plain ones (optional_chain.go).
		if access.QuestionDotToken == nil && l.inOptionalChain(node) {
			return nil, true, l.notYet(node, "an optional chain longer than one step")
		}
		member := access.Name().Text()
		if member != "length" && !(kind == ir.Uint16Array && member == "byteLength") {
			return nil, true, l.notYet(node, "typed array member "+access.Name().Text())
		}
		array, expressionError := l.expression(access.Expression)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if member == "byteLength" {
			if l.questionDot(node) {
				return nil, true, l.notYet(node, "optional typed array byteLength access")
			}
			return ir.Binary{
				Operator: ir.Multiply,
				Left:     ir.Length{Array: array},
				Right:    ir.NumberConstant{Value: 2},
			}, true, nil
		}
		return ir.Length{Array: array, Optional: l.questionDot(node)}, true, nil
	case ast.KindElementAccessExpression:
		access := node.AsElementAccessExpression()
		if l.typedArrayStorage(l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression))) == 0 {
			break
		}
		if access.QuestionDotToken == nil && l.inOptionalChain(node) {
			value, optionalIndexContinuationError := l.optionalIndexContinuation(node)
			return value, true, optionalIndexContinuationError
		}
		if l.questionDot(node) {
			array, expressionError := l.expression(access.Expression)
			if expressionError != nil {
				return nil, true, expressionError
			}
			value, optionalIndexError := l.optionalIndex(node, array)
			return value, true, optionalIndexError
		}
		array, expressionError := l.expression(access.Expression)
		if expressionError != nil {
			return nil, true, expressionError
		}
		index, expressionError := l.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if index.Type() != ir.Number {
			return nil, true, l.notYet(node, "a typed array index that isn't a number")
		}
		read := ir.Expression(ir.ArrayIndex{Array: array, Index: index, Element: ir.Number})
		// A Buffer's read past its end is undefined, as on Node, and its read stays the one it had as a
		// plain array, which defined leaves unchecked for a number: String(buffer[9]) prints undefined
		// there, where the typed read's check would panic.
		buffer := l.nodeBufferType(
			l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression)),
			"Buffer",
		)
		if held, _ := l.representation(
			l.checker.GetTypeAtLocation(node),
		); held == ir.Number && !buffer && !l.acceptsUndefined(node) {
			read = ir.Unwrap{Value: read}
		}
		return read, true, nil
	case ast.KindCallExpression:
		call := node.AsCallExpression()
		callee := ast.SkipParentheses(call.Expression)
		if callee.Kind != ast.KindPropertyAccessExpression {
			break
		}
		receiver := callee.AsPropertyAccessExpression().Expression
		// Buffer-blind: a Buffer's calls are libraryNodeBuffer's.
		kind := l.typedArrayKind(l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(receiver)))
		if kind == 0 {
			break
		}
		if optionalCallError := l.optionalCall(node); optionalCallError != nil {
			return nil, true, optionalCallError
		}
		method := callee.Name().Text()
		args := call.Arguments.Nodes
		switch method {
		case "sort":
			if len(args) != 0 {
				return nil, true, l.notYet(node, "typed array sort with a comparator")
			}
		case "fill":
			if len(args) < 1 || len(args) > 3 {
				return nil, true, l.notYet(node, "typed array fill argument count")
			}
		case "set":
			if len(args) < 1 || len(args) > 2 {
				return nil, true, l.notYet(node, "typed array set argument count")
			}
		case "subarray":
			if len(args) > 2 {
				return nil, true, l.notYet(node, "typed array subarray argument count")
			}
		default:
			return nil, true, l.notYet(node, "typed array method "+method)
		}
		array, expressionError := l.expression(receiver)
		if expressionError != nil {
			return nil, true, expressionError
		}
		lowered := []ir.Expression{}
		for index, argument := range args {
			value, expressionError := l.expression(argument)
			if expressionError != nil {
				return nil, true, expressionError
			}
			if index == 0 && method == "set" {
				if value.Type() != kind {
					return nil, true, l.notYet(
						argument,
						"typed array set from a different element type or a plain array",
					)
				}
			} else if method == "fill" && index == 0 {
				if value.Type() != ir.Number {
					return nil, true, l.notYet(argument, "typed array fill with other than a number")
				}
			} else {
				// Optional numeric arguments may explicitly be undefined, as well as omitted.
				value = fit(value, ir.MaybeNumber)
				if value.Type() != ir.MaybeNumber {
					return nil, true, l.notYet(argument, "a typed array offset that isn't number or undefined")
				}
			}
			lowered = append(lowered, value)
		}
		switch method {
		case "sort":
			return ir.TypedArraySort{Array: array}, true, nil
		case "fill":
			return ir.TypedArrayFill{Array: array, Arguments: lowered}, true, nil
		case "set":
			return ir.TypedArraySet{Array: array, Arguments: lowered}, true, nil
		case "subarray":
			return ir.TypedArraySubarray{Array: array, Arguments: lowered}, true, nil
		}
	}
	return nil, false, nil
}

// typedArrayWrite is Buffer-blind: a Buffer's write is setIndex's buffer_set.
func (l *lowering) typedArrayWrite(target, valueNode *ast.Node) ([]ir.Statement, bool, error) {
	access := target.AsElementAccessExpression()
	if l.typedArrayKind(l.checker.GetTypeAtLocation(access.Expression)) == 0 {
		return nil, false, nil
	}
	array, expressionError := l.expression(access.Expression)
	if expressionError != nil {
		return nil, true, expressionError
	}
	index, expressionError := l.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, true, expressionError
	}
	value, expressionError := l.expression(valueNode)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if index.Type() != ir.Number || value.Type() != ir.Number {
		return nil, true, l.notYet(target, "a typed array write with nonnumeric index or value")
	}
	return []ir.Statement{
		ir.SetIndex{Array: array, Index: index, Value: value, Element: ir.Number, Site: l.writeSite(access.Expression)},
	}, true, nil
}

func (l *lowering) typedArrayForOf(node *ast.Node) ([]ir.Statement, bool, error) {
	statement := node.AsForInOrOfStatement()
	if l.typedArrayStorage(l.checker.GetTypeAtLocation(statement.Expression)) == 0 {
		return nil, false, nil
	}
	initializer := statement.Initializer
	if statement.AwaitModifier != nil {
		return nil, true, l.notYet(node, "for await over a typed array")
	}
	if initializer.Kind != ast.KindVariableDeclarationList || initializer.Flags&ast.NodeFlagsBlockScoped == 0 {
		return nil, true, l.notYet(initializer, "a typed array loop without a const or let declaration")
	}
	declarations := initializer.AsVariableDeclarationList().Declarations.Nodes
	if len(declarations) != 1 || !ast.IsIdentifier(declarations[0].Name()) {
		return nil, true, l.notYet(initializer, "a typed array loop without a plain element name")
	}
	array, expressionError := l.expression(statement.Expression)
	if expressionError != nil {
		return nil, true, expressionError
	}
	local, declareLocalError := l.declareLocal(declarations[0].Name())
	if declareLocalError != nil {
		return nil, true, declareLocalError
	}
	body, statementError := l.statement(statement.Statement)
	if statementError != nil {
		return nil, true, statementError
	}
	return []ir.Statement{ir.ForOf{Iterable: array, Element: ir.Number, Local: local, Body: body}}, true, nil
}

// set's ArrayLike<number> parameter is a library protocol, not a kept object view.
// Its dedicated lowering checks same-kind storage and never passes an object shape.
func (l *lowering) typedArraySetArgument(node *ast.Node) bool {
	for node.Parent != nil && node.Parent.Kind == ast.KindParenthesizedExpression {
		node = node.Parent
	}
	parent := node.Parent
	if parent == nil || parent.Kind != ast.KindCallExpression {
		return false
	}
	callee := ast.SkipParentheses(parent.AsCallExpression().Expression)
	if callee.Kind != ast.KindPropertyAccessExpression || callee.Name().Text() != "set" {
		return false
	}
	return l.typedArrayKind(
		l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(callee.AsPropertyAccessExpression().Expression)),
	) != 0
}
