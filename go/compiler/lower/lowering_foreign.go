package lower

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Apple's frameworks are declared in binding files (go/compiler/load/apple), and each declaration
// carries the Objective-C it calls in an @objc tag in its doc comment (go/internal/apple/README.md):
//
//	@objc init <selector> <arguments>                 a constructor: alloc, then the init
//	@objc static <selector> <arguments> -> <result>   a message to the class
//	@objc method <selector> <arguments> -> <result>   a message to the object
//	@objc get <selector> -> <result>                  a property's getter
//	@objc set <selector> <type>                       a property's setter
//	@objc function <symbol> <arguments> -> <result>   a C function; on an instance member, the
//	                                                  object is its first argument
//	@objc send <Class> <selector> <arguments> -> <result>
//	                                                  a function that's a message to a class
//	                                                  (text(...) is +[AdamicSwiftUIView text:])
//	@objc alloc <Class> <selector> <arguments> -> <result>
//	                                                  alloc sent to another class, then the init,
//	                                                  its result retained ([[NSString alloc]
//	                                                  initWithData:...] for data.utf8Text())
//	@objc implement <selector> <arguments> -> <result>
//	                                                  a protocol's method a program's class may
//	                                                  implement, which Apple calls with those
//	                                                  (lowering_foreign_delegate.go)
//
// Each argument is <source>:<type>, in the selector's order. The source is the Adamic argument's
// position (0), a field of an options object written at the call (1.styleMask, or 1.defer?=no
// when it may be left out), the object the member is called on (this), or a constant (nil, yes,
// no, or a number, const(4)). The types are ir.NativeKind's: double,
// integer, unsigned, boolean, string, object (object? where nil is a value), rectangle,
// enum(Name=1,...), options(Name=1,...), action, and block(type,...), a closure Apple calls with
// those, and a result may be void. A result marked new
// comes back retained, as alloc, new and copy give it.
//
// A call lowers to an ordinary ir.Call of a function whose body is foreign (ir.Foreign), made once
// for each shape of call: its parameters are the receiver, if any, then the values the call
// evaluates, in the order the source evaluates them.

// foreignTag is one parsed @objc tag.
type foreignTag struct {
	kind      string // init, static, method, get, set, function or alloc
	class     string // alloc's class
	selector  string
	arguments []foreignSource
	returns   ir.NativeType
	retained  bool
}

// foreignSource is one native argument and where its value comes from.
type foreignSource struct {
	position int    // the Adamic argument, or -1 for a constant or this
	this     bool   // the object the member is called on
	field    string // the options object's field, or ""
	optional bool
	value    string // a constant's or a missing optional field's native value
	native   ir.NativeType
}

// isForeign reports whether a symbol is declared in one of Apple's binding files.
func isForeign(symbol *ast.Symbol) bool {
	return symbol != nil &&
		len(symbol.Declarations()) > 0 &&
		load.IsApple(ast.GetSourceFileOfNode(symbol.Declarations()[0]))
}

// foreignTags reads a declaration's @objc tags.
func (lowering *lowering) foreignTags(declaration *ast.Node) ([]foreignTag, error) {
	sourceFile := ast.GetSourceFileOfNode(declaration)
	tags := []foreignTag{}
	for _, documentation := range declaration.JSDoc(sourceFile) {
		text := sourceFile.Text()[documentation.Pos():documentation.End()]
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "/*"))
			if !strings.HasPrefix(line, "@objc ") {
				continue
			}
			tag, parseForeignTagError := parseForeignTag(strings.TrimPrefix(line, "@objc "))
			if parseForeignTagError != nil {
				return nil, fmt.Errorf(
					"lower: %s: the binding's tag %q: %w",
					lowering.program.Where(declaration),
					line,
					parseForeignTagError,
				)
			}
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

func parseForeignTag(text string) (foreignTag, error) {
	tag := foreignTag{}
	words := strings.Fields(text)
	if len(words) < 2 {
		return tag, errors.New("it names no selector")
	}
	tag.kind, tag.selector = words[0], words[1]
	words = words[2:]
	if tag.kind == "alloc" || tag.kind == "send" {
		if len(words) < 1 {
			return tag, errors.New(tag.kind + " names a class, then a selector")
		}
		tag.class, tag.selector, words = tag.selector, words[0], words[1:]
		tag.retained = tag.kind == "alloc"
	}
	switch tag.kind {
	case "class", "protocol":
		return tag, nil
	case "init":
		tag.retained = true
		tag.returns = ir.NativeType{Kind: ir.NativeObject}
	case "set":
		if len(words) != 1 {
			return tag, errors.New("a setter takes one type")
		}
		native, parseNativeTypeError := parseNativeType(words[0])
		if parseNativeTypeError != nil {
			return tag, parseNativeTypeError
		}
		tag.arguments = []foreignSource{{position: 0, native: native}}
		tag.returns = ir.NativeType{Kind: ir.NativeVoid}
		return tag, nil
	case "static", "method", "get", "function", "alloc", "send", "implement":
	default:
		return tag, fmt.Errorf("%s is not a tag kind", tag.kind)
	}
	for index := 0; index < len(words); index++ {
		if words[index] != "->" {
			source, parseForeignSourceError := parseForeignSource(words[index])
			if parseForeignSourceError != nil {
				return tag, parseForeignSourceError
			}
			tag.arguments = append(tag.arguments, source)
			continue
		}
		rest := words[index+1:]
		if len(rest) == 2 && rest[0] == "new" {
			tag.retained, rest = true, rest[1:]
		}
		if len(rest) != 1 {
			return tag, errors.New("-> takes one result type")
		}
		native, parseNativeTypeError := parseNativeType(rest[0])
		if parseNativeTypeError != nil {
			return tag, parseNativeTypeError
		}
		tag.returns = native
		return tag, nil
	}
	if tag.kind != "init" {
		return tag, errors.New("it has no -> result")
	}
	return tag, nil
}

func parseForeignSource(text string) (foreignSource, error) {
	source := foreignSource{position: -1}
	place, typeText, found := strings.Cut(text, ":")
	if !found {
		return source, fmt.Errorf("argument %s has no type", text)
	}
	// A default follows the type, and an enumeration's members have = of their own inside it.
	if close := strings.LastIndex(typeText, ")"); close >= 0 {
		typeText, source.value = typeText[:close+1], strings.TrimPrefix(typeText[close+1:], "=")
	} else {
		typeText, source.value, _ = strings.Cut(typeText, "=")
	}
	native, parseNativeTypeError := parseNativeType(typeText)
	if parseNativeTypeError != nil {
		return source, parseNativeTypeError
	}
	source.native = native
	switch place {
	case "nil", "yes", "no":
		source.value = place
		return source, nil
	case "this":
		source.this = true
		return source, nil
	}
	if number, isConstant := strings.CutPrefix(place, "const("); isConstant {
		if _, parseError := strconv.ParseFloat(
			strings.TrimSuffix(number, ")"),
			64,
		); parseError != nil || !strings.HasSuffix(number, ")") {
			return source, fmt.Errorf("argument %s: const takes a number", text)
		}
		source.value = strings.TrimSuffix(number, ")")
		return source, nil
	}
	position, field, hasField := strings.Cut(place, ".")
	var parseError error
	if source.position, parseError = strconv.Atoi(position); parseError != nil || source.position < 0 {
		return source, fmt.Errorf("argument %s names no position", text)
	}
	if hasField {
		source.field, source.optional = strings.CutSuffix(field, "?")
	}
	if source.optional != (source.value != "") {
		return source, fmt.Errorf("argument %s: an optional field needs a default, and only it", text)
	}
	return source, nil
}

func parseNativeType(text string) (ir.NativeType, error) {
	native := ir.NativeType{}
	if name, members, isMembers := strings.Cut(strings.TrimSuffix(text, ")"), "("); isMembers && name == "block" {
		native.Kind = ir.NativeBlock
		for _, member := range strings.Split(members, ",") {
			if members == "" {
				break
			}
			parameter, parseNativeTypeError := parseNativeType(member)
			if parseNativeTypeError != nil {
				return native, fmt.Errorf("%s: %w", text, parseNativeTypeError)
			}
			switch parameter.Kind {
			case ir.NativeVoid, ir.NativeAction, ir.NativeBlock, ir.NativeRectangle, ir.NativeEnumeration,
				ir.NativeOptions:
				return native, fmt.Errorf("%s: a block can't take a %s yet", text, member)
			}
			native.Parameters = append(native.Parameters, parameter)
		}
		return native, nil
	} else if isMembers {
		switch name {
		case "enum":
			native.Kind = ir.NativeEnumeration
		case "options":
			native.Kind = ir.NativeOptions
		default:
			return native, fmt.Errorf("%s is not a native type", text)
		}
		for _, member := range strings.Split(members, ",") {
			memberName, valueText, found := strings.Cut(member, "=")
			value, parseError := strconv.ParseInt(valueText, 0, 64)
			if native.Kind == ir.NativeOptions {
				// Option bits are unsigned and may reach bit 63; the bridge carries them in a long.
				var bits uint64
				bits, parseError = strconv.ParseUint(valueText, 0, 64)
				value = int64(bits)
			}
			if !found || parseError != nil {
				return native, fmt.Errorf("%s: member %s has no integer value", text, member)
			}
			native.Names = append(native.Names, memberName)
			native.Values = append(native.Values, value)
		}
		return native, nil
	}
	kinds := map[string]ir.NativeKind{
		"void":      ir.NativeVoid,
		"double":    ir.NativeDouble,
		"integer":   ir.NativeInteger,
		"unsigned":  ir.NativeUnsigned,
		"boolean":   ir.NativeBoolean,
		"string":    ir.NativeString,
		"string?":   ir.NativeString,
		"object":    ir.NativeObject,
		"object?":   ir.NativeObject,
		"rectangle": ir.NativeRectangle,
		"action":    ir.NativeAction,
		"objects":   ir.NativeObjects,
	}
	kind, isKind := kinds[text]
	if !isKind {
		return native, fmt.Errorf("%s is not a native type", text)
	}
	native.Kind, native.Nullable = kind, strings.HasSuffix(text, "?")
	return native, nil
}

// adamicType is how a native value is held in Adamic.
func adamicType(native ir.NativeType) ir.Type {
	switch native.Kind {
	case ir.NativeDouble, ir.NativeInteger, ir.NativeUnsigned:
		return ir.Number
	case ir.NativeBoolean:
		return ir.Boolean
	case ir.NativeString, ir.NativeEnumeration:
		return ir.String
	case ir.NativeOptions, ir.NativeObjects:
		return ir.Array
	case ir.NativeAction, ir.NativeBlock:
		return ir.Closure
	case ir.NativeVoid:
		return 0
	}
	return ir.Object
}

// foreignTag finds a declaration's tag of a kind.
func (lowering *lowering) foreignTag(node *ast.Node, declaration *ast.Node, kinds ...string) (foreignTag, error) {
	tags, foreignTagsError := lowering.foreignTags(declaration)
	if foreignTagsError != nil {
		return foreignTag{}, foreignTagsError
	}
	for _, tag := range tags {
		for _, kind := range kinds {
			if tag.kind == kind {
				return tag, nil
			}
		}
	}
	return foreignTag{}, lowering.notYet(
		node,
		"an Apple declaration whose binding has no @objc "+strings.Join(kinds, " or ")+" tag",
	)
}

// resolvedDeclaration is the overload the checker chose for a call, each overload carrying its own
// tag; a symbol with one declaration has nothing to choose.
func (lowering *lowering) resolvedDeclaration(node *ast.Node, symbol *ast.Symbol) *ast.Node {
	if signature := lowering.checker.GetResolvedSignature(node); signature != nil && signature.Declaration() != nil {
		return signature.Declaration()
	}
	return symbol.Declarations()[0]
}

// foreignClass is the Objective-C class a class declared in a binding file stands for.
func (lowering *lowering) foreignClass(node *ast.Node, symbol *ast.Symbol) (string, error) {
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind != ast.KindClassDeclaration {
			continue
		}
		tag, foreignTagError := lowering.foreignTag(node, declaration, "class")
		if foreignTagError != nil {
			return "", foreignTagError
		}
		return tag.selector, nil
	}
	return "", lowering.notYet(node, "an Apple declaration that isn't a class's member")
}

// foreignCall lowers a call of a method declared in a binding file. handled is false for any other
// call.
func (lowering *lowering) foreignCall(node *ast.Node) (ir.Expression, bool, error) {
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if ast.IsIdentifier(callee) && isForeign(lowering.symbol(callee)) {
		tag, foreignTagError := lowering.foreignTag(
			node,
			lowering.resolvedDeclaration(node, lowering.symbol(callee)),
			"function",
			"send",
		)
		if foreignTagError != nil {
			return nil, true, foreignTagError
		}
		value, foreignSendError := lowering.foreignSend(node, tag, nil, node.AsCallExpression().Arguments.Nodes)
		return value, true, foreignSendError
	}
	if callee.Kind != ast.KindPropertyAccessExpression {
		return nil, false, nil
	}
	method := lowering.symbol(callee.Name())
	if !isForeign(method) {
		return nil, false, nil
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, true, lowering.notYet(node, "an optional call of an Apple method")
	}
	tag, foreignTagError := lowering.foreignTag(
		node,
		lowering.resolvedDeclaration(node, method),
		"method",
		"static",
		"function",
		"alloc",
	)
	if foreignTagError != nil {
		return nil, true, foreignTagError
	}
	receiver := callee.AsPropertyAccessExpression().Expression
	value, foreignSendError := lowering.foreignSend(node, tag, receiver, node.AsCallExpression().Arguments.Nodes)
	return value, true, foreignSendError
}

// foreignProperty lowers a read of a property declared in a binding file, through its getter.
func (lowering *lowering) foreignProperty(node *ast.Node) (ir.Expression, bool, error) {
	property := lowering.symbol(node.Name())
	if !isForeign(property) || property.Flags()&ast.SymbolFlagsMethod != 0 {
		return nil, false, nil
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, true, lowering.notYet(node, "an optional read of an Apple property")
	}
	tag, foreignTagError := lowering.foreignTag(node, property.Declarations()[0], "get", "function")
	if foreignTagError != nil {
		return nil, true, foreignTagError
	}
	value, foreignSendError := lowering.foreignSend(node, tag, node.AsPropertyAccessExpression().Expression, nil)
	return value, true, foreignSendError
}

// foreignSetProperty lowers object.name = value for a property declared in a binding file, through
// its setter.
func (lowering *lowering) foreignSetProperty(target *ast.Node, valueNode *ast.Node) ([]ir.Statement, bool, error) {
	property := lowering.symbol(target.Name())
	if !isForeign(property) {
		return nil, false, nil
	}
	tag, foreignTagError := lowering.foreignTag(target, property.Declarations()[0], "set")
	if foreignTagError != nil {
		return nil, true, foreignTagError
	}
	value, foreignSendError := lowering.foreignSend(
		target,
		tag,
		target.AsPropertyAccessExpression().Expression,
		[]*ast.Node{valueNode},
	)
	if foreignSendError != nil {
		return nil, true, foreignSendError
	}
	return []ir.Statement{ir.Evaluate{Value: value}}, true, nil
}

// foreignUpdateProperty refuses object.name += value on an Apple property, for now: it reads and
// writes through two messages, and stage 0 doesn't compose them yet.
func (lowering *lowering) foreignUpdateProperty(target *ast.Node) error {
	if !isForeign(lowering.symbol(target.Name())) {
		return nil
	}
	return lowering.notYet(
		target,
		"a compound assignment to an Apple property (write object.name = object.name + value)",
	)
}

// foreignNew lowers new Class(...) for a class declared in a binding file.
func (lowering *lowering) foreignNew(node *ast.Node) (ir.Expression, bool, error) {
	created := node.AsNewExpression()
	class := lowering.symbol(ast.SkipParentheses(created.Expression))
	if !isForeign(class) {
		return nil, false, nil
	}
	signature := lowering.checker.GetResolvedSignature(node)
	if signature == nil || signature.Declaration() == nil || signature.Declaration().Kind != ast.KindConstructor {
		return nil, true, lowering.notYet(node, "an Apple class constructed without a declared constructor")
	}
	tag, foreignTagError := lowering.foreignTag(node, signature.Declaration(), "init", "static")
	if foreignTagError != nil {
		return nil, true, foreignTagError
	}
	arguments := []*ast.Node{}
	if created.Arguments != nil {
		arguments = created.Arguments.Nodes
	}
	value, foreignSendError := lowering.foreignSend(node, tag, created.Expression, arguments)
	return value, true, foreignSendError
}

// foreignSend lowers one message: receiver is the object or the class it's sent to, and arguments
// the call's, evaluated in the order they're written, an options object's fields in the order the
// literal writes them.
func (lowering *lowering) foreignSend(
	node *ast.Node,
	tag foreignTag,
	receiver *ast.Node,
	arguments []*ast.Node,
) (ir.Expression, error) {
	foreign := &ir.Foreign{Selector: tag.selector, Returns: tag.returns}
	values := []ir.Expression{}
	types := []ir.Type{}
	shape := []string{}
	var receiverSymbol *ast.Symbol
	if receiver != nil {
		receiverSymbol = lowering.symbol(ast.SkipParentheses(receiver))
	}
	isClass := receiverSymbol != nil && receiverSymbol.Flags()&ast.SymbolFlagsClass != 0 && isForeign(receiverSymbol)
	switch {
	case tag.kind == "send":
		foreign.Kind, foreign.Class = ir.ClassMessage, tag.class
	case tag.kind == "alloc":
		// Made by another class, from this object: the object is a value the init takes.
		foreign.Kind, foreign.Class = ir.Construct, tag.class
		if receiver != nil && !isClass {
			value, expressionError := lowering.expression(receiver)
			if expressionError != nil {
				return nil, expressionError
			}
			if value.Type() != ir.Object {
				return nil, lowering.notYet(
					receiver,
					"an Apple member called on a value held as something other than an object",
				)
			}
			values, types, shape = append(values, value), append(types, ir.Object), append(shape, "receiver")
		}
	case tag.kind == "function" && (receiver == nil || isClass):
		// A C function called on its own, or as a class's static member: no receiver.
		foreign.Kind = ir.CFunction
	case tag.kind == "init":
		foreign.Kind = ir.Construct
	case isClass:
		foreign.Kind = ir.ClassMessage
	default:
		foreign.Kind = ir.InstanceMessage
		value, expressionError := lowering.expression(receiver)
		if expressionError != nil {
			return nil, expressionError
		}
		if value.Type() != ir.Object {
			return nil, lowering.notYet(receiver, "an Apple message to a value held as something other than an object")
		}
		values, types, shape = append(values, value), append(types, ir.Object), append(shape, "receiver")
		if tag.kind == "function" {
			// A C function on an instance member: the object is its first argument.
			foreign.Kind = ir.CFunction
		}
	}
	if (foreign.Kind == ir.ClassMessage || foreign.Kind == ir.Construct) && foreign.Class == "" {
		class, foreignClassError := lowering.foreignClass(node, lowering.foreignReceiverClass(receiverSymbol, receiver))
		if foreignClassError != nil {
			return nil, foreignClassError
		}
		foreign.Class = class
	}

	// Where each native argument's value is: a parameter, by the source's position and field.
	parameters := map[string]int{}
	written := map[string]*ast.Node{}
	used := map[int]bool{}
	for _, source := range tag.arguments {
		if source.position >= 0 {
			used[source.position] = true
		}
	}
	for position, argument := range arguments {
		if !used[position] {
			return nil, lowering.notYet(argument, "an argument the Apple binding doesn't place")
		}
		fielded := false
		for _, source := range tag.arguments {
			fielded = fielded || (source.position == position && source.field != "")
		}
		if !fielded {
			value, expressionError := lowering.expression(argument)
			if expressionError != nil {
				return nil, expressionError
			}
			parameters[strconv.Itoa(position)] = len(values)
			written[strconv.Itoa(position)] = argument
			values, types, shape = append(
				values,
				value,
			), append(types, value.Type()), append(shape, strconv.Itoa(position))
			continue
		}
		literal := ast.SkipParentheses(argument)
		if literal.Kind != ast.KindObjectLiteralExpression {
			return nil, lowering.notYet(argument, "an Apple options object that isn't written at the call")
		}
		for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
			var initializer *ast.Node
			switch property.Kind {
			case ast.KindPropertyAssignment:
				initializer = property.AsPropertyAssignment().Initializer
			case ast.KindShorthandPropertyAssignment:
				initializer = property.Name()
			default:
				return nil, lowering.notYet(property, "an Apple options object with "+describe(property))
			}
			if !ast.IsIdentifier(property.Name()) {
				return nil, lowering.notYet(property, "an Apple option named by anything but an identifier")
			}
			value, expressionError := lowering.expression(initializer)
			if expressionError != nil {
				return nil, expressionError
			}
			key := strconv.Itoa(position) + "." + property.Name().Text()
			parameters[key] = len(values)
			written[key] = initializer
			values, types, shape = append(values, value), append(types, value.Type()), append(shape, key)
		}
	}
	for _, source := range tag.arguments {
		argument := ir.ForeignArgument{Type: source.native, Parameter: -1, Default: source.value}
		if source.this {
			if len(shape) == 0 || shape[0] != "receiver" {
				return nil, lowering.notYet(
					node,
					"an Apple binding that passes this from a member not called on an object",
				)
			}
			argument.Parameter = 0
		}
		if source.position >= 0 {
			key := strconv.Itoa(source.position)
			if source.field != "" {
				key += "." + source.field
			}
			parameter, given := parameters[key]
			switch {
			case given:
				argument.Parameter = parameter
				if want := adamicType(source.native); types[parameter] != want {
					return nil, lowering.notYet(node, fmt.Sprintf(
						"an Apple argument %s held as %v where the binding takes %v",
						key,
						types[parameter],
						want,
					))
				}
				if source.native.Kind == ir.NativeBlock && source.field == "" && source.position < len(arguments) {
					if foreignBlockFitsError := lowering.foreignBlockFits(
						arguments[source.position],
						source.native,
					); foreignBlockFitsError != nil {
						return nil, foreignBlockFitsError
					}
				}
				if (source.native.Kind == ir.NativeBlock || source.native.Kind == ir.NativeAction) &&
					written[key] != nil {
					// What an Apple object holds of the program's: the cycle finder follows into it.
					lowering.appleHanded = append(
						lowering.appleHanded,
						lowering.checker.GetTypeAtLocation(written[key]),
					)
				}
				if source.native.Kind == ir.NativeObject {
					delegate, isDelegate, foreignDelegateError := lowering.foreignDelegate(written[key])
					if foreignDelegateError != nil {
						return nil, foreignDelegateError
					}
					if isDelegate {
						argument.Type = ir.NativeType{
							Kind:     ir.NativeDelegate,
							Nullable: source.native.Nullable,
							Delegate: delegate,
						}
						shape[parameter] += "=" + delegate.Name
						// What keeps it: the object messaged, or for a class's message or new, what it makes.
						holder := node
						if receiver != nil && foreign.Kind == ir.InstanceMessage {
							holder = receiver
						}
						lowering.delegateHolds = append(lowering.delegateHolds, delegateHold{
							delegate: lowering.checker.GetTypeAtLocation(written[key]),
							holder:   lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(holder)),
							node:     written[key],
						})
					}
				}
			case !source.optional:
				return nil, lowering.notYet(node, "an Apple call that leaves out "+key)
			}
		}
		foreign.Arguments = append(foreign.Arguments, argument)
	}
	if foreign.Kind == ir.InstanceMessage ||
		(foreign.Kind == ir.CFunction && len(shape) > 0 && shape[0] == "receiver") {
		// The receiver is the first parameter, and every argument comes after it.
		foreign.Arguments = append(
			[]ir.ForeignArgument{{Type: ir.NativeType{Kind: ir.NativeObject}, Parameter: 0}},
			foreign.Arguments...,
		)
	}
	switch tag.returns.Kind {
	case ir.NativeRectangle, ir.NativeEnumeration, ir.NativeOptions, ir.NativeAction, ir.NativeObjects, ir.NativeBlock:
		return nil, lowering.notYet(node, "an Apple result held as a "+
			tag.selector+
			" gives it (rectangles, enumerations, options and actions come back later)")
	}
	returns := adamicType(tag.returns)
	if tag.kind == "init" || (tag.kind == "static" && node.Kind == ast.KindNewExpression) {
		// new always makes something: where Apple's init gives nil instead, the program panics.
		returns = ir.Object
	}
	foreign.Retained = tag.retained
	function := lowering.foreignFunction(foreign, types, returns, strings.Join(shape, ","))
	return ir.Call{Function: function, Arguments: values, Returns: returns}, nil
}

// foreignBlockFits checks that a closure given as a block takes what the block will give it, each
// parameter held as Apple's value is: an object or undefined, a string, a number or a boolean.
func (lowering *lowering) foreignBlockFits(argument *ast.Node, block ir.NativeType) error {
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeAtLocation(argument),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 {
		return lowering.notYet(argument, "a block given something other than one function")
	}
	parameters := signatures[0].Parameters()
	if len(parameters) > len(block.Parameters) {
		return lowering.notYet(argument, fmt.Sprintf(
			"a closure taking %d parameters where Apple calls it with %d",
			len(parameters),
			len(block.Parameters),
		))
	}
	for index, parameter := range parameters {
		held, known := lowering.representation(lowering.checker.GetTypeOfSymbol(parameter))
		if want := adamicType(block.Parameters[index]); !known || held != want {
			return lowering.notYet(
				argument,
				fmt.Sprintf("a closure whose parameter %s isn't held as Apple gives it", parameter.Name()),
			)
		}
	}
	return nil
}

// foreignReceiverClass is the class symbol a class message goes to: the receiver's, or for new, the
// class constructed.
func (lowering *lowering) foreignReceiverClass(symbol *ast.Symbol, receiver *ast.Node) *ast.Symbol {
	if symbol != nil && symbol.Flags()&ast.SymbolFlagsClass != 0 {
		return symbol
	}
	return lowering.symbol(ast.SkipParentheses(receiver))
}

// foreignFunction is the function a foreign call calls, made once for each class, selector and
// shape of call.
func (lowering *lowering) foreignFunction(foreign *ir.Foreign, types []ir.Type, returns ir.Type, shape string) int {
	key := fmt.Sprintf("%d %s %s %s", foreign.Kind, foreign.Class, foreign.Selector, shape)
	if lowering.foreignFunctions == nil {
		lowering.foreignFunctions = map[string]int{}
	}
	if function, made := lowering.foreignFunctions[key]; made {
		return function
	}
	function := len(lowering.result.Functions)
	name := "apple_" + strings.ReplaceAll(foreign.Class+"_"+foreign.Selector, ":", "_")
	declared := ir.Function{Name: name, Returns: returns, Foreign: foreign}
	for index, of := range types {
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: fmt.Sprintf("argument%d", index), Type: of, Function: function, Borrowed: of.IsReference()},
		)
		declared.Parameters = append(declared.Parameters, local)
	}
	// The body a backend runs when it can't make the call: JavaScript can't reach AppKit.
	message := lowering.constant("an Apple framework call needs the native backend on an Apple platform: " +
		foreign.Class +
		" " +
		foreign.Selector)
	declared.Body = []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: message}}}
	switch returns {
	case ir.Number:
		declared.Body = append(declared.Body, ir.Return{Value: ir.NumberConstant{}})
	case ir.Boolean:
		declared.Body = append(declared.Body, ir.Return{Value: ir.BooleanConstant{}})
	case ir.String:
		declared.Body = append(declared.Body, ir.Return{Value: ir.StringConstant{Index: lowering.constant("")}})
	case ir.Object:
		declared.Body = append(declared.Body, ir.Return{Value: ir.Undefined{Of: ir.Object}})
	}
	lowering.result.Functions = append(lowering.result.Functions, declared)
	lowering.foreignFunctions[key] = function
	return function
}
