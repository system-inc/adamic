package lower

import (
	"math"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// The shared loader supplies the pinned @types/node tree. Ambient modules in
// application files are not host declarations, even when their names match.
func nodeBufferModule(symbol *ast.Symbol) string {
	if symbol == nil {
		return ""
	}
	for _, declaration := range symbol.Declarations {
		source := ast.GetSourceFileOfNode(declaration)
		if source == nil ||
			!strings.Contains(strings.ReplaceAll(source.FileName().AsString(), "\\", "/"), "/@types/node/") {
			continue
		}
		for parent := declaration; parent != nil; parent = parent.Parent {
			if parent.Kind == ast.KindModuleDeclaration &&
				parent.Name() != nil &&
				parent.Name().Kind == ast.KindStringLiteral {
				switch name := parent.Name().Text(); name {
				case "node:buffer", "node:crypto":
					return name
				}
			}
		}
	}
	return ""
}
func (l *lowering) nodeBufferSymbol(node *ast.Node, name string) bool {
	symbol := l.symbol(node)
	return symbol != nil && symbol.Name == name && nodeBufferModule(symbol) != ""
}
func (l *lowering) nodeBufferType(proven *checker.Type, name string) bool {
	if proven == nil {
		return false
	}
	symbol := proven.Symbol()
	return symbol != nil && symbol.Name == name && nodeBufferModule(symbol) != ""
}

// nodeBufferAccessRefusal checks a member read that isn't called.
func (l *lowering) nodeBufferAccessRefusal(node *ast.Node) error {
	if (node.Kind == ast.KindPropertyAccessExpression || node.Kind == ast.KindElementAccessExpression) &&
		!called(node) {
		if nodeBufferUnsupportedUseError := l.nodeBufferUnsupportedUse(node); nodeBufferUnsupportedUseError != nil {
			return nodeBufferUnsupportedUseError
		}
	}
	return nil
}

func init() {
	refusalRules.register(2700, "nodeBufferAccessRefusal", (*lowering).nodeBufferAccessRefusal)
}

// Reading a host member as a value must not fall through to ordinary object
// slots. Hash's private runtime layout is not its inherited stream layout.
func (l *lowering) nodeBufferUnsupportedUse(node *ast.Node) error {
	node = ast.SkipParentheses(node)
	if node.Kind == ast.KindPropertyAccessExpression {
		access := node.AsPropertyAccessExpression()
		name := node.Name().Text()
		receiver := l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression))
		switch {
		case l.nodeBufferSymbol(access.Expression, "Buffer"):
			return l.notYet(node, "Buffer."+name+" read as a value")
		case l.nodeBufferType(receiver, "Buffer"):
			if name != "length" {
				return l.notYet(node, "Buffer."+name+" outside the census value reads")
			}
		case l.nodeBufferType(receiver, "Hash"):
			return l.notYet(node, "Hash."+name+" outside the census value reads")
		}
	}
	if node.Kind == ast.KindElementAccessExpression {
		access := node.AsElementAccessExpression()
		member := ast.SkipParentheses(access.ArgumentExpression)
		receiver := l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression))
		if member.Kind == ast.KindStringLiteral {
			for _, name := range []string{"Buffer", "Hash"} {
				if l.nodeBufferType(receiver, name) ||
					(name == "Buffer" && l.nodeBufferSymbol(access.Expression, name)) {
					return l.notYet(node, name+"."+member.Text()+" accessed through a string index")
				}
			}
		}
	}
	if node.Kind == ast.KindIdentifier ||
		node.Kind == ast.KindPropertyAccessExpression ||
		node.Kind == ast.KindElementAccessExpression {
		symbol := l.symbol(node)
		if module := nodeBufferModule(symbol); module != "" {
			if symbol.Name == "Buffer" &&
				node.Parent != nil &&
				node.Parent.Kind == ast.KindPropertyAccessExpression &&
				(node.Parent.Name().Text() == "from" || node.Parent.Name().Text() == "allocUnsafe") &&
				called(node.Parent) {
				return nil
			}
			return l.notYet(node, module+"."+symbol.Name+" read as a value")
		}
	}
	if node.Kind == ast.KindNewExpression {
		symbol := l.symbol(node.AsNewExpression().Expression)
		if module := nodeBufferModule(symbol); module != "" {
			return l.notYet(node, module+"."+symbol.Name+" outside the host census")
		}
	}
	return nil
}
func (l *lowering) nodeBufferReadArgument(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil || parent.Kind != ast.KindCallExpression {
		return false
	}
	call := parent.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	return len(call.Arguments.Nodes) > 0 &&
		call.Arguments.Nodes[0] == outer &&
		callee.Kind == ast.KindPropertyAccessExpression &&
		callee.Name().Text() == "from" &&
		l.nodeBufferSymbol(callee.AsPropertyAccessExpression().Expression, "Buffer")
}
func (l *lowering) nodeBufferView(from, to *checker.Type) bool {
	for _, name := range []string{"Buffer", "Hash"} {
		if l.nodeBufferType(from, name) != l.nodeBufferType(to, name) {
			return false
		}
	}
	return true
}

// nodeBufferUnionScalars are the members typeof tells from a Buffer: a string, a number or a boolean, their
// literal and enum-literal forms among them.
const nodeBufferUnionScalars = checker.TypeFlagsStringLike | checker.TypeFlagsNumberLike | checker.TypeFlagsBooleanLike

// nodeBufferUnion is whether proven is a union that holds a Buffer as itself: one present member exactly
// Buffer, at least one present member of nodeBufferUnionScalars beside it and no other, and null and
// undefined beside them. A Buffer written into one stays the same allocation, held in the Union as a typed
// array (union.c), and every read back out narrows it by typeof to that Buffer member (localRead), since
// typeof says object for it alone. A Uint8Array or a structural member beside it could be read as the
// Buffer, so it stops. Buffer | undefined and Buffer | null have no scalar, so they aren't one: present
// makes each the nullable Buffer it is, as before.
func (l *lowering) nodeBufferUnion(proven *checker.Type) bool {
	if proven == nil || proven.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	buffers, scalars, others := 0, 0, 0
	for _, member := range proven.Types() {
		switch {
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0:
		case l.nodeBufferType(member, "Buffer"):
			buffers++
		case member.Flags()&nodeBufferUnionScalars != 0:
			scalars++
		default:
			others++
		}
	}
	return buffers == 1 && scalars > 0 && others == 0
}

// nodeBufferUnionSeenAs is whether a value of type own, a nodeBufferUnion, is seen as a slot of type slot
// that is neither own nor another nodeBufferUnion: the one rule both valueSlotKeeps' check of the value
// and the keeping walk's of every pair inside it (sameKeepingWalkMode) ask, so the two can't drift.
func (l *lowering) nodeBufferUnionSeenAs(own, slot *checker.Type) bool {
	return l.nodeBufferUnion(own) && own != slot && !l.nodeBufferUnion(slot)
}

// nodeBufferSlotView is nodeBufferView for a value going into a slot that may be a union present can't
// collapse to one member: a Buffer goes into a slot of Buffer, or of a nodeBufferUnion, and every other pair
// is nodeBufferView's, as it was. A union holding a Buffer is never judged here, since present answers nil
// for it. valueSlotKeeps judges it after the host view check, which stops it first where the slot reaches
// a member no registration names (string | Uint8Array, or a structural member's length).
func (l *lowering) nodeBufferSlotView(own, slot *checker.Type) bool {
	from, to := l.present(own), l.present(slot)
	if l.nodeBufferType(from, "Buffer") && to == nil {
		return l.nodeBufferUnion(slot)
	}
	return l.nodeBufferView(from, to)
}

// nodeBufferAscii is 'ascii', a decode only: toString reads each byte as its low seven bits, where
// Buffer.from and Hash.update write each UTF-16 unit as its low eight, a latin1 write no runtime branch
// makes yet. So libraryNodeBuffer admits it for toString alone, and the other two stop by name.
const nodeBufferAscii = 4

func (l *lowering) nodeBufferEncoding(node *ast.Node, fallback int) (int, error) {
	if node == nil {
		return fallback, nil
	}
	node = ast.SkipParentheses(node)
	if node.Kind == ast.KindStringLiteral {
		switch node.Text() {
		case "utf8", "utf-8":
			return 0, nil
		case "utf16le", "utf-16le", "ucs2", "ucs-2":
			return 1, nil
		case "base64":
			return 2, nil
		case "hex":
			return 3, nil
		case "ascii":
			return nodeBufferAscii, nil
		}
	}
	return 0, l.notYet(node, "a Buffer encoding other than a census literal")
}
func (l *lowering) libraryNodeBuffer(node *ast.Node) (ir.Expression, bool, error) {
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	args := call.Arguments.Nodes
	// A Buffer is held as a Uint8Array (representationReason), so buffer_from and buffer_copy make one.
	operation, encoding, result := "", 0, ir.Uint8Array
	var receiver *ast.Node
	if l.nodeBufferSymbol(callee, "createHash") {
		if len(args) != 1 || ast.SkipParentheses(args[0]).Kind != ast.KindStringLiteral || args[0].Text() != "sha256" {
			return nil, true, l.notYet(node, "crypto.createHash outside the census's sha256 algorithm")
		}
		return ir.NodeBufferCall{Function: "hash_new", Returns: ir.Object}, true, nil
	}
	if callee.Kind != ast.KindPropertyAccessExpression {
		if symbol := l.symbol(callee); nodeBufferModule(symbol) != "" {
			return nil, true, l.notYet(node, nodeBufferModule(symbol)+"."+symbol.Name+" outside the host census")
		}
		return nil, false, nil
	}
	access := callee.AsPropertyAccessExpression()
	name := callee.Name().Text()
	switch {
	case l.nodeBufferSymbol(access.Expression, "Buffer") && name == "allocUnsafe":
		return l.nodeBufferAllocUnsafe(node)
	case l.nodeBufferSymbol(access.Expression, "Buffer"):
		if name != "from" || len(args) < 1 || len(args) > 2 {
			return nil, true, l.notYet(node, "Buffer."+name+" outside from(input, encoding)")
		}
		operation = "buffer_from"
	case l.nodeBufferType(l.checker.GetTypeAtLocation(access.Expression), "Buffer") &&
		(name == "slice" || name == "subarray"):
		return l.nodeBufferSubarray(node, access.Expression, name)
	case l.nodeBufferType(l.checker.GetTypeAtLocation(access.Expression), "Buffer") && name == "indexOf":
		return l.nodeBufferIndexOf(node, access.Expression)
	case l.nodeBufferType(l.checker.GetTypeAtLocation(access.Expression), "Buffer"):
		if name != "toString" || len(args) > 3 {
			return nil, true, l.notYet(node, "Buffer."+name+" outside the host census")
		}
		operation, result, receiver = "buffer_string", ir.String, access.Expression
	case name == "toString" && l.nodeBufferStringUnion(l.checker.GetTypeAtLocation(access.Expression)):
		return l.nodeBufferUnionToString(node, access.Expression)
	case name == "toString" && l.nodeBufferUnion(l.checker.GetTypeAtLocation(access.Expression)):
		// Node's Number.prototype.toString reads an encoding as a radix and throws a RangeError, where a
		// boolean's ignores it and answers "true" or "false": neither is a string's answer, so neither is
		// built yet. tsc refuses an encoding on number | Buffer (TS2345), so a boolean is the one that
		// reaches here.
		return nil, true, l.notYet(node, "Buffer.toString on a union holding a number or a boolean beside its Buffer")
	case l.nodeBufferType(l.checker.GetTypeAtLocation(access.Expression), "Hash"):
		receiver = access.Expression
		switch name {
		case "update":
			if len(args) < 1 || len(args) > 2 {
				return nil, true, l.notYet(node, "Hash.update with these arguments")
			}
			operation, result = "hash_update", ir.Object
		case "digest":
			if len(args) != 1 || args[0].Kind != ast.KindStringLiteral || args[0].Text() != "hex" {
				return nil, true, l.notYet(node, "Hash.digest outside hex")
			}
			operation, result, args = "hash_digest", ir.String, nil
		default:
			return nil, true, l.notYet(node, "Hash."+name+" outside the host census")
		}
	default:
		if symbol := l.symbol(callee); nodeBufferModule(symbol) != "" {
			return nil, true, l.notYet(node, nodeBufferModule(symbol)+"."+symbol.Name+" outside the host census")
		}
		return nil, false, nil
	}
	var encodingNode *ast.Node
	if operation == "buffer_string" {
		if len(args) > 0 {
			encodingNode = args[0]
		}
	} else if len(args) > 1 {
		encodingNode = args[1]
	}
	var nodeBufferEncodingError error
	if encoding, nodeBufferEncodingError = l.nodeBufferEncoding(encodingNode, 0); nodeBufferEncodingError != nil {
		return nil, true, nodeBufferEncodingError
	}
	if encoding == nodeBufferAscii && operation != "buffer_string" {
		writer := "Buffer.from"
		if operation == "hash_update" {
			writer = "Hash.update"
		}
		return nil, true, l.notYet(encodingNode, writer+" with the ascii encoding, a latin1 write")
	}
	values := []ir.Expression{}
	if receiver != nil {
		value, expressionError := l.expression(receiver)
		if expressionError != nil {
			return nil, true, expressionError
		}
		values = append(values, value)
	}
	if operation == "buffer_string" {
		for index := 1; index <= 2; index++ {
			value := ir.Expression(ir.NumberConstant{Value: 0})
			if index == 2 {
				value = ir.NumberConstant{Value: math.Inf(1)}
			}
			if len(args) > index {
				var expressionError error
				value, expressionError = l.expression(args[index])
				if expressionError != nil {
					return nil, true, expressionError
				}
				if value.Type() != ir.Number {
					return nil, true, l.notYet(args[index], "a non-number Buffer byte offset")
				}
			}
			values = append(values, value)
		}
	} else {
		if operation != "hash_digest" {
			value, expressionError := l.expression(args[0])
			if expressionError != nil {
				return nil, true, expressionError
			}
			if operation == "buffer_from" && value.Type() == ir.Array {
				if len(args) != 1 {
					return nil, true, l.notYet(node, "Buffer.from(array) with an encoding")
				}
				element, elementTypeError := l.elementType(args[0])
				if elementTypeError != nil {
					return nil, true, elementTypeError
				}
				if element != ir.Number {
					return nil, true, l.notYet(node, "Buffer.from with non-number elements")
				}
				operation = "buffer_copy"
			} else if operation == "buffer_from" &&
				value.Type() == ir.Uint8Array &&
				l.nodeBufferType(l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(args[0])), "Buffer") {
				// Buffer.from(aBuffer) copies its bytes. Only a Buffer: Buffer.from(aUint8Array) isn't in the census.
				if len(args) != 1 {
					return nil, true, l.notYet(node, "Buffer.from(buffer) with an encoding")
				}
				operation = "buffer_copy"
			} else if value.Type() != ir.String {
				return nil, true, l.notYet(node, "Buffer or Hash input other than a string or numeric array")
			}
			values = append(values, value)
		}
	}
	return ir.NodeBufferCall{Function: operation, Arguments: values, Encoding: encoding, Returns: result}, true, nil
}

// nodeBufferStringUnion is whether proven is a nodeBufferUnion whose every other member is a string: no
// number, no boolean, and no null or undefined, which the checker keeps from a call without ?. or !.
func (l *lowering) nodeBufferStringUnion(proven *checker.Type) bool {
	if !l.nodeBufferUnion(proven) {
		return false
	}
	for _, member := range proven.Types() {
		if !l.nodeBufferType(member, "Buffer") && member.Flags()&checker.TypeFlagsStringLike == 0 {
			return false
		}
	}
	return true
}

// nodeBufferUnionToString lowers x.toString(encoding) on a nodeBufferStringUnion, revcomp's
// headerPartial.toString('ascii'): the receiver read once, and by typeof either the string itself, as
// String.prototype.toString ignores its argument, or the Buffer it holds decoded whole by buffer_string, as
// a Buffer receiver's toString(encoding) is. The encoding is a census literal (nodeBufferEncoding), so it
// has nothing to evaluate on the string side. toString with no argument or with offsets stays where it
// stopped.
func (l *lowering) nodeBufferUnionToString(node, receiver *ast.Node) (ir.Expression, bool, error) {
	args := node.AsCallExpression().Arguments.Nodes
	if len(args) != 1 || args[0].Kind == ast.KindSpreadElement {
		return nil, true, l.notYet(node, "node:buffer.toString outside the host census")
	}
	if optionalCallError := l.optionalCall(node); optionalCallError != nil {
		return nil, true, optionalCallError
	}
	encoding, nodeBufferEncodingError := l.nodeBufferEncoding(args[0], 0)
	if nodeBufferEncodingError != nil {
		return nil, true, nodeBufferEncodingError
	}
	union, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if union.Type() != ir.Union {
		return nil, true, l.notYet(node, "Buffer.toString on a string | Buffer receiver not held as a union")
	}
	b := l.libraryArrayBuilder([]ir.Expression{union})
	held := b.read(b.parameters[0])
	isString := ir.Binary{
		Operator: ir.Equal,
		Left:     ir.TypeOf{Value: held},
		Right:    ir.StringConstant{Index: l.constant("string")},
	}
	decoded := ir.NodeBufferCall{Function: "buffer_string", Arguments: []ir.Expression{
		ir.Narrow{Value: held, To: ir.Uint8Array},
		ir.NumberConstant{Value: 0},
		ir.NumberConstant{Value: math.Inf(1)},
	}, Encoding: encoding, Returns: ir.String}
	return b.finish("buffer_union_to_string", ir.Conditional{
		Condition: isString,
		WhenTrue:  ir.Narrow{Value: held, To: ir.String},
		WhenNot:   decoded,
		Of:        ir.String,
	}), true, nil
}

// nodeBufferAllocUnsafe lowers Buffer.allocUnsafe(size) of one number to a Buffer of that many bytes.
// Node checks the size before it truncates it, so -0.5 throws ERR_OUT_OF_RANGE, and a size it can't
// allocate throws ERR_MEMORY_ALLOCATION_FAILED: both are the runtime's (node_buffer.c), and the call is
// one that can throw (ir.NodeBufferCall's MayThrow). Its bytes are unspecified on Node, and zero natively.
func (l *lowering) nodeBufferAllocUnsafe(node *ast.Node) (ir.Expression, bool, error) {
	args := node.AsCallExpression().Arguments.Nodes
	if len(args) != 1 || args[0].Kind == ast.KindSpreadElement {
		return nil, true, l.notYet(node, "Buffer.allocUnsafe outside allocUnsafe(size)")
	}
	size, expressionError := l.expression(args[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if size.Type() != ir.Number {
		return nil, true, l.notYet(node, "Buffer.allocUnsafe of a size that isn't a number")
	}
	return ir.NodeBufferCall{
		Function:  "buffer_alloc_unsafe",
		Arguments: []ir.Expression{size},
		Returns:   ir.Uint8Array,
	}, true, nil
}

// nodeBufferSubarray lowers buffer.slice(start, end) and buffer.subarray(start, end) to a view sharing
// the Buffer's bytes, as Node's do: a Buffer's slice is its subarray, where a Uint8Array's slice copies
// (typedArrayExpression refuses that one, and a Uint8Array never reaches here). Each argument clamps as
// a typed array's subarray's does, NaN as 0, a fraction truncated, a negative from the end, and
// undefined as the default, so each is held as number | undefined, as typedArrayExpression holds
// subarray's: the native emitter passes its present flag (typedArrayOffset). The view is a Buffer, an
// ir.Uint8Array as every Buffer is, whose data points into its owner's (typed_array.c).
func (l *lowering) nodeBufferSubarray(node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	args := node.AsCallExpression().Arguments.Nodes
	if len(args) > 2 {
		return nil, true, l.notYet(node, "Buffer."+name+" outside "+name+"(start, end)")
	}
	for _, argument := range args {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, l.notYet(node, "Buffer."+name+" outside "+name+"(start, end)")
		}
	}
	// A ?. call meets optional_host_call.go's stop for a host method first (#3625x53); this one is the
	// guard behind it.
	if optionalCallError := l.optionalCall(node); optionalCallError != nil {
		return nil, true, optionalCallError
	}
	array, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	lowered := []ir.Expression{}
	for _, argument := range args {
		value, expressionError := l.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		value = fit(value, ir.MaybeNumber)
		if value.Type() != ir.MaybeNumber {
			return nil, true, l.notYet(argument, "a Buffer."+name+" offset that isn't number or undefined")
		}
		lowered = append(lowered, value)
	}
	return ir.TypedArraySubarray{Array: array, Arguments: lowered}, true, nil
}

// nodeBufferIndexOf lowers buffer.indexOf(value, byteOffset) to buffer_index_of, the first index at or
// past byteOffset where value's bytes are, or -1, as Node's bidirectionalIndexOf finds it. A string
// value is a literal free of lone surrogates, searched as its UTF-8 bytes, and a number is one byte,
// masked to 8 bits; a Buffer or a Uint8Array value isn't here yet. The offset is held as number |
// undefined, as nodeBufferSubarray holds its own, since an absent or explicit undefined one is Node's
// default; its clamp is the runtime's (node_buffer.c). A Uint8Array's indexOf finds one element value,
// never a string, and never reaches here: typedArrayExpression refuses it.
func (l *lowering) nodeBufferIndexOf(node, receiver *ast.Node) (ir.Expression, bool, error) {
	args := node.AsCallExpression().Arguments.Nodes
	if len(args) < 1 || len(args) > 2 {
		return nil, true, l.notYet(node, "Buffer.indexOf outside indexOf(value, byteOffset)")
	}
	for _, argument := range args {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, l.notYet(node, "Buffer.indexOf outside indexOf(value, byteOffset)")
		}
	}
	// A ?. call meets optional_host_call.go's stop for a host method first (#3625x53); this one is the
	// guard behind it.
	if optionalCallError := l.optionalCall(node); optionalCallError != nil {
		return nil, true, optionalCallError
	}
	buffer, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	value, expressionError := l.expression(args[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value.Type() != ir.String && value.Type() != ir.Number {
		return nil, true, l.notYet(args[0], "a Buffer.indexOf value that isn't a string or a number")
	}
	// Node v24.19.0 aborts on a string needle holding a lone surrogate (node_buffer.cc's IndexOfString
	// asserts, J-0rck7xp), which no backend can do as Node does. So a string lowers only when it's a
	// constant whose bytes are proven free of one: any other string, computed or read from a local, stops.
	if value.Type() == ir.String {
		constant, isConstant := value.(ir.StringConstant)
		if !isConstant || holdsLoneSurrogate(l.result.Strings[constant.Index]) {
			return nil, true, l.notYet(
				args[0],
				"a Buffer.indexOf string other than a literal free of lone surrogates, on which Node aborts,",
			)
		}
	}
	lowered := []ir.Expression{buffer, value}
	if len(args) == 2 {
		offset, expressionError := l.expression(args[1])
		if expressionError != nil {
			return nil, true, expressionError
		}
		offset = fit(offset, ir.MaybeNumber)
		if offset.Type() != ir.MaybeNumber {
			return nil, true, l.notYet(args[1], "a Buffer.indexOf byteOffset that isn't number or undefined")
		}
		lowered = append(lowered, offset)
	}
	return ir.NodeBufferCall{Function: "buffer_index_of", Arguments: lowered, Returns: ir.Number}, true, nil
}

// holdsLoneSurrogate reports whether text, as Adamic holds it in WTF-8, holds a lone surrogate: 0xED, a
// lead byte that never continues a sequence, followed by a byte from 0xA0 to 0xBF.
func holdsLoneSurrogate(text string) bool {
	for index := 0; index+1 < len(text); index++ {
		if text[index] == 0xed && text[index+1] >= 0xa0 && text[index+1] <= 0xbf {
			return true
		}
	}
	return false
}
