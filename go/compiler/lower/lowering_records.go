package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"strings"
)

// recordElement recognizes resolved mutable string dictionaries, including named keys, and a readonly one the
// program holds as a record (readonlyRecordType).
func (lowering *lowering) recordElement(subjectType *checker.Type) *checker.Type {
	if subjectType == nil {
		return nil
	}
	concrete := lowering.concrete(subjectType)
	if concrete.Flags()&checker.TypeFlagsObject == 0 ||
		lowering.isArrayType(concrete) ||
		checker.IsTupleType(concrete) ||
		isClassInstance(concrete) {
		return nil
	}
	if element := lowering.finitePartialRecordElement(concrete); element != nil {
		return element
	}
	if base := lowering.pickedRecordBase(concrete); base != nil {
		return lowering.recordElement(base)
	}
	if lowering.enumerationRecordStorageType(concrete) {
		return nil
	}
	infos := lowering.checker.GetIndexInfosOfType(concrete)
	for _, info := range infos {
		if declaration := info.Declaration(); declaration != nil {
			file := ast.GetSourceFileOfNode(declaration)
			if load.IsLibrary(file) && strings.Contains(string(file.AsSourceFile().FileName()), ".regexp.") {
				return nil
			}
		}
	}
	if len(infos) != 1 ||
		infos[0].KeyType().Flags() != checker.TypeFlagsString ||
		infos[0].IsReadonly() && !lowering.readonlyRecordType(concrete) ||
		len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindCall)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindConstruct)) != 0 {
		return nil
	}
	return infos[0].ValueType()
}
func (lowering *lowering) recordLiteralElement(node *ast.Node) *checker.Type {
	if slot := lowering.slotType(node); slot != nil {
		if element := lowering.recordElement(lowering.checker.GetNonNullableType(slot)); element != nil {
			return element
		}
		// A literal going into a union of records is built as the record its parameter reads.
		if element := lowering.recordUnionElement(lowering.checker.GetNonNullableType(slot), ""); element != nil {
			return element
		}
		if element := lowering.recordUnionDictionaryMember(
			node,
			lowering.checker.GetNonNullableType(slot),
		); element != nil {
			return element
		}
	}
	return lowering.recordElement(lowering.checker.GetTypeAtLocation(node))
}

// recordUnionDictionaryMember is the element of the one dictionary member of a union slot a literal fits, when
// it fits no fixed-object member, so the literal is built as that dictionary: tsc's { k: ["a"] } into
// CompilerOptionsValue is a MapLike<string[]>. Built fixed, a read that narrows the slot's value to its
// dictionary member (recordReadHeapMember) found a fixed object and stopped on an honest value, Language's g5
// p06 on #6c4swvt. A literal that fits a fixed-object member too, or two dictionaries, is built as before, as is
// one in a library's union (Object.entries' { [s: string]: T } | ArrayLike<T>), whose adapter reads the
// value's own storage.
func (lowering *lowering) recordUnionDictionaryMember(literal *ast.Node, slot *checker.Type) *checker.Type {
	if slot.Flags()&checker.TypeFlagsUnion == 0 {
		return nil
	}
	own := lowering.checker.GetTypeAtLocation(literal)
	var found *checker.Type
	for _, member := range lowering.definedMembers(slot) {
		if member.Flags()&checker.TypeFlagsObject == 0 || !lowering.checker.IsTypeAssignableTo(own, member) {
			continue
		}
		element := lowering.recordElement(member)
		if element == nil || found != nil {
			return nil
		}
		// Only a dictionary the program declares: a library's (Object.entries' { [s: string]: T }, Record) is a
		// parameter its own adapter reads by the value's actual storage.
		symbol := lowering.unbranded(member).Symbol()
		if symbol == nil ||
			len(symbol.Declarations()) == 0 ||
			load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0])) ||
			load.IsPrelude(ast.GetSourceFileOfNode(symbol.Declarations()[0])) {
			return nil
		}
		found = element
	}
	return found
}
func (lowering *lowering) recordSlot(node *ast.Node) (ir.Type, error) {
	subjectType := lowering.recordElement(lowering.checker.GetTypeAtLocation(node))
	if subjectType == nil {
		return 0, lowering.notYet(node, "a record without a pure mutable string index signature")
	}
	of, known := lowering.recordStorageType(subjectType)
	if !known {
		return 0, lowering.notYet(node, "a record value of type "+lowering.checker.TypeToString(subjectType))
	}
	return of, nil
}
func (lowering *lowering) recordTarget(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	// The host owns environment entries; their reads use the host slice, not record storage.
	if _, environment := lowering.nodeEnvironmentAccess(unwrapped); environment {
		return false
	}
	if unwrapped.Kind == ast.KindElementAccessExpression {
		return lowering.recordElement(
			lowering.checker.GetTypeAtLocation(unwrapped.AsElementAccessExpression().Expression),
		) != nil
	}
	if unwrapped.Kind == ast.KindPropertyAccessExpression {
		return lowering.recordElement(
			lowering.checker.GetTypeAtLocation(unwrapped.AsPropertyAccessExpression().Expression),
		) != nil
	}
	return false
}

// recordUnionElement is the element of a union whose defined members are each record storage of one
// slot representation, with the named key held one way on every member. Such a value is the bare record
// pointer, so a read off it is a record read. Only reads and literals take it, never a write or a delete.
func (lowering *lowering) recordUnionElement(subjectType *checker.Type, name string) *checker.Type {
	if subjectType == nil || subjectType.Flags()&checker.TypeFlagsUnion == 0 {
		return nil
	}
	var first *checker.Type
	var shared ir.Type
	var named ir.Type
	for index, member := range lowering.definedMembers(subjectType) {
		element := lowering.recordElement(member)
		if element == nil {
			return nil
		}
		of, known := lowering.recordStorageType(element)
		if !known {
			return nil
		}
		// A member without the key reads it through its index signature, which is another contract.
		contract := ir.Type(0)
		if name != "" {
			if property := lowering.checker.GetPropertyOfType(member, name); property != nil {
				contract, known = lowering.representation(lowering.checker.GetTypeOfSymbol(property))
				if !known {
					return nil
				}
			}
		}
		if index == 0 {
			first, shared, named = element, of, contract
		} else if of != shared || contract != named {
			return nil
		}
	}
	return first
}

// recordReadTarget is recordTarget, widened for a read to a union of like record storage.
func (lowering *lowering) recordReadTarget(node *ast.Node) bool {
	if lowering.recordTarget(node) {
		return true
	}
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindPropertyAccessExpression {
		return lowering.recordUnionElement(
			lowering.checker.GetTypeAtLocation(unwrapped.AsPropertyAccessExpression().Expression),
			unwrapped.Name().Text(),
		) != nil
	}
	return false
}

// indexSignatureStorageGap stops an index signature that is neither an enumeration's nor a record's
// storage.
func (lowering *lowering) indexSignatureStorageGap(node *ast.Node) error {
	if node.Kind == ast.KindIndexSignature && !lowering.enumerationIndexSignature(node) {
		if lowering.recordElement(lowering.checker.GetTypeAtLocation(node.Parent)) == nil {
			return lowering.notYet(
				node,
				"a non-mutable unrestricted string signature, or numeric, symbol, patterned or callable dictionary storage",
			)
		}
	}
	return nil
}

func init() {
	refusalRules.register(1200, "indexSignatureStorageGap", (*lowering).indexSignatureStorageGap)
}

// deleteRefusal refuses delete on anything but a record entry.
func (lowering *lowering) deleteRefusal(node *ast.Node) error {
	if node.Kind == ast.KindDeleteExpression &&
		!lowering.recordTarget(node.AsDeleteExpression().Expression) &&
		!lowering.nodeProcessEnvironmentDelete(node) {
		return &Refused{
			Where: lowering.program.Where(node),
			What:  "delete",
			Fix:   "fixed objects cannot lose fields; use a record or Map",
		}
	}
	return nil
}

func init() { refusalRules.register(1300, "deleteRefusal", (*lowering).deleteRefusal) }

func recordPrototypeName(name string) bool {
	switch name {
	case "constructor", "__defineGetter__", "__defineSetter__", "hasOwnProperty", "__lookupGetter__",
		"__lookupSetter__", "isPrototypeOf", "propertyIsEnumerable", "toString", "valueOf", "__proto__",
		"toLocaleString":
		return true
	}
	return false
}

type recordKeyMode uint8

const (
	recordKeyUnchecked recordKeyMode = iota
	recordKeyPrototypeCheck
	recordKeyValueRead
)

func (lowering *lowering) recordKey(node *ast.Node, mode recordKeyMode) (ir.Expression, error) {
	unwrapped := ast.SkipParentheses(node)
	if mode != recordKeyUnchecked &&
		(unwrapped.Kind == ast.KindStringLiteral || unwrapped.Kind == ast.KindNoSubstitutionTemplateLiteral) &&
		recordPrototypeName(unwrapped.Text()) {
		return nil, &Refused{
			Where: lowering.program.Where(node),
			What:  "record key " + unwrapped.Text() + " names an Object.prototype member",
			Fix:   "use an own-property test and a supported own-key operation; inherited values are outside the record's value type",
		}
	}
	key, expressionError := lowering.expression(node)
	if expressionError != nil {
		return nil, expressionError
	}
	if key.Type() == ir.Number {
		return ir.NumberToString{Value: key}, nil
	}
	// Family 115, Adamic's Nov 24 19:29:49Z ruling on #bbssdcy and Language's
	// conditions: a record value read evaluates the key once, converts only its
	// number arm by ECMAScript NumberToString, and keeps the same own-key lookup.
	// Check the string arm because a call can put back a narrowed-away arm (narrowed.go:11).
	if mode == recordKeyValueRead &&
		key.Type() == ir.Union &&
		recordBoxedKeyType(lowering.concrete(lowering.checker.GetTypeAtLocation(node))) {
		function := -1
		if lowering.function != nil {
			function = lowering.functionIndex
		}
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "record_key", Type: ir.Union, Function: function, ExpressionAssigned: true},
		)
		held := ir.Read{Local: local, Of: ir.Union}
		isNumber := ir.Binary{
			Operator: ir.Equal,
			Left:     ir.TypeOf{Value: held},
			Right:    ir.StringConstant{Index: lowering.constant("number")},
		}
		return ir.Effects{
			Body: []ir.Statement{ir.Declare{Local: local, Value: key}},
			Result: ir.Conditional{
				Condition: isNumber,
				WhenTrue:  ir.NumberToString{Value: ir.Narrow{Value: held, To: ir.Number}},
				WhenNot: ir.Narrow{
					Value:   held,
					To:      ir.String,
					Checked: true,
					Message: "union member where the checker narrowed it away: a call since the narrowing put it back",
				},
				Of: ir.String,
			},
		}, nil
	}
	if key.Type() != ir.String {
		return nil, lowering.notYet(node, "a record key other than string or number")
	}
	return key, nil
}

func recordBoxedKeyType(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	for _, arm := range proven.Types() {
		if arm.Flags()&(checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike) == 0 {
			return false
		}
	}
	return true
}

func (lowering *lowering) recordAccess(
	node *ast.Node,
	mode recordKeyMode,
	optionalElement *checker.Type,
) (ir.Expression, ir.Expression, ir.Type, error) {
	read := mode != recordKeyUnchecked
	unwrapped := ast.SkipParentheses(node)
	var receiver *ast.Node
	var keyNode *ast.Node
	var name string
	if unwrapped.Kind == ast.KindElementAccessExpression {
		expression := unwrapped.AsElementAccessExpression()
		if expression.QuestionDotToken != nil {
			return nil, nil, 0, lowering.notYet(node, "optional record indexing")
		}
		receiver, keyNode = expression.Expression, expression.ArgumentExpression
	} else {
		expression := unwrapped.AsPropertyAccessExpression()
		if expression.QuestionDotToken != nil && optionalElement == nil {
			return nil, nil, 0, lowering.notYet(node, "optional record property access")
		}
		receiver = expression.Expression
		name = expression.Name().Text()
	}
	var of ir.Type
	var accessError error
	if optionalElement != nil {
		var known bool
		of, known = lowering.recordStorageType(optionalElement)
		if !known {
			return nil, nil, 0, lowering.notYet(
				receiver,
				"a record value of type "+lowering.checker.TypeToString(optionalElement),
			)
		}
	} else {
		of, accessError = lowering.recordSlot(receiver)
		if element := lowering.recordUnionElement(
			lowering.checker.GetTypeAtLocation(receiver),
			name,
		); accessError != nil && element != nil && read {
			// Only recordReadTarget's reads reach here with a union; writes and deletes ask recordTarget.
			of, _ = lowering.recordStorageType(element)
			accessError = nil
		}
	}
	if accessError != nil {
		return nil, nil, 0, accessError
	}
	expression, accessError := lowering.expression(receiver)
	if accessError != nil {
		return nil, nil, 0, accessError
	}
	var key ir.Expression
	if keyNode != nil {
		key, accessError = lowering.recordKey(keyNode, mode)
	} else {
		if read && recordPrototypeName(name) {
			return nil, nil, 0, &Refused{
				Where: lowering.program.Where(node),
				What:  "record key " + name + " names an Object.prototype member",
				Fix:   "use own keys",
			}
		}
		key = ir.StringConstant{Index: lowering.constant(name)}
	}
	return expression, key, of, accessError
}
func (lowering *lowering) recordReadValue(
	node *ast.Node,
	stored ir.Expression,
	here *checker.Type,
) (ir.Expression, error) {
	read, recordReadTypeError := lowering.recordReadType(node, stored, here)
	if recordReadTypeError != nil {
		return nil, recordReadTypeError
	}
	if !lowering.includesUndefined(here) && !recordTagObservation(node) {
		// Under a ?. a reference's Defined would throw where Node reads undefined, and a catch
		// would take that throw, a branch Node never takes (#70kdt66); a scalar's Unwrap would
		// stop where Node reads undefined. A call TypeScript's narrowing doesn't see can delete
		// the key, so the read can be missing here. Until the ?. parent's own test reads it, it
		// stops. A union carries its own undefined to that test, with neither check.
		if read.Type() != ir.Union && optionalChainOperand(node) {
			return nil, lowering.notYet(
				node,
				"a record's value narrowed present and read under ?. (a call since the narrowing can delete its key, and the ?. would see it missing only after a TypeError)",
			)
		}
		if narrowed, known := lowering.representation(here); known && read.Type().IsMaybe() && !narrowed.IsMaybe() {
			read = ir.Unwrap{Value: read}
		}
		if read.Type().IsReference() && read.Type() != ir.Union {
			message := "undefined where the checker narrowed it away: a call since the narrowing put it back"
			if parent := node.Parent; parent != nil &&
				parent.Kind == ast.KindPropertyAccessExpression &&
				parent.AsPropertyAccessExpression().Expression == node {
				message = "TypeError: Cannot read properties of undefined (reading '" + parent.Name().Text() + "')"
			}
			read = ir.Defined{Value: read, Message: message}
		}
	}
	return read, nil
}

// recordOptionalChain recognizes a named read whose own ?. tests its receiver.
// In a continuing chain the shared guard hides that token from questionDot.
func (lowering *lowering) recordOptionalChain(node *ast.Node) (*ast.Node, *checker.Type) {
	if node.Kind != ast.KindPropertyAccessExpression || !lowering.questionDot(node) {
		return nil, nil
	}
	if _, environment := lowering.nodeEnvironmentAccess(node); environment {
		return nil, nil
	}
	access := node.AsPropertyAccessExpression()
	receiver := lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression))
	element := lowering.recordElement(receiver)
	if element == nil {
		element = lowering.recordUnionElement(receiver, access.Name().Text())
	}
	return node, element
}

func (lowering *lowering) recordOptionalRead(root *ast.Node, element *checker.Type) (ir.Expression, error) {
	receiver, key, slot, recordAccessError := lowering.recordAccess(root, recordKeyValueRead, element)
	if recordAccessError != nil {
		return nil, recordAccessError
	}
	if receiver.Type() != ir.Record && receiver.Type() != ir.Union {
		return nil, lowering.notYet(root, "optional property access on a record without record storage")
	}
	function := -1
	if lowering.function != nil {
		function = lowering.functionIndex
	}
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "optional_record_receiver", Type: receiver.Type(), Function: function, ExpressionAssigned: true},
	)
	saved := ir.Read{Local: local, Of: receiver.Type()}
	var record ir.Expression = saved
	if saved.Type() == ir.Union {
		record = ir.Narrow{
			Value:   saved,
			To:      ir.Record,
			Checked: true,
			Message: "optional record read of a value that isn't a record: the receiver's null and undefined test didn't run",
		}
	}
	lookup := ir.RecordCall{
		Method:    "get",
		Arguments: []ir.Expression{record, key},
		Element:   slot,
		Returns:   ir.Maybe(slot),
	}
	here := lowering.checker.GetTypeAtLocation(root)
	var read ir.Expression = lookup
	var entry ir.Read
	// The checker can type a direct optional read as present even when a
	// write through the index signature deleted its key. Keep absence
	// distinct from a present value that violates the declared field type.
	checkMissingKey := !lowering.includesUndefined(here) && !recordTagObservation(root)
	if checkMissingKey {
		entry = ir.Read{Local: len(lowering.result.Locals), Of: lookup.Type()}
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "optional_record_entry", Type: entry.Of, Function: function, ExpressionAssigned: true},
		)
		read = entry
	}
	value, recordReadValueError := lowering.recordReadValue(root, read, here)
	if recordReadValueError != nil {
		return nil, recordReadValueError
	}
	if checkMissingKey {
		of := ir.Maybe(value.Type())
		own := ir.RecordCall{Method: "hasOwn", Arguments: []ir.Expression{record, key}, Returns: ir.Boolean}
		missing := ir.Binary{
			Operator: ir.And,
			Left:     ir.IsUndefined{Value: entry},
			Right:    ir.Unary{Operator: ir.Not, Operand: own},
		}
		absent := fit(ir.Undefined{}, of)
		value = ir.Effects{Body: []ir.Statement{ir.Declare{Local: entry.Local, Value: lookup}}, Result: ir.Conditional{
			Condition: missing,
			WhenTrue:  absent, WhenNot: fit(value, of), Of: of,
		}}
	}
	of := ir.Maybe(value.Type())
	return ir.Effects{Body: []ir.Statement{ir.Declare{Local: local, Value: receiver}}, Result: ir.Conditional{
		Condition: ir.Unary{
			Operator: ir.Not,
			Operand:  ir.Binary{Operator: ir.Or, Left: ir.IsUndefined{Value: saved}, Right: ir.IsNull{Value: saved}},
		},
		WhenTrue: fit(value, of), WhenNot: fit(ir.Undefined{}, of), Of: of,
	}}, nil
}

func (lowering *lowering) recordExpression(node *ast.Node) (ir.Expression, bool, error) {
	if root, element := lowering.recordOptionalChain(node); element != nil {
		value, recordOptionalReadError := lowering.recordOptionalRead(root, element)
		return value, true, recordOptionalReadError
	}
	if lowering.recordTarget(node) ||
		lowering.recordReadTarget(node) && !lowering.recordReadDiscarded(node) && !lowering.recordReadOwnGuarded(node) {
		discarded := lowering.recordReadDiscarded(node)
		guarded := lowering.recordReadOwnGuarded(node)
		mode := recordKeyUnchecked
		if !discarded && !guarded {
			mode = recordKeyValueRead
		}
		record, key, of, recordAccessError := lowering.recordAccess(node, mode, nil)
		if recordAccessError != nil {
			return nil, true, recordAccessError
		}
		var read ir.Expression = ir.RecordCall{
			Method:    "get",
			Arguments: []ir.Expression{record, key},
			Element:   of,
			Returns:   ir.Maybe(of),
		}
		if discarded {
			return lowering.recordOwnRead(record, key, of), true, nil
		}
		if guarded {
			read = lowering.recordOwnRead(record, key, of)
		}
		read, recordReadValueError := lowering.recordReadValue(node, read, lowering.checker.GetTypeAtLocation(node))
		return read, true, recordReadValueError
	}
	if node.Kind == ast.KindDeleteExpression && lowering.recordTarget(node.AsDeleteExpression().Expression) {
		record, key, of, recordAccessError := lowering.recordAccess(
			node.AsDeleteExpression().Expression,
			recordKeyUnchecked,
			nil,
		)
		return ir.RecordCall{
			Method:    "delete",
			Arguments: []ir.Expression{record, key},
			Element:   of,
			Returns:   ir.Boolean,
		}, true, recordAccessError
	}
	if value, handled, recordScalarComparisonError := lowering.recordScalarComparison(node); handled {
		return value, true, recordScalarComparisonError
	}
	if node.Kind != ast.KindBinaryExpression {
		return nil, false, nil
	}
	binaryExpression := node.AsBinaryExpression()
	if binaryExpression.OperatorToken.Kind == ast.KindInKeyword &&
		lowering.recordElement(lowering.checker.GetTypeAtLocation(binaryExpression.Right)) != nil {
		key, recordKeyError := lowering.recordKey(binaryExpression.Left, recordKeyPrototypeCheck)
		if recordKeyError != nil {
			return nil, true, recordKeyError
		}
		record, expressionError := lowering.expression(binaryExpression.Right)
		return ir.RecordCall{
			Method:    "has",
			Arguments: []ir.Expression{key, record},
			Returns:   ir.Boolean,
		}, true, expressionError
	}
	if (binaryExpression.OperatorToken.Kind == ast.KindEqualsToken ||
		binaryExpression.OperatorToken.Kind == ast.KindQuestionQuestionEqualsToken) &&
		lowering.recordTarget(binaryExpression.Left) {
		mode := recordKeyUnchecked
		if binaryExpression.OperatorToken.Kind == ast.KindQuestionQuestionEqualsToken {
			mode = recordKeyPrototypeCheck
		}
		record, key, of, recordAccessError := lowering.recordAccess(binaryExpression.Left, mode, nil)
		if recordAccessError != nil {
			return nil, true, recordAccessError
		}
		value, expressionError := lowering.expression(binaryExpression.Right)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if recordNamedWriteError := lowering.recordNamedWrite(
			binaryExpression.Left,
			binaryExpression.Right,
		); recordNamedWriteError != nil {
			return nil, true, recordNamedWriteError
		}
		returns := value.Type()
		value = fit(value, of)
		if value.Type() != of {
			return nil, true, lowering.notYet(node, "a record write with a different slot representation")
		}
		if binaryExpression.OperatorToken.Kind == ast.KindQuestionQuestionEqualsToken {
			if of.IsMaybe() || of == ir.Union {
				return nil, true, lowering.notYet(node, "record ??= with a tagged optional value")
			}
			return ir.RecordCoalesce{
				Record:  record,
				Key:     key,
				Value:   value,
				Element: of,
				Site:    lowering.writeSite(recordReceiver(binaryExpression.Left)),
			}, true, nil
		}
		write := ir.Expression(ir.RecordCall{
			Method:    "set",
			Arguments: []ir.Expression{record, key, value},
			Element:   of,
			Returns:   of,
			Site:      lowering.writeSite(recordReceiver(binaryExpression.Left)),
		})
		if of == ir.Union && returns != of {
			write = ir.Narrow{Value: write, To: returns}
		} else if of.IsMaybe() && returns == of.Present() {
			write = ir.Unwrap{Value: write}
		}
		return write, true, nil
	}
	return nil, false, nil
}
func recordReceiver(node *ast.Node) *ast.Node {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindElementAccessExpression {
		return unwrapped.AsElementAccessExpression().Expression
	}
	return unwrapped.AsPropertyAccessExpression().Expression
}
func (lowering *lowering) recordLiteral(node *ast.Node, subjectType *checker.Type) (ir.Expression, error) {
	of, known := lowering.recordStorageType(subjectType)
	if !known {
		return nil, lowering.notYet(node, "record values with an unsupported slot representation")
	}
	record := lowering.recordLiteralType(node)
	result := ir.RecordLiteral{Element: of, Site: lowering.writeSite(node)}
	// The record type it's built as is its graph identity, as an object literal's slot type is
	// (graphAllocation): a record of a type graphTypes selects is a graph member wherever it flows, and
	// graphFlows adds the literal's own site where a graph value is demanded through it (#1vb0x5s).
	if record != nil {
		result.GraphTypes = []int{lowering.cycleTypeId(lowering.concrete(record))}
	}
	// The record types noteRecordSlot asks a seed's slot to reach (reachedRecords). The empty fallback a
	// spread of R | undefined takes below is a second allocation, but it holds nothing and is only spread
	// into this literal, so it can't close a cycle by itself (Lower's read on #t5q4prw).
	lowering.graphRecords = append(
		lowering.graphRecords,
		graphRecordSite{node: node, record: record, empty: len(node.AsObjectLiteralExpression().Properties.Nodes) == 0},
	)
	for index, property := range node.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			if index != 0 {
				return nil, &Refused{
					Where: lowering.program.Where(property),
					What:  "a spread after the first field",
					Fix:   "spread once, first (adamic/single-spread)",
				}
			}
			source := property.AsSpreadAssignment().Expression
			// A source that may be undefined or null (tracing.ts's args: Args | undefined) is judged as
			// the record it holds when present, since JavaScript's { ...undefined } and { ...null } copy
			// nothing. Only this site strips them: recordElement's other callers read, write, delete or
			// walk the record itself, where undefined throws or isn't a record.
			own := lowering.checker.GetTypeAtLocation(source)
			present := own
			if own.Flags()&checker.TypeFlagsUnion != 0 {
				present = lowering.checker.GetNonNullableType(own)
			}
			mayBeMissing := present != own
			element := lowering.recordElement(present)
			if element == nil {
				return nil, lowering.notYet(property, "a spread into record storage from a fixed object")
			}
			if walk := newRecordStorageWalk(); !lowering.sameRecordStorage(element, subjectType, walk) ||
				!lowering.sameKeeping(element, subjectType, map[[2]*checker.Type]bool{}) {
				if walk.bounded {
					return nil, lowering.recordStorageBounded(property, element, subjectType)
				}
				return nil, lowering.notYet(property, "record spread values seen through different storage")
			}
			if widened := lowering.widened(element, subjectType, map[[2]*checker.Type]bool{}); widened != nil {
				return nil, &Refused{
					Where: lowering.program.Where(property),
					What:  "record spread shares values with an invariant-mutable slot that the target can widen",
					Fix:   "keep the value's mutable fields invariant or copy the values too (adamic/invariant-mutable)",
				}
			}
			var spreadOf ir.Type
			var recordSlotError error
			if mayBeMissing {
				// recordSlot asks the source's own type, which the missing arm keeps from being a record.
				var known bool
				if spreadOf, known = lowering.recordStorageType(element); !known {
					return nil, lowering.notYet(
						source,
						"a record value of type "+lowering.checker.TypeToString(element),
					)
				}
			} else if spreadOf, recordSlotError = lowering.recordSlot(source); recordSlotError != nil {
				return nil, recordSlotError
			}
			if spreadOf != of {
				return nil, lowering.notYet(property, "record spread with a different value representation")
			}
			var expressionError error
			result.Spread, expressionError = lowering.expression(source)
			if expressionError != nil {
				return nil, expressionError
			}
			if mayBeMissing {
				// A missing record is a null pointer natively (or, where null may be held, the boxed
				// union's null), which the spread's walk can't read, so the source is tested as it runs:
				// present, it's spread as the record pointer the union holds bare; missing, an empty record
				// is, and nothing is copied. The source is evaluated once, as Coalesce's Value.
				if result.Spread.Type() != ir.Record && result.Spread.Type() != ir.Union {
					return nil, lowering.notYet(
						property,
						"a spread into record storage from a record that may be missing, held as other than a record or a union",
					)
				}
				result.Spread = ir.Coalesce{
					Value:    result.Spread,
					Fallback: ir.RecordLiteral{Element: of},
					Of:       ir.Record,
				}
			}
			continue
		}
		if property.Kind != ast.KindPropertyAssignment && property.Kind != ast.KindShorthandPropertyAssignment {
			return nil, lowering.notYet(property, "a record literal member other than a data entry")
		}
		name := property.Name()
		var key ir.Expression
		var entryError error
		if name.Kind == ast.KindComputedPropertyName {
			if recordComputedEntryError := lowering.recordComputedEntry(
				node,
				property,
				of,
			); recordComputedEntryError != nil {
				return nil, recordComputedEntryError
			}
			key, entryError = lowering.recordKey(name.AsComputedPropertyName().Expression, recordKeyUnchecked)
		} else {
			if property.Kind == ast.KindPropertyAssignment && name.Text() == "__proto__" {
				return nil, lowering.notYet(property, "a prototype-setting record literal")
			}
			// A numeric name is the key its number's canonical string is, as JavaScript's ToPropertyKey
			// makes it: the scanner keeps a numeric literal's text as that string already (jsnum's
			// String, so 0x1F is "31", 1e3 is "1000" and 1.50 is "1.5"). Its name never goes through
			// l.expression, where the checker reads a property name as its property's type, not a number.
			key = ir.StringConstant{Index: lowering.constant(name.Text())}
		}
		if entryError != nil {
			return nil, entryError
		}
		var expression ir.Expression
		if property.Kind == ast.KindPropertyAssignment {
			expression, entryError = lowering.expression(property.AsPropertyAssignment().Initializer)
		} else {
			expression, entryError = lowering.shorthand(property)
		}
		if entryError != nil {
			return nil, entryError
		}
		expression = fit(expression, of)
		if expression.Type() != of {
			return nil, lowering.notYet(property, "a record literal value with a different representation")
		}
		result.Entries = append(result.Entries, ir.RecordEntry{Key: key, Value: expression})
	}
	return result, nil
}
func (lowering *lowering) recordObjectCall(node *ast.Node, name string) (ir.Expression, bool, error) {
	return lowering.recordObjectCallArguments(node, name, node.AsCallExpression().Arguments.Nodes)
}

func (lowering *lowering) recordObjectCallArguments(
	node *ast.Node,
	name string,
	arguments []*ast.Node,
) (ir.Expression, bool, error) {
	if len(arguments) == 0 || lowering.recordElement(lowering.checker.GetTypeAtLocation(arguments[0])) == nil {
		return nil, false, nil
	}
	if name != "keys" && name != "values" && name != "entries" && name != "hasOwn" {
		if _, _, admitted := lowering.recordDefineShape(node); admitted {
			// As a statement, recordDefineStatement lowers it; its result, the object, isn't yet.
			return nil, true, lowering.notYet(node, "Object.defineProperty on a record whose result is used")
		}
		switch name {
		case "defineProperty", "defineProperties", "getOwnPropertyDescriptor", "getOwnPropertyDescriptors",
			"getPrototypeOf", "setPrototypeOf", "create":
			// Descriptors and prototypes on a record are refused as on any object (lowering_library_object.go, the
			// Expandos row): an expando or prototype surgery, never a shape we'll build. Only C4's one
			// define is admitted, above and in recordDefineStatement (Adamic's ruling on #3xq2xzc).
			return nil, false, nil
		}
		return nil, true, lowering.notYet(node, "Object."+name+" on a record")
	}
	// A Pick holds the whole record, so its values include fields it doesn't name, held otherwise.
	if (name == "values" || name == "entries") &&
		lowering.pickedRecordBase(lowering.checker.GetTypeAtLocation(arguments[0])) != nil {
		return nil, true, lowering.notYet(
			node,
			"Object."+name+" on a Pick of a record, which holds fields the Pick doesn't name",
		)
	}
	count := 1
	if name == "hasOwn" {
		count = 2
	}
	if len(arguments) != count {
		return nil, true, lowering.notYet(node, "record Object operation argument count")
	}
	of, recordSlotError := lowering.recordSlot(arguments[0])
	if recordSlotError != nil {
		return nil, true, recordSlotError
	}
	expression, expressionError := lowering.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	result := ir.RecordCall{Method: name, Arguments: []ir.Expression{expression}, Element: of, Returns: ir.Array}
	if name == "entries" {
		result.ElementNullish = lowering.slotNullish(
			lowering.recordElement(lowering.checker.GetTypeAtLocation(arguments[0])),
			of,
		)
		lowering.unplannedAllocation(
			node,
			lowering.recordElement(lowering.checker.GetTypeAtLocation(arguments[0])),
			"a record's entries",
		)
	}
	if name == "hasOwn" {
		expression, recordKeyError := lowering.recordKey(arguments[1], recordKeyUnchecked)
		if recordKeyError != nil {
			return nil, true, recordKeyError
		}
		result.Arguments = append(result.Arguments, expression)
		result.Returns = ir.Boolean
	}
	return result, true, nil
}

// Aliases cannot change the native storage kind, even when tsc accepts the structural view.
func (lowering *lowering) recordStorageView(node *ast.Node) error {
	source, target := lowering.recordViewSite(node)
	if source == nil {
		return nil
	}
	// A cast jsonObjectArmCast proves hands this slot the union's own record arm, tested at the cast, so there's no
	// storage to view. The skip stands on the two rules that keep anything else out of that arm before the cast:
	// the storage relation (viewSite, #2msw6t8), which stops a fixed object, a fixed result, a viewed field or an
	// array of fixed objects entering the union, and invariant-mutable's record arm, which refuses a narrower record
	// (Record<string, number>) or a tuple seen as the union (Language's f01 to f07 on #5tkp7ym).
	if node.Kind == ast.KindAsExpression && lowering.refusal.checkedCasts[node] {
		if proof, castProofError := lowering.castProof(
			node,
		); castProofError == nil && proof.arrayArm != nil && proof.arrayArm.jsonObject {
			return nil
		}
	}
	// A .ts view may drop a named contract its reads hold (droppedContractRead); .a refuses it at the
	// write (#bq3fvdt), in recordDeclaredKeyRefusal before this rule.
	lowering.droppedContractsRead = strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".ts")
	defer func() { lowering.droppedContractsRead = false }()
	own := lowering.checker.GetTypeAtLocation(source)
	stored, literal, bounded := lowering.branchesStoredAs(source, target)
	if literal && stored {
		return nil
	}
	if walk := newRecordStorageWalk(); literal || !lowering.sameRecordStorage(own, target, walk) {
		if literal && bounded || walk.bounded {
			return lowering.recordStorageBounded(node, own, target)
		}
		return lowering.notYet(node, "a "+
			lowering.checker.TypeToString(own)+
			" seen as "+
			lowering.checker.TypeToString(target)+
			" (fixed objects and records have different storage; copy explicitly"+
			lowering.readonlyRecordReason(target, source)+
			")")
	}
	return nil
}

// recordViewSite is the value a node puts into a typed slot and the slot's type, as recordStorageView
// judges them, or nil: an initializer, an as expression, a view site, or a shorthand property, but an
// object literal, which is made as its slot, and an argument the library's own record operations take.
func (lowering *lowering) recordViewSite(node *ast.Node) (*ast.Node, *checker.Type) {
	var source *ast.Node
	var target *checker.Type
	if node.Kind == ast.KindVariableDeclaration {
		source = node.AsVariableDeclaration().Initializer
		if source != nil {
			target = lowering.checker.GetTypeAtLocation(node.Name())
		}
	} else if node.Kind == ast.KindAsExpression {
		source = node.AsAsExpression().Expression
		target = lowering.checker.GetTypeAtLocation(node)
	} else if node.Kind == ast.KindShorthandPropertyAssignment {
		// { bag } puts the variable bag into the literal's property bag, the same site as { bag: bag }'s
		// initializer, which viewSite takes. The shorthand isn't an expression and viewSite never sees it,
		// so a fixed object went into a record slot here unjudged, and a write through the record ran
		// adamic_record_define on it (#mez92e7, Language's f02: an ASan segmentation fault in map.c where Node prints 1
		// 3).
		source = node.Name()
		target = lowering.slotType(node.Name())
	} else if lowering.isExpression(node) && viewSite(node) {
		source = node
		target = lowering.slotType(node)
	}
	if source == nil || target == nil || ast.SkipParentheses(source).Kind == ast.KindObjectLiteralExpression {
		return nil, nil
	}
	if lowering.recordLibraryArgument(source) {
		return nil, nil // Intrinsic adapters validate the actual storage, not their erased checker parameter.
	}
	if parent := source.Parent; parent != nil && parent.Kind == ast.KindCallExpression {
		if lowering.detachedOwnCallReceiver(parent) != nil {
			return nil, nil
		}
		callee := ast.SkipParentheses(parent.AsCallExpression().Expression)
		if lowering.isLibraryGlobal(callee, "String") {
			return nil, nil
		}
		if callee.Kind == ast.KindPropertyAccessExpression && (lowering.isLibraryGlobal(
			callee.AsPropertyAccessExpression().Expression,
			"Object",
		) || lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "JSON")) {
			return nil, nil
		}
	}
	return source, target
}

func init() { refusalRules.register(2000, "recordStorageView", (*lowering).recordStorageView) }

// branchesStoredAs judges a source that can evaluate to an object literal one value at a time: each arm
// of a conditional, and an arrow's expression body against the target's return. A literal is stored as
// what objectLiteral builds it as (recordLiteralElement: its slot's record, else its own type), never
// as its own type alone, so a literal built fixed meets the target as fixed. literal reports whether
// any arm was an object literal; when none was, the source's own type is judged as before. bounded
// reports whether any arm's walk stopped at typeNesting's bound, so a false stored may mean only that
// the walk couldn't see to the end (#fzx0j5z).
func (lowering *lowering) branchesStoredAs(source *ast.Node, target *checker.Type) (stored, literal, bounded bool) {
	node := ast.SkipParentheses(source)
	switch node.Kind {
	case ast.KindObjectLiteralExpression:
		built := lowering.checker.GetTypeAtLocation(node)
		if slot := lowering.slotType(node); slot != nil &&
			lowering.recordLiteralElement(node) != nil &&
			lowering.recordElement(lowering.checker.GetNonNullableType(slot)) != nil {
			built = lowering.checker.GetNonNullableType(slot)
		}
		walk := newRecordStorageWalk()
		return lowering.sameRecordStorage(built, target, walk), true, walk.bounded
	case ast.KindConditionalExpression:
		conditional := node.AsConditionalExpression()
		whenTrue, trueLiteral, trueBounded := lowering.branchesStoredAs(conditional.WhenTrue, target)
		whenFalse, falseLiteral, falseBounded := lowering.branchesStoredAs(conditional.WhenFalse, target)
		return whenTrue && whenFalse, trueLiteral || falseLiteral, trueBounded || falseBounded
	case ast.KindArrowFunction:
		body := node.Body()
		if body == nil || body.Kind == ast.KindBlock {
			break
		}
		own, viewed := lowering.checker.GetSignaturesOfType(
			lowering.checker.GetTypeAtLocation(node),
			checker.SignatureKindCall,
		), lowering.checker.GetSignaturesOfType(lowering.checker.GetNonNullableType(target), checker.SignatureKindCall)
		if len(own) != 1 || len(viewed) != 1 {
			break
		}
		returned, bodyLiteral, returnedBounded := lowering.branchesStoredAs(
			body,
			lowering.checker.GetReturnTypeOfSignature(viewed[0]),
		)
		if !bodyLiteral {
			break
		}
		ownParameters, viewedParameters := own[0].Parameters(), viewed[0].Parameters()
		parameters := lowering.parameterStorage(func() bool {
			for index := 0; index < len(ownParameters) && index < len(viewedParameters); index++ {
				// A caller passes the viewed parameter's value into the arrow's own: that's the flow.
				if walk := newRecordStorageWalk(); !lowering.sameRecordStorage(
					lowering.checker.GetTypeOfSymbol(viewedParameters[index]),
					lowering.checker.GetTypeOfSymbol(ownParameters[index]),
					walk,
				) {
					bounded = walk.bounded
					return false
				}
			}
			return true
		})
		return returned && parameters, true, returnedBounded || bounded
	}
	walk := newRecordStorageWalk()
	return lowering.sameRecordStorage(lowering.checker.GetTypeAtLocation(node), target, walk), false, walk.bounded
}

// recordStorageWalk is one sameRecordStorage comparison: the pairs it has seen, and how deep a
// generic that instantiates itself deeper at each level is open on each side's path (typeNesting).
// bounded is set when typeNesting refused a side, and the walk answers false from there to its top, so
// a false with bounded set means the walk couldn't see to the end, not that storage differs.
type recordStorageWalk struct {
	visited  map[[2]*checker.Type]bool
	from, to typeNesting
	bounded  bool
}

// newRecordStorageWalk starts a comparison. Every caller starts its own, so no answer leans on
// another comparison's visited pairs.
func newRecordStorageWalk() *recordStorageWalk {
	return &recordStorageWalk{visited: map[[2]*checker.Type]bool{}}
}

// recordStorageBounded is the stop for a value of type from seen as to whose storage comparison
// stopped at typeNesting's bound: a valid program whose types are only too deep for the walk, not yet
// rather than different storage (#fzx0j5z).
func (lowering *lowering) recordStorageBounded(node *ast.Node, from, to *checker.Type) error {
	return lowering.notYet(
		node,
		"comparing record storage through a type that instantiates itself deeper at each level ("+
			lowering.checker.TypeToString(from)+
			" seen as "+
			lowering.checker.TypeToString(to)+
			")",
	)
}

// Structural views must preserve dictionary storage at every depth, including callbacks.
//
// Mutates: walk is the comparison's own state, its visited pairs, its nesting bounds and whether a bound was
// met, which every call of the one comparison adds to.
func (lowering *lowering) sameRecordStorage(source, target *checker.Type, walk *recordStorageWalk) bool {
	from, to := source, target
	if from == nil || to == nil || from == to || walk.visited[[2]*checker.Type{from, to}] {
		return true
	}
	if from.Flags()&checker.TypeFlagsUnion != 0 {
		walk.visited[[2]*checker.Type{from, to}] = true
		for _, member := range lowering.definedMembers(from) {
			if member.Flags()&checker.TypeFlagsNull == 0 && !lowering.sameRecordStorage(member, to, walk) {
				return false
			}
		}
		return true
	}
	if to.Flags()&checker.TypeFlagsUnion != 0 {
		walk.visited[[2]*checker.Type{from, to}] = true
		members := lowering.definedMembers(to)
		// A value enters a union that names its own type as that member, whatever other members it's
		// assignable to: CompilerOptions in CompilerOptions | PrinterOptions stays a record, and a read on
		// the union dispatches on the value it holds.
		for _, member := range members {
			if member == from {
				return true
			}
		}
		for _, member := range members {
			if lowering.checker.IsTypeAssignableTo(from, member) && !lowering.sameRecordStorage(from, member, walk) {
				return false
			}
		}
		return true
	}
	from, to = lowering.present(from), lowering.present(to)
	// An intersection of plain object shapes is held as a fixed object (objectIntersection), so on either
	// side it's judged as one: present has no single object type for it, and answering same storage let a
	// finite Partial<Record<K, V>> declaring each of its fields cross into it, and a fixed-object read of
	// it panic natively as a compiler bug where Node runs, and let it cross into a record, whose read of
	// it was a segmentation fault (#mft3zc6). As itself it takes the fixed-object road through every arm
	// below: no Pick base, no record element, no signature, no array, library or generic reference, so
	// its fields are walked. Any other intersection keeps the nil answer, as does every other type present
	// has none for.
	if from == nil && lowering.fixedObjectIntersection(source) {
		from = source
	}
	if to == nil && lowering.fixedObjectIntersection(target) {
		to = target
	}
	// A Pick of a record is stored as the whole record, so it's compared as that record.
	if base := lowering.pickedRecordBase(from); base != nil {
		from = base
	}
	if base := lowering.pickedRecordBase(to); base != nil {
		to = base
	}
	if from == nil || to == nil || from == to || walk.visited[[2]*checker.Type{from, to}] {
		return true
	}
	walk.visited[[2]*checker.Type{from, to}] = true
	// A generic that instantiates itself deeper at each level (Own<T> { next: Own<Own<T>> } seen as
	// Deep<T> { next: Deep<Deep<T>> }) is a fresh pair at every step, so visited never repeats and the
	// walk ran without end (#fzx0j5z). typeNesting (type_nesting.go) is tsc's isDeeplyNestedType: past
	// its bound on either side, the walk stops and answers false with bounded set, failing closed as not
	// yet at the caller. The pair is entered here, before any arm walks inside it, since a record's
	// element and a signature's parameters recur through their own arms without reaching the members.
	fromOk, leaveFrom := walk.from.enter(from)
	defer leaveFrom()
	toOk, leaveTo := walk.to.enter(to)
	defer leaveTo()
	if !fromOk || !toOk {
		walk.bounded = true
		return false
	}
	inside, viewed := lowering.recordElement(from), lowering.recordElement(to)
	if inside != nil || viewed != nil {
		return inside != nil &&
			viewed != nil &&
			lowering.sameRecordNamedContracts(from, to, inside, viewed, walk) &&
			lowering.sameRecordStorage(inside, viewed, walk)
	}
	fromSignatures, toSignatures := lowering.checker.GetSignaturesOfType(
		from,
		checker.SignatureKindCall,
	), lowering.checker.GetSignaturesOfType(to, checker.SignatureKindCall)
	if len(fromSignatures) > 0 && len(toSignatures) > 0 {
		ap, bp := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		parameters := lowering.parameterStorage(func() bool {
			for index := 0; index < len(ap) && index < len(bp); index++ {
				if !lowering.sameRecordStorage(
					lowering.checker.GetTypeOfSymbol(ap[index]),
					lowering.checker.GetTypeOfSymbol(bp[index]),
					walk,
				) {
					return false
				}
			}
			return true
		})
		return parameters && lowering.sameRecordStorage(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
			walk,
		)
	}
	if lowering.isArrayType(from) ||
		checker.IsTupleType(from) ||
		lowering.isLibraryType(from, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
		fromArguments, toArguments := lowering.typeArguments(from), lowering.typeArguments(to)
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if !lowering.sameRecordStorage(fromArguments[index], toArguments[index], walk) {
				return false
			}
		}
		return true
	}
	// A promise holds the value it settles to and nothing else of the program's, so lib's Promise and
	// PromiseLike store alike when their one type argument does. Walking their then members instead
	// meets a fresh instantiation at every level, past typeNesting's bound: Promise<number> seen as
	// PromiseLike<number> stopped at the bound on oracle's async adoption and callback pins (J-vsqgd66).
	if lowering.isLibraryType(from, "Promise", "PromiseLike") && lowering.isLibraryType(to, "Promise", "PromiseLike") {
		fromArguments, toArguments := lowering.typeArguments(from), lowering.typeArguments(to)
		return len(fromArguments) == 1 && len(toArguments) == 1 &&
			lowering.sameRecordStorage(fromArguments[0], toArguments[0], walk)
	}
	// Two instances of one generic type store alike when their arguments do. Walking their members
	// instead expands Promise's then and catch into fresh instantiations at every level, which no
	// visited pair ever repeats: 1.3 million calls, 294,120 deep, for Promise<() => void>. The
	// arguments decide outright, failing closed when they differ, since a pair this walk marked
	// visited would read as alike to any member walk after it.
	if from.ObjectFlags()&to.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		from.Target() != nil &&
		from.Target() == to.Target() {
		fromArguments, toArguments := lowering.checker.GetTypeArguments(from), lowering.checker.GetTypeArguments(to)
		if len(fromArguments) != len(toArguments) {
			return false
		}
		for index := range fromArguments {
			if !lowering.sameRecordStorage(fromArguments[index], toArguments[index], walk) {
				return false
			}
		}
		return true
	}
	for _, property := range lowering.checker.GetPropertiesOfType(to) {
		if own := lowering.checker.GetPropertyOfType(from, property.Name()); own != nil {
			if !lowering.sameRecordStorage(
				lowering.checker.GetTypeOfSymbol(own),
				lowering.checker.GetTypeOfSymbol(property),
				walk,
			) {
				return false
			}
		}
	}
	return true
}

// fixedObjectIntersection reports whether proven is an intersection held as a fixed object: every
// member a plain object shape and every field one it holds, as objectIntersection admits it as
// ir.Object. A Weak's narrowing (Target & WeakBrand) and a primitive brand are held as their target or
// base instead, so neither is one. It's stricter than lowering_view_lazy.go's plainObjectIntersection, which
// asks only that every member be a plain object type and the whole not a Weak's present half: that
// admits an intersection whose field no object holds (a Weak or a function field), which has no
// representation and so is no fixed object to compare storage with.
func (lowering *lowering) fixedObjectIntersection(proven *checker.Type) bool {
	if proven == nil ||
		proven.Flags()&checker.TypeFlagsIntersection == 0 ||
		lowering.weakTarget(proven) != nil ||
		lowering.phantomBase(proven) != nil {
		return false
	}
	held, known, _ := lowering.objectIntersection(proven)
	return known && held == ir.Object
}

// Catch literal reads before method/builtin dispatch can bypass ordinary value lowering.
func (lowering *lowering) recordLiteralRead(node *ast.Node) error {
	// recordReadTarget skips parentheses, so a parenthesized read answers too. The rule walk
	// visits the access inside the parentheses on its own, and judges it there (#grc95d6).
	if node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression {
		return nil
	}
	if !lowering.recordReadTarget(node) || lowering.recordReadDiscarded(node) || lowering.recordReadOwnGuarded(node) {
		return nil
	}
	at := node
	for at.Parent != nil && at.Parent.Kind == ast.KindParenthesizedExpression {
		at = at.Parent
	}
	if parent := at.Parent; parent != nil {
		if parent.Kind == ast.KindDeleteExpression {
			return nil
		}
		if parent.Kind == ast.KindBinaryExpression {
			expression := parent.AsBinaryExpression()
			if expression.Left == at && expression.OperatorToken.Kind == ast.KindEqualsToken {
				return nil
			}
		}
	}
	if parent := at.Parent; parent != nil && parent.Kind == ast.KindBinaryExpression {
		// The scalar comparison owns the read and proves its inherited value unobservable.
		expression := parent.AsBinaryExpression()
		other := expression.Right
		if expression.Right == at {
			other = expression.Left
		}
		subjectType := lowering.checker.GetTypeAtLocation(other)
		if (expression.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken ||
			expression.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken) &&
			subjectType.Flags()&(checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike|
				checker.TypeFlagsBooleanLike) != 0 &&
			!lowering.includesUndefined(subjectType) {
			return nil
		}
	}
	var name string
	if node.Kind == ast.KindPropertyAccessExpression {
		name = node.Name().Text()
	} else {
		key := ast.SkipParentheses(node.AsElementAccessExpression().ArgumentExpression)
		if key.Kind == ast.KindStringLiteral || key.Kind == ast.KindNoSubstitutionTemplateLiteral {
			name = key.Text()
		}
	}
	if recordPrototypeName(name) {
		return &Refused{
			Where: lowering.program.Where(node),
			What:  "record key " + name + " names an Object.prototype member",
			Fix:   "use own keys",
		}
	}
	return nil
}

func init() { refusalRules.register(1100, "recordLiteralRead", (*lowering).recordLiteralRead) }

// optionalChainOperand reports whether node, through any parentheses, is what a ?. reads: the object of
// r["k"]?.name or r["k"]?.[i], or the callee of r["k"]?.(...).
func optionalChainOperand(written *ast.Node) bool {
	node := written
	for node.Parent != nil && node.Parent.Kind == ast.KindParenthesizedExpression {
		node = node.Parent
	}
	parent := node.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindPropertyAccessExpression:
		access := parent.AsPropertyAccessExpression()
		return access.Expression == node && access.QuestionDotToken != nil
	case ast.KindElementAccessExpression:
		access := parent.AsElementAccessExpression()
		return access.Expression == node && access.QuestionDotToken != nil
	case ast.KindCallExpression:
		call := parent.AsCallExpression()
		return call.Expression == node && call.QuestionDotToken != nil
	}
	return false
}
