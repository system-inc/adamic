package lower

import (
	"math"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// stringPrototypeMethod recognizes the intrinsic, never a same-named local object.
func (lowering *lowering) stringPrototypeMethod(node *ast.Node) (string, bool) {
	member := ast.SkipParentheses(node)
	if member.Kind != ast.KindPropertyAccessExpression {
		return "", false
	}
	prototype := ast.SkipParentheses(member.AsPropertyAccessExpression().Expression)
	if prototype.Kind != ast.KindPropertyAccessExpression ||
		prototype.Name().Text() != "prototype" ||
		!lowering.isLibraryGlobal(prototype.AsPropertyAccessExpression().Expression, "String") {
		return "", false
	}
	return member.Name().Text(), true
}

// A typeof observation doesn't detach or call a method. An immediate intrinsic .call supplies this
// explicitly. Neither is the unbound-method hole, and every other method read stays refused.
func (lowering *lowering) stringMethodObservation(node *ast.Node) bool {
	_, intrinsic := lowering.stringPrototypeMethod(node)
	if !intrinsic {
		access := node.AsPropertyAccessExpression()
		intrinsic = lowering.isLibraryGlobal(access.Expression, "String")
	}
	if !intrinsic {
		return false
	}
	if len(
		lowering.checker.GetSignaturesOfType(lowering.checker.GetTypeAtLocation(node), checker.SignatureKindCall),
	) == 0 {
		return false
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil &&
		outer.Parent.Kind == ast.KindTaggedTemplateExpression &&
		outer.Parent.AsTaggedTemplateExpression().Tag == outer {
		return node.Name().Text() == "raw" &&
			lowering.isLibraryGlobal(node.AsPropertyAccessExpression().Expression, "String")
	}
	if outer.Parent != nil && outer.Parent.Kind == ast.KindTypeOfExpression {
		return true
	}
	if _, prototype := lowering.stringPrototypeMethod(node); !prototype {
		return false
	}
	return outer.Parent != nil &&
		outer.Parent.Kind == ast.KindPropertyAccessExpression &&
		outer.Parent.Name().Text() == "call" &&
		called(outer.Parent)
}

func (lowering *lowering) stringTypeOf(node *ast.Node) (ir.Expression, bool) {
	operand := ast.SkipParentheses(node.AsTypeOfExpression().Expression)
	if lowering.isLibraryGlobal(operand, "String") {
		return ir.StringConstant{Index: lowering.constant("function")}, true
	}
	if operand.Kind == ast.KindPropertyAccessExpression && lowering.stringMethodObservation(operand) {
		return ir.StringConstant{Index: lowering.constant("function")}, true
	}
	return nil, false
}

func (lowering *lowering) stringConversion(node *ast.Node) (ir.Expression, error) {
	if ast.SkipParentheses(node).Kind == ast.KindNullKeyword {
		return ir.StringConstant{Index: lowering.constant("null")}, nil
	}
	value, expressionError := lowering.expression(node)
	if expressionError != nil {
		return nil, expressionError
	}
	if lowering.checker.GetTypeAtLocation(node).Flags()&(checker.TypeFlagsVoid|checker.TypeFlagsUndefined) != 0 {
		return ir.Effects{
			Body:   []ir.Statement{ir.Evaluate{Value: value}},
			Result: ir.StringConstant{Index: lowering.constant("undefined")},
		}, nil
	}
	if _, member := value.(ir.PhantomMember); member {
		return lowering.phantomSpelling(value), nil
	}
	switch value.Type() {
	case ir.Number:
		return ir.NumberToString{Value: value}, nil
	case ir.Boolean:
		return ir.BooleanToString{Value: value}, nil
	case ir.MaybeNumber, ir.MaybeBoolean:
		return ir.MaybeToString{Value: value}, nil
	case ir.String:
		return lowering.spelled(node, value), nil
	case ir.Union:
		if lowering.writable(lowering.checker.GetTypeAtLocation(node)) || lowering.dynamicScalarProperty(node) {
			return ir.UnionToString{Value: value}, nil
		}
		// Only an unknown or an object: unknownView refuses a nullable reference where one flows in, so
		// its null and undefined are told apart, which another union holding a reference's may not be
		// (logical_and_reference_null.a).
		if dynamicObjectType(lowering.checker.GetTypeAtLocation(node)) {
			return lowering.toStringHint(value), nil
		}
	}
	if _, missing := value.(ir.Undefined); missing {
		return ir.StringConstant{Index: lowering.constant("undefined")}, nil
	}
	return nil, lowering.notYet(
		node,
		"String conversion of an object, array, map or function (ToPrimitive is not lowered)",
	)
}

func (lowering *lowering) libraryString(node *ast.Node) (ir.Expression, bool, error) {
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	written := node.AsCallExpression().Arguments.Nodes
	if lowering.isLibraryGlobal(callee, "String") {
		if len(written) == 0 {
			return ir.StringConstant{Index: lowering.constant("")}, true, nil
		}
		if len(written) != 1 {
			return nil, true, lowering.notYet(node, "String with spread or extra arguments")
		}
		value, stringConversionError := lowering.stringConversion(written[0])
		return value, true, stringConversionError
	}
	if callee.Kind != ast.KindPropertyAccessExpression {
		return nil, false, nil
	}
	receiver, name := callee.AsPropertyAccessExpression().Expression, callee.Name().Text()
	if lowering.isLibraryGlobal(receiver, "String") && name == "raw" {
		value, stringRawError := lowering.stringRaw(node, written)
		return value, true, stringRawError
	}
	if name == "call" {
		if method, intrinsic := lowering.stringPrototypeMethod(receiver); intrinsic {
			if len(written) == 0 {
				return nil, true, lowering.notYet(node, "String.prototype."+method+".call without a present receiver")
			}
			// Read as the instance makes it, and null asked of every member: a receiver typed T given
			// string | null, or a string | null union, may be null (#sq84qqh).
			proven := lowering.concrete(lowering.checker.GetTypeAtLocation(written[0]))
			if lowering.mayBeUndefined(written[0]) || lowering.includesNull(proven) {
				return nil, true, lowering.notYet(
					node,
					"String prototype call on null or undefined (its TypeError is not catchable natively yet)",
				)
			}
			if method == "toString" || method == "valueOf" {
				if proven.Flags()&checker.TypeFlagsStringLike == 0 {
					return nil, true, lowering.notYet(
						node,
						"String.prototype."+method+" on a non-string receiver (requires a String internal slot)",
					)
				}
			}
			value, stringConversionError := lowering.stringConversion(written[0])
			if stringConversionError != nil {
				return nil, true, stringConversionError
			}
			return lowering.libraryStringMethod(node, value, method, written[1:])
		}
	}
	if of, _ := lowering.representation(lowering.checker.GetTypeAtLocation(receiver)); of == ir.String {
		switch name {
		case "charAt", "substring", "substr", "concat", "toString", "valueOf":
			value, expressionError := lowering.expression(receiver)
			if expressionError != nil {
				return nil, true, expressionError
			}
			return lowering.libraryStringMethod(node, value, name, written)
		case "localeCompare":
			return nil, true, lowering.notYet(
				node,
				"localeCompare (Node uses locale collation, not ordinal UTF-16 order)",
			)
		}
	}
	return nil, false, nil
}

func (lowering *lowering) libraryStringMethod(
	node *ast.Node,
	value ir.Expression,
	name string,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	if name == "substr" {
		result, stringSubstrError := lowering.stringSubstr(node, value, written)
		return result, true, stringSubstrError
	}
	if name == "toString" || name == "valueOf" {
		if len(written) != 0 {
			return nil, true, lowering.notYet(node, name+" with arguments")
		}
		return value, true, nil
	}
	if name == "concat" {
		parts := []ir.Expression{value}
		for _, argument := range written {
			part, stringConversionError := lowering.stringConversion(argument)
			if stringConversionError != nil {
				return nil, true, stringConversionError
			}
			parts = append(parts, part)
		}
		return ir.Concat{Parts: parts}, true, nil
	}
	shape, known := stringMethods[name]
	if name == "trim" {
		shape.arguments = nil
		shape.optional = 0
		known = true
	}
	if name == "charCodeAt" || name == "charAt" {
		shape.arguments = []ir.Type{ir.Number}
		shape.optional = 1
		known = true
	}
	if name == "substring" {
		shape.arguments = []ir.Type{ir.Number, ir.Number}
		shape.optional = 2
		known = true
	}
	if name == "lastIndexOf" {
		shape.arguments = []ir.Type{ir.String, ir.Number}
		shape.optional = 1
		known = true
	}
	if !known {
		return nil, true, lowering.notYet(node, "String.prototype."+name+" (no sound lowering for this method yet)")
	}
	if len(written) > len(shape.arguments) || len(written) < len(shape.arguments)-shape.optional {
		return nil, true, lowering.notYet(node, name+" with these arguments")
	}
	arguments := []ir.Expression{}
	for index, argument := range written {
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if fallback, optional := optionalStrings[name][index]; optional {
			lowered = lowering.orDefault(argument, lowered, fallback)
		}
		if (name == "slice" || name == "substring" || name == "lastIndexOf") && shape.arguments[index] == ir.Number {
			fallback := ir.NumberConstant{Value: 0}
			if index == 1 {
				fallback.Value = math.Inf(1)
			}
			if _, absent := lowered.(ir.Undefined); absent {
				lowered = fallback
			}
			if lowered.Type() == ir.MaybeNumber {
				lowered = ir.Coalesce{Value: lowered, Fallback: fallback, Of: ir.Number}
			}
		}
		if lowered.Type() != shape.arguments[index] {
			return nil, true, lowering.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	switch name {
	case "lastIndexOf":
		if len(arguments) == 2 {
			// A prefix ending after a complete candidate restricts starts, including the empty search.
			// Bind all operands before reading lengths so effectful receiver and arguments run once.
			builder := lowering.libraryArrayBuilder([]ir.Expression{value, arguments[0], arguments[1]})
			text, search, position := builder.read(
				builder.parameters[0],
			), builder.read(builder.parameters[1]), builder.read(builder.parameters[2])
			integer := ir.Conditional{
				Condition: ir.NumberCall{Function: "isNaN", Arguments: []ir.Expression{position}},
				WhenTrue:  ir.NumberConstant{Value: math.Inf(1)},
				WhenNot:   ir.MathCall{Function: "trunc", Arguments: []ir.Expression{position}},
			}
			start := ir.MathCall{Function: "min", Arguments: []ir.Expression{
				ir.StringLength{Value: text},
				ir.MathCall{Function: "max", Arguments: []ir.Expression{integer, ir.NumberConstant{Value: 0}}},
			}}
			end := ir.Binary{Operator: ir.Add, Left: start, Right: ir.StringLength{Value: search}}
			prefix := ir.StringCall{
				Value:     text,
				Method:    "slice",
				Arguments: []ir.Expression{ir.NumberConstant{Value: 0}, end},
			}
			return builder.finish(
				"string_last_index_of_position",
				ir.StringCall{Value: prefix, Method: "lastIndexOf", Arguments: []ir.Expression{search}},
			), true, nil
		}
	case "trim":
		return ir.Trim{Value: value}, true, nil
	case "charCodeAt":
		position := ir.Expression(ir.NumberConstant{Value: 0})
		if len(arguments) > 0 {
			position = arguments[0]
		}
		return ir.CharacterCodeAt{Value: value, Index: position}, true, nil
	case "charAt", "substring":
		return lowering.stringIndexMethod(value, name, arguments), true, nil
	case "codePointAt":
		if len(arguments) == 0 {
			arguments = append(arguments, ir.NumberConstant{Value: 0})
		}
	case "normalize":
		if len(arguments) == 0 {
			arguments = append(arguments, ir.StringConstant{Index: lowering.constant("NFC")})
		}
	case "padStart", "padEnd":
		if len(arguments) == 1 {
			arguments = append(arguments, ir.StringConstant{Index: lowering.constant(" ")})
		}
	}
	return ir.StringCall{Method: name, Value: value, Arguments: arguments}, true, nil
}

// Helpers use the ordinary IR so both backends and ownership analyses see every evaluation. Each
// operand is passed once, before the helper reads it more than once.
func (lowering *lowering) stringHelper(name string, values []ir.Expression) (int, []ir.Expression) {
	index := len(lowering.result.Functions)
	function := ir.Function{Name: "library_string_" + name, Returns: ir.String}
	reads := []ir.Expression{}
	for _, value := range values {
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "argument", Type: value.Type(), Function: index},
		)
		function.Parameters = append(function.Parameters, local)
		reads = append(reads, ir.Read{Local: local, Of: value.Type()})
	}
	lowering.result.Functions = append(lowering.result.Functions, function)
	return index, reads
}

func stringInteger(value ir.Expression) ir.Expression {
	return ir.Conditional{
		Condition: ir.NumberCall{Function: "isNaN", Arguments: []ir.Expression{value}},
		WhenTrue:  ir.NumberConstant{Value: 0},
		WhenNot:   ir.MathCall{Function: "trunc", Arguments: []ir.Expression{value}},
	}
}

func (lowering *lowering) stringIndexMethod(value ir.Expression, name string, arguments []ir.Expression) ir.Expression {
	values := append([]ir.Expression{value}, arguments...)
	function, reads := lowering.stringHelper(name, values)
	position := ir.Expression(ir.NumberConstant{Value: 0})
	if len(reads) > 1 {
		position = stringInteger(reads[1])
	}
	var result ir.Expression
	if name == "charAt" {
		result = ir.Coalesce{
			Value:    ir.StringIndex{Value: reads[0], Index: position},
			Fallback: ir.StringConstant{Index: lowering.constant("")},
			Of:       ir.String,
		}
	} else {
		length := ir.StringLength{Value: reads[0]}
		clamp := func(index ir.Expression) ir.Expression {
			return ir.MathCall{Function: "min", Arguments: []ir.Expression{
				ir.MathCall{Function: "max", Arguments: []ir.Expression{index, ir.NumberConstant{Value: 0}}},
				length,
			}}
		}
		start := clamp(position)
		end := ir.Expression(length)
		if len(reads) > 2 {
			end = clamp(stringInteger(reads[2]))
		}
		result = ir.StringCall{Method: "slice", Value: reads[0], Arguments: []ir.Expression{
			ir.MathCall{Function: "min", Arguments: []ir.Expression{start, end}},
			ir.MathCall{Function: "max", Arguments: []ir.Expression{start, end}},
		}}
	}
	lowering.result.Functions[function].Body = []ir.Statement{ir.Return{Value: result}}
	return ir.Call{Function: function, Arguments: values, Returns: ir.String}
}

// String.raw's supported shape has a present raw string array. Index signatures, holes, getters
// and user ToPrimitive methods remain refused. Reading raw occurs after all call arguments, as in JS.
func (lowering *lowering) stringRaw(node *ast.Node, written []*ast.Node) (ir.Expression, error) {
	if len(written) == 0 {
		return nil, lowering.notYet(node, "String.raw without a template")
	}
	rawType := lowering.checker.GetTypeOfPropertyOfType(lowering.checker.GetTypeAtLocation(written[0]), "raw")
	if rawType == nil || !lowering.isArrayType(rawType) || lowering.includesUndefined(rawType) {
		return nil, lowering.notYet(node, "String.raw without a present array of strings in raw")
	}
	element := lowering.elementTypeOfArray(rawType)
	if element.Flags()&checker.TypeFlagsStringLike == 0 {
		return nil, lowering.notYet(node, "String.raw with raw elements that are not strings")
	}
	template, expressionError := lowering.expression(written[0])
	if expressionError != nil {
		return nil, expressionError
	}
	if template.Type() != ir.Object {
		return nil, lowering.notYet(node, "String.raw with a template that is not an object")
	}
	values := []ir.Expression{template}
	for _, argument := range written[1:] {
		value, stringConversionError := lowering.stringConversion(argument)
		if stringConversionError != nil {
			return nil, stringConversionError
		}
		values = append(values, value)
	}
	function, reads := lowering.stringHelper("raw", values)
	local := func(name string, of ir.Type) int {
		index := len(lowering.result.Locals)
		lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: name, Type: of, Function: function})
		return index
	}
	raw, index, text := local("raw", ir.Array), local("index", ir.Number), local("text", ir.String)
	readRaw := ir.Read{Local: raw, Of: ir.Array}
	readIndex := ir.Read{Local: index, Of: ir.Number}
	readText := ir.Read{Local: text, Of: ir.String}
	next := ir.Binary{Operator: ir.Add, Left: readIndex, Right: ir.NumberConstant{Value: 1}}
	length := ir.Length{Array: readRaw}
	body := []ir.Statement{ir.Assign{Local: text, Value: ir.Concat{Parts: []ir.Expression{readText, ir.Coalesce{
		Value:    ir.ArrayIndex{Array: readRaw, Index: readIndex, Element: ir.String},
		Fallback: ir.StringConstant{Index: lowering.constant("undefined")},
		Of:       ir.String,
	}}}}}
	for sub, value := range reads[1:] {
		body = append(body, ir.If{Condition: ir.Binary{
			Operator: ir.And,
			Left:     ir.Binary{Operator: ir.Equal, Left: readIndex, Right: ir.NumberConstant{Value: float64(sub)}},
			Right:    ir.Binary{Operator: ir.Less, Left: next, Right: length},
		}, Then: []ir.Statement{ir.Assign{Local: text, Value: ir.Concat{Parts: []ir.Expression{readText, value}}}}})
	}
	lowering.result.Functions[function].Body = []ir.Statement{
		ir.Declare{Local: raw, Value: ir.Property{Object: reads[0], Name: "raw", Of: ir.Array}},
		ir.Declare{Local: index, Value: ir.NumberConstant{Value: 0}},
		ir.Declare{Local: text, Value: ir.StringConstant{Index: lowering.constant("")}},
		ir.Loop{
			Condition: ir.Binary{Operator: ir.Less, Left: readIndex, Right: length},
			Body:      body,
			Update:    []ir.Statement{ir.Assign{Local: index, Value: next}},
		},
		ir.Return{Value: readText},
	}
	return ir.Call{Function: function, Arguments: values, Returns: ir.String}, nil
}

// The raw intrinsic only reads its template. Its bundled declaration exposes a mutable raw field,
// but passing the template here cannot write through that wider view. This exemption is confined
// to the intrinsic's first argument; storing the same value through that view still refuses.
func (lowering *lowering) stringReadOnlyArgument(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil || parent.Kind != ast.KindCallExpression {
		return false
	}
	call := parent.AsCallExpression()
	if len(call.Arguments.Nodes) == 0 || call.Arguments.Nodes[0] != outer {
		return false
	}
	callee := ast.SkipParentheses(call.Expression)
	return callee.Kind == ast.KindPropertyAccessExpression &&
		callee.Name().Text() == "raw" &&
		lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "String")
}

// Prefer the writable-slot explanation when both a mutable view and nominal ancestry fail.
// A checked cast relates only members selected by its tag, not excluded source members, so a cast
// castRefusal (1900) recorded as checked has that relation let through; the slot its own type goes
// into is still judged (castSlotRefusal). A view cast it recorded has that relation judged past the
// member-literal slots its view checks at each read (viewCastRefusal).
func (lowering *lowering) stringWideningRefusal(node *ast.Node) error {
	if lowering.refusal.viewCasts[node] {
		return lowering.viewCastRefusal(node)
	}
	if !lowering.refusal.checkedCasts[node] {
		return lowering.refuseStringWidening(node)
	}
	if lowering.stringReadOnlyArgument(node) || lowering.regexReplacementArgument(node) {
		return nil
	}
	return lowering.castSlotRefusal(node)
}

func init() { refusalRules.register(3100, "stringWideningRefusal", (*lowering).stringWideningRefusal) }

func (lowering *lowering) refuseStringWidening(node *ast.Node) error {
	if lowering.stringReadOnlyArgument(node) || lowering.regexReplacementArgument(node) {
		return nil
	}
	return lowering.refuseWideningAt(node, true)
}

// String.raw as a tag uses the source's raw template text, including invalid cooked escapes.
// ECMAScript normalizes CR and CRLF to LF even in the raw parts.
func (lowering *lowering) stringRawTemplate(node *ast.Node) (ir.Expression, error) {
	tagged := node.AsTaggedTemplateExpression()
	tag := ast.SkipParentheses(tagged.Tag)
	if tagged.QuestionDotToken != nil ||
		tag.Kind != ast.KindPropertyAccessExpression ||
		tag.Name().Text() != "raw" ||
		!lowering.isLibraryGlobal(tag.AsPropertyAccessExpression().Expression, "String") {
		return nil, lowering.notYet(node, "a tagged template other than the intrinsic String.raw")
	}
	raw := func(text string) ir.Expression {
		normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		return ir.StringConstant{Index: lowering.constant(normalized)}
	}
	template := tagged.Template
	if template.Kind == ast.KindNoSubstitutionTemplateLiteral {
		source := ast.GetSourceFileOfNode(template)
		start := scanner.GetTokenPosOfNode(template, source, false)
		return raw(source.Text()[start+1 : template.End()-1]), nil
	}
	parts := []ir.Expression{raw(template.AsTemplateExpression().Head.RawText())}
	for _, span := range template.AsTemplateExpression().TemplateSpans.Nodes {
		substitution, stringConversionError := lowering.stringConversion(span.AsTemplateSpan().Expression)
		if stringConversionError != nil {
			return nil, stringConversionError
		}
		parts = append(parts, substitution, raw(span.AsTemplateSpan().Literal.RawText()))
	}
	return ir.Concat{Parts: parts}, nil
}
