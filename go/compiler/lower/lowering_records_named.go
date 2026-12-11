package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Dictionary entries have one storage kind. Heterogeneous values use the existing
// counted union boxes. Two-word optional booleans retain their existing boundary.
// A nullable value is kept as representation boxes it: a Union slot keeps null
// (adamic_null) apart from undefined (a null pointer), and the entry keeps presence
// apart from both. Reads off it unbox through recordReadType's checked tag.
func (lowering *lowering) recordStorageType(subjectType *checker.Type) (ir.Type, bool) {
	of, known := lowering.kept(subjectType)
	return of, known && of != 0 && of != ir.Weak && of != ir.MaybeBoolean
}

// The checker resolves literal keys to their named declaration and dynamic keys
// to the index signature. Never interpret a boxed index value as an unboxed field.
func recordTagObservation(node *ast.Node) bool {
	parent := node.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		parent = parent.Parent
	}
	return comparedWithUndefined(node) || parent != nil && parent.Kind == ast.KindTypeOfExpression
}

func (lowering *lowering) recordReadType(
	node *ast.Node,
	read ir.Expression,
	here *checker.Type,
) (ir.Expression, error) {
	if recordTagObservation(node) {
		return read, nil // These operations observe the runtime tag rather than unbox it.
	}
	return lowering.recordReadDeclared(node, read, here)
}

// recordReadDeclared is recordReadType's check of a value read out of a slot boxed as a union, held
// to here, the type the read is declared or narrowed to, whatever observes it. A weak field read of
// a record (weakFieldRead) is held by it too: its result is the field's representation, which a
// typeof or an === undefined then compares, so there's no tag left to observe.
func (lowering *lowering) recordReadDeclared(
	node *ast.Node,
	read ir.Expression,
	here *checker.Type,
) (ir.Expression, error) {
	to, known := lowering.representation(here)
	if !known || read.Type() != ir.Union || to == ir.Union {
		return read, nil
	}
	name := ""
	switch to.Present() {
	case ir.Number:
		name = "number"
	case ir.Boolean:
		name = "boolean"
	case ir.String:
		name = "string"
	case ir.Closure:
		name = "function"
	case ir.Object, ir.Record:
		return lowering.recordReadHeapMember(node, read, here, to)
	case ir.Array:
		return lowering.recordReadSlotView(node, read, here, to)
	default:
		return nil, lowering.notYet(
			node,
			"a dictionary member narrowed to an object kind without a checked runtime tag",
		)
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{read})
	value := builder.read(builder.parameters[0])
	matches := ir.Expression(
		ir.Binary{
			Operator: ir.Equal,
			Left:     ir.TypeOf{Value: value},
			Right:    ir.StringConstant{Index: lowering.constant(name)},
		},
	)
	if lowering.includesUndefined(here) {
		matches = ir.Binary{Operator: ir.Or, Left: matches, Right: ir.IsUndefined{Value: value}}
	}
	// A write through the index signature, by a computed key or through a wider alias, can leave any
	// member of the slot's union under a declared key. The stop names the read and what it found.
	expression := recordReadExpression(node)
	declared := lowering.checker.TypeToString(lowering.checker.GetNonNullableType(here))
	found := ir.Conditional{
		Condition: ir.IsNull{Value: value},
		WhenTrue:  ir.StringConstant{Index: lowering.constant("null")},
		WhenNot:   ir.TypeOf{Value: value},
		Of:        ir.String,
	}
	message := ir.Concat{Parts: []ir.Expression{
		ir.StringConstant{Index: lowering.constant(
			"field read failed: " + expression + " is not a " + declared + "; expected " + declared + ", found ",
		)},
		found,
		ir.StringConstant{Index: lowering.constant(", which a computed-key or index-signature write may have stored")},
	}}
	builder.body = append(builder.body, ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: matches},
		Then:      []ir.Statement{ir.Panic{Message: message}},
	})
	// typeof alone lets a 3 under 1 | 2, or Kind.C under Kind.A | Kind.B. Where the declared type is
	// its literals alone (viewLiterals, the list a checked view holds a field to), a present value must
	// be one of them; beside a member of its own representation (1 | number) the typeof is enough, and
	// viewLiterals gives none. Lower's ruling on #1w8gvx9. A whole numeric enum is no closed list:
	// numeric enums are open (documentation/rulings.md, resolved October 19), so any number is one of its values,
	// and only a strict subset of its members (ModuleKind.ESNext | ModuleKind.CommonJS) is held.
	if allowed := lowering.viewLiterals(
		lowering.checker.GetNonNullableType(here),
	); len(allowed) != 0 && !lowering.tagHoldsAnyNumber(here) {
		present := builder.local("present", to.Present())
		var member ir.Expression
		for _, literal := range allowed {
			equal := ir.Binary{Operator: ir.Equal, Left: builder.read(present), Right: literal}
			if member == nil {
				member = equal
			} else {
				member = ir.Binary{Operator: ir.Or, Left: member, Right: equal}
			}
		}
		shown := builder.read(present)
		switch to.Present() {
		case ir.Number:
			shown = ir.NumberToString{Value: shown}
		case ir.Boolean:
			shown = ir.BooleanToString{Value: shown}
		}
		missed := ir.Concat{Parts: []ir.Expression{
			ir.StringConstant{Index: lowering.constant("field read failed: " +
				expression +
				" is not a " +
				declared +
				"; expected " +
				declared +
				", found " +
				name +
				" ")},
			shown,
			ir.StringConstant{
				Index: lowering.constant(", which a computed-key or index-signature write may have stored"),
			},
		}}
		membership := []ir.Statement{
			ir.Declare{Local: present, Value: ir.Narrow{Value: value, To: to.Present()}},
			ir.If{
				Condition: ir.Unary{Operator: ir.Not, Operand: member},
				Then:      []ir.Statement{ir.Panic{Message: missed}},
			},
		}
		if lowering.includesUndefined(here) {
			membership = []ir.Statement{
				ir.If{Condition: ir.Unary{Operator: ir.Not, Operand: ir.IsUndefined{Value: value}}, Then: membership},
			}
		}
		builder.body = append(builder.body, membership...)
	}
	return builder.finish("record_declared_member", ir.Narrow{Value: value, To: to}), nil
}

// recordReadExpression is the read's source text, as a stop names it.
func recordReadExpression(node *ast.Node) string {
	file := ast.GetSourceFileOfNode(node)
	return file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
}

// recordReadHeapMember is recordReadType's read of a fixed object or a dictionary out of a slot boxed as
// a union. typeof says object for both, and for an array and a Map, so no tag names the member. But every
// value in the slot is one of the slot union's members (the checker's assignability at each write, with
// recordStorageView refusing a fixed object seen as a record and back), so a heap test proves the declared
// member when no other member of the slot's union has its runtime class: a fixed object is a non-null
// object heap that isn't a record, a dictionary one that is (ir.Narrow's checked arms). tsc's
// CompilerOptions reads configFile?: TsConfigSourceFile and paths?: MapLike<string[]> this way, beside
// arrays, scalars and null. Two members of one class, an array's four, a member whose runtime class
// isn't known, or a declared type that admits null (which the checked arm stops on) keep the NotYet.
func (lowering *lowering) recordReadHeapMember(
	node *ast.Node,
	read ir.Expression,
	here *checker.Type,
	to ir.Type,
) (ir.Expression, error) {
	declared := lowering.concrete(lowering.checker.GetNonNullableType(here))
	if lowering.includesNull(here) || !lowering.recordSlotMemberUnique(recordReceiver(node), declared, to) {
		return nil, lowering.notYet(
			node,
			"a dictionary member narrowed to an object kind without a checked runtime tag",
		)
	}
	return lowering.recordCheckedHeapRead(node, read, here, declared, to), nil
}

// recordCheckedHeapRead is the read of a reference member out of a slot boxed as a union, held to its
// runtime class: undefined where the declared type admits it, and otherwise a checked narrow that stops
// on any other class, naming the read. Its caller has proven what the class can't: recordReadHeapMember
// that no other member of the union has it, recordReadSlotView that each element is checked as it's
// handed out.
func (lowering *lowering) recordCheckedHeapRead(
	node *ast.Node,
	read ir.Expression,
	here, declared *checker.Type,
	to ir.Type,
) ir.Expression {
	builder := lowering.libraryArrayBuilder([]ir.Expression{read})
	value := builder.read(builder.parameters[0])
	if lowering.includesUndefined(here) {
		builder.body = append(builder.body, ir.If{
			Condition: ir.IsUndefined{Value: value},
			Then:      []ir.Statement{ir.Return{Value: ir.Undefined{Of: to}}},
		})
	}
	named := lowering.checker.TypeToString(declared)
	// A write through the index signature, by a computed key or through a wider alias, can leave any
	// member of the slot's union under a declared key. The stop names the read and what it found.
	message := "field read failed: " +
		recordReadExpression(node) +
		" is not a " +
		named +
		"; expected " +
		named +
		", found another member of the index signature's union, which a computed-key or index-signature write may have stored"
	return builder.finish("record_declared_member", ir.Narrow{Value: value, To: to, Checked: true, Message: message})
}

// recordSlotArrayStop is an array member's read out of a slot boxed as a union where no element-checked
// view takes it (recordReadSlotView), ruled on #3xq2xzc.
const recordSlotArrayStop = "a dictionary member narrowed to an array without an element-checked view"

// recordReadSlotView is recordReadDeclared's read of an array member out of a slot boxed as a union:
// tsc's CompilerOptions lib, types, typeRoots, rootDirs, moduleSuffixes and customConditions (#y852c3c).
// Arrays of different element types share one heap kind there, and walking the elements proves nothing
// once another alias pushes into the array, so no check made once at the read is sound. The read checks
// only that it's an array, hands the array itself back, identity kept, and registers it as a view origin,
// as a cast does (view): V3's element-checked view (#6wfvfhm) then checks every element as it's handed
// out through any reach of it, never cached (ir.ViewElement), and stops every other road at compile time
// (checkViewArrays): a write, join, slice, sort, a spread. The origin reaches what every record of the
// program holds, one allocation-flow node (recordValuesNode), so the arrays stored into records are
// viewed and the program's other arrays aren't; a record written a value the graph can't place makes
// that node Unknown, and every array read in the program demanded, failing closed.
//
// A member whose element V3 can't contract (a function, a nullable reference, any or unknown), a member
// that admits null (which the checked narrow stops on), and a read the element key's pre-pass doesn't see
// (recordSlotArrayRead: a weak field read's receiver is no record type) keep the stop. paths never
// reaches here: MapLike<string[]> is a dictionary, read by recordReadHeapMember.
func (lowering *lowering) recordReadSlotView(
	node *ast.Node,
	read ir.Expression,
	here *checker.Type,
	to ir.Type,
) (ir.Expression, error) {
	declared := lowering.recordSlotArrayRead(node)
	if declared == nil || lowering.includesNull(here) {
		return nil, lowering.notYet(node, recordSlotArrayStop)
	}
	// The element as the pre-pass keyed it (collectViewedElements), so the contract below is no miss.
	element := lowering.viewArrayElementType(declared)
	if element == nil {
		return nil, lowering.notYet(node, recordSlotArrayStop)
	}
	if held := lowering.concrete(element); held.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 ||
		lowering.mentionsTypeParameter(held, map[*checker.Type]bool{}) {
		return nil, lowering.notYet(node, recordSlotArrayStop)
	}
	// The origin is viewed as ReadonlyArray<E> whatever the member's declared type, mutable in tsc's own.
	// V3 checks an element only through a readonly view (elementContractCheckable), and demands no array
	// read in the whole program unless some array contract is readonly (checkViewArrays' hasArrayView), so
	// a writable contract here would leave every read raw, silently. The reach is readonly in fact: every
	// road that writes through a demanded reach is one checkViewArrays stops (viewArrayRoads admits only
	// handouts and roads that read no element), and the library calls that write their argument
	// (writingLibraryMembers) never lower with an array there: Object.assign takes only a literal's plain
	// object as its target, the descriptor and prototype writers are refused (objectCallArguments), and
	// Reflect's writers aren't lowered. The contract is V3's own, built as a cast to readonly E[] builds
	// it (unionAggregateContract), so it's never a second one.
	id, viewContractError := lowering.viewContract(node, predicateReadonlyArray(lowering.checker, element, true))
	if viewContractError != nil {
		switch viewContractError.(type) {
		case *NotYet, *Refused:
			return nil, lowering.notYet(node, recordSlotArrayStop)
		}
		return nil, viewContractError
	}
	if !elementContractCheckable(lowering.result, id, map[ir.ViewContractId]bool{}) {
		return nil, lowering.notYet(node, recordSlotArrayStop)
	}
	array := lowering.recordCheckedHeapRead(node, read, here, declared, to)
	lowering.result.ViewOrigins = append(lowering.result.ViewOrigins, array)
	return array, nil
}

// recordSlotArrayRead is the array type node, a named read of a record whose values are boxed as a
// union, is declared as, or nil. It's the one test of where recordReadSlotView makes an origin, asked by
// the element key's pre-pass too (collectViewedElements), so every origin's element is one the key saw.
func (lowering *lowering) recordSlotArrayRead(node *ast.Node) *checker.Type {
	unwrapped := ast.SkipParentheses(node)
	var receiver *ast.Node
	name := ""
	switch unwrapped.Kind {
	case ast.KindPropertyAccessExpression:
		receiver, name = unwrapped.AsPropertyAccessExpression().Expression, unwrapped.Name().Text()
	case ast.KindElementAccessExpression:
		receiver = unwrapped.AsElementAccessExpression().Expression
	default:
		return nil
	}
	if !lowering.recordReadTarget(unwrapped) {
		return nil
	}
	// The slot recordAccess reads: the record's own, or a union of like records'.
	receiverType := lowering.checker.GetTypeAtLocation(receiver)
	element := lowering.recordElement(receiverType)
	if element == nil {
		element = lowering.recordUnionElement(receiverType, name)
	}
	if element == nil {
		return nil
	}
	if of, known := lowering.recordStorageType(element); !known || of != ir.Union {
		return nil
	}
	declared := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(unwrapped)))
	if !lowering.isArrayType(declared) {
		return nil
	}
	return declared
}

// recordSlotHeapClasses is each representation recordSlotMemberUnique tells apart at runtime: a scalar by
// its box, a string, an array, a Map and a closure by their heap kinds, and a fixed object from a
// dictionary by its shape.
var recordSlotHeapClasses = map[ir.Type]bool{
	ir.Number:  true,
	ir.Boolean: true,
	ir.String:  true,
	ir.Array:   true,
	ir.Map:     true,
	ir.Closure: true,
	ir.Object:  true,
	ir.Record:  true,
}

// recordSlotMemberUnique is whether declared is the only member of receiver's index signature value
// union whose runtime class is to's, nullish members aside. Every member's representation must be one
// whose heap kind is its own: a Union (unknown, object, {}) could be anything, a Closure from the
// library's Function could be a class constructor, an object kind with an index signature may be
// enumeration storage, and the rest (a Promise, a typed array, a Weak) aren't vouched for here.
func (lowering *lowering) recordSlotMemberUnique(receiver *ast.Node, declared *checker.Type, to ir.Type) bool {
	infos := lowering.checker.GetIndexInfosOfType(lowering.concrete(lowering.checker.GetTypeAtLocation(receiver)))
	if len(infos) != 1 || infos[0].KeyType().Flags() != checker.TypeFlagsString {
		return false
	}
	if to == ir.Object && len(lowering.checker.GetIndexInfosOfType(declared)) != 0 {
		return false
	}
	var unique *checker.Type
	for _, member := range lowering.definedMembers(lowering.concrete(infos[0].ValueType())) {
		if member.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined|checker.TypeFlagsVoid) != 0 {
			continue
		}
		of, known := lowering.representation(member)
		if !known || !recordSlotHeapClasses[of] {
			return false
		}
		if of == ir.Object && len(lowering.checker.GetIndexInfosOfType(member)) != 0 ||
			of == ir.Closure && len(lowering.checker.GetSignaturesOfType(member, checker.SignatureKindCall)) == 0 {
			return false
		}
		if of != to {
			continue
		}
		if unique != nil {
			return false
		}
		unique = member
	}
	return unique != nil && (unique == declared || lowering.checker.IsTypeAssignableTo(unique, declared) &&
		lowering.checker.IsTypeAssignableTo(declared, unique) &&
		lowering.sameRecordStorage(unique, declared, newRecordStorageWalk()) &&
		lowering.sameRecordStorage(declared, unique, newRecordStorageWalk()))
}

// An unrestricted key can hit a narrower named slot. Preserve that slot's
// contract instead of trusting the checker's permissive index assignment.
func (lowering *lowering) recordNamedWrite(access, value *ast.Node) error {
	unwrapped := ast.SkipParentheses(access)
	if unwrapped.Kind != ast.KindElementAccessExpression {
		return nil
	}
	expression := unwrapped.AsElementAccessExpression()
	key := ast.SkipParentheses(expression.ArgumentExpression)
	if key.Kind == ast.KindStringLiteral ||
		key.Kind == ast.KindNoSubstitutionTemplateLiteral ||
		key.Kind == ast.KindNumericLiteral {
		return nil // The checker already applies the named property's write type.
	}
	return lowering.namedWriteStop(unwrapped, lowering.checker.GetTypeAtLocation(expression.Expression), value, nil)
}

// readGuardedInUnionSlot is each representation whose declared read from a slot boxed as a union is
// proven to stop on a lie, each by a pin in TestNamedRecordWritesAreJudgedAsTheirDirectTwins. A number,
// string or boolean is read through recordReadType's exact tag check, which stops loudly
// (records_union_lying.ts is Adamic's .ts witness). A plain object or a dictionary that's the one
// member of its heap class in the slot's union is read through a checked heap narrow
// (recordReadHeapMember), which stops on the other class; beside another of its class it has no
// checked tag, and neither has a Map, so their read is not yet: Language's b8 and p8, and r8, the
// MapLike that records_union_options.ts, tsc's commandLineParser shape, declares. An array is read as a
// checked view's origin (recordReadSlotView), so a lie under it stops at the first element read that
// hands it out, or the read is not yet where V3 can't check its element: Language's a8. A function's tag
// says only "function", so it's judged (b10), as is any representation not here.
var readGuardedInUnionSlot = map[ir.Type]bool{
	ir.Number:  true,
	ir.String:  true,
	ir.Boolean: true,
	ir.Object:  true,
	ir.Array:   true,
	ir.Map:     true,
	ir.Record:  true,
}

// recordComputedEntry is recordNamedWrite for a record literal's entry under a computed name, which is
// written as the literal is made: { names: new Point(), [key]: new Other() } put an Other under names
// when key was "names", and native ran Point's describe on it, as w8's assignment did. The entry is
// judged against the named properties of the literal's own type and of the type it's written into.
// A name strings joined by + make (constantStringKey) is judged as that name alone, so tsc's
// ["" + "constructor"] beside the keywords it declares (01_scanner_keywords.a) names none of them.
// A method or an accessor under such a name stores a function under it unjudged, so it's not yet
// unless its folded name names no declared property.
//
// In a slot boxed as a union (of), a declared property whose read is proven to stop on a lie there is
// left to its read (readGuardedInUnionSlot). Every other one is judged, an unknown representation
// included: a function's tag says only "function", so a () => void under names: () => unknown was
// read as unknown.
func (lowering *lowering) recordComputedEntry(literal, entry *ast.Node, of ir.Type) error {
	key := ast.SkipParentheses(entry.Name().AsComputedPropertyName().Expression)
	if key.Kind == ast.KindStringLiteral ||
		key.Kind == ast.KindNoSubstitutionTemplateLiteral ||
		key.Kind == ast.KindNumericLiteral {
		return nil
	}
	var folded map[string]bool
	if name, known := constantStringKey(key); known {
		folded = map[string]bool{name: true}
	}
	receivers := []*checker.Type{lowering.checker.GetTypeAtLocation(literal)}
	if contextual := lowering.slotType(literal); contextual != nil {
		receivers = append(receivers, lowering.checker.GetNonNullableType(contextual))
	}
	for _, receiver := range receivers {
		names := map[string]bool{}
		for _, property := range lowering.checker.GetPropertiesOfType(receiver) {
			if folded != nil && !folded[property.Name()] {
				continue
			}
			if of == ir.Union {
				if stored, known := lowering.representation(
					lowering.checker.GetNonMissingTypeOfSymbol(property),
				); known && readGuardedInUnionSlot[stored.Present()] {
					continue
				}
			}
			names[property.Name()] = true
		}
		if len(names) == 0 {
			continue
		}
		if entry.Kind != ast.KindPropertyAssignment {
			return lowering.notYet(
				entry.Name(),
				"a computed method or accessor in a record literal whose name a named property may take",
			)
		}
		if namedWriteStopError := lowering.namedWriteStop(
			entry.Name(),
			receiver,
			entry.AsPropertyAssignment().Initializer,
			names,
		); namedWriteStopError != nil {
			return namedWriteStopError
		}
	}
	return nil
}

// namedWriteStop stops a value written under a name the key can't promise into receiver, through its
// index signature, at the first named property of receiver (of those names holds, when it's given) it
// doesn't fit, or returns nil. The value lands under that name, so it's judged as written into that
// property: the whole refusal registry runs over it with the property's type as its slot (refuseInSlot,
// #b6m00y7), and it stops as the direct write to the property would. A second list of slot rules here
// failed open on the rules it didn't name: nominal ancestry let an Other into names: Point, whose method
// native then ran on it (Language's w8), and void widening let a () => void into names: () => unknown
// (w10). Lowering's own slot checks at the value run against the property too (valueSlotStops), since
// the value is lowered against the index type. What stays here is what no rule at the direct write
// judges, since a direct write can't do it:
// a readonly property written through the index, a value tsc's own relation doesn't take (the registry
// presumes the site passed it), and a value the record's one storage can't hold as that property does.
func (lowering *lowering) namedWriteStop(
	where *ast.Node,
	receiver *checker.Type,
	value *ast.Node,
	names map[string]bool,
) error {
	from := lowering.checker.GetTypeAtLocation(value)
	for _, property := range lowering.checker.GetPropertiesOfType(receiver) {
		if names != nil && !names[property.Name()] {
			continue
		}
		to := lowering.checker.GetNonMissingTypeOfSymbol(property)
		if walk := newRecordStorageWalk(); lowering.checker.IsReadonlySymbol(property) ||
			!lowering.checker.IsTypeAssignableTo(from, to) ||
			!lowering.sameRecordStorage(from, to, walk) {
			if walk.bounded {
				return lowering.recordStorageBounded(where, from, to)
			}
			return lowering.notYet(where, "an unrestricted dictionary write that can violate named property "+
				property.Name()+
				"; use a literal key or a value accepted by every named property")
		}
		if refuseInSlotError := lowering.refuseInSlot(value, to); refuseInSlotError != nil {
			return refuseInSlotError
		}
		// Lowering judges the value against the index type it's stored as, so its own slot checks (a
		// host object's view, a weak or strong keep, a tuple seen as an array) are run here against the
		// declared property too (Lower's probe: a host object under names: View, its index Clock). A value
		// whose representation isn't known is judged as a reference, so this never leans on its own
		// lowering stopping it later (Lower's should on fffa97b5).
		held, known := lowering.representation(from)
		if valueSlotStopsError := lowering.valueSlotStops(
			value,
			to,
			!known || held.IsReference(),
		); valueSlotStopsError != nil {
			return valueSlotStopsError
		}
	}
	return nil
}

// Erasing or widening a named contract would allow another alias to write through
// the index signature. Storage identity alone is not a proof of that relation.
func (lowering *lowering) sameRecordNamedContracts(
	from, to, inside, viewed *checker.Type,
	walk *recordStorageWalk,
) bool {
	for index, pair := range [][3]*checker.Type{{from, to, viewed}, {to, from, inside}} {
		if len(lowering.checker.GetIndexInfosOfType(pair[0])) == 0 {
			continue // Finite partial records retain their existing element invariance rule.
		}
		for _, property := range lowering.checker.GetPropertiesOfType(pair[0]) {
			other := lowering.checker.GetPropertyOfType(pair[1], property.Name())
			propertyType := lowering.checker.GetNonMissingTypeOfSymbol(property)
			if other == nil {
				// A .ts view may drop the source's own contract (droppedContractRead), or add one the record's
				// values don't promise (addedContractRead), each where every named read holds it.
				if (lowering.checker.IsReadonlySymbol(property) ||
					!lowering.checker.IsTypeAssignableTo(pair[2], propertyType)) &&
					!(index == 0 && lowering.droppedContractRead(propertyType, inside, viewed)) &&
					!(index == 1 && lowering.addedContractRead(property, propertyType, inside, viewed)) {
					return false
				}
				continue
			}
			otherType := lowering.checker.GetNonMissingTypeOfSymbol(other)
			if lowering.checker.IsReadonlySymbol(property) != lowering.checker.IsReadonlySymbol(other) ||
				!lowering.checker.IsTypeAssignableTo(propertyType, otherType) ||
				!lowering.checker.IsTypeAssignableTo(otherType, propertyType) ||
				!lowering.sameRecordStorage(propertyType, otherType, walk) ||
				lowering.widened(propertyType, otherType, map[[2]*checker.Type]bool{}) != nil ||
				lowering.widened(otherType, propertyType, map[[2]*checker.Type]bool{}) != nil {
				return false
			}
		}
	}
	return true
}

// droppedContractChecked is each representation droppedContractRead drops, and addedContractRead adds, a
// property of, whose read from a slot boxed as a union recordReadDeclared holds to the declared type: a
// scalar by its exact tag, and by its value where the declared type is literals (a number, string or
// boolean, their literal unions and numeric enums), and an array as recordReadSlotView's view origin, which
// checks every element it hands out and stops each other road at compile time (tsc's lib, types, typeRoots
// and the other string[] options, #6c4swvt), and a dictionary or a fixed object by recordReadHeapMember's
// checked narrow (tsc's paths and configFile). All three of droppedContractRead, addedContractRead and
// the optional-widening rule's recordAddedNameChecked rest on its premise: every named read out of a slot
// boxed as a union is checked by the declared type, whatever wrote the slot and through whatever view.
var droppedContractChecked = map[ir.Type]bool{
	ir.Number:  true,
	ir.String:  true,
	ir.Boolean: true,
	ir.Array:   true,
	ir.Record:  true,
	ir.Object:  true,
}

// droppedContractRead is whether a .ts view (droppedContractsRead, set by recordStorageView) may drop
// a named property of type `subjectType`, declared by the record seen, whose index signature holds held, through a
// record whose index signature holds seen: tsc's CompilerOptions and WatchOptions seen as OptionsBase
// (commandLineParser.ts's serializeOptionBaseObject and handleOptionConfigDirTemplateSubstitution), and
// CompilerOptions seen as MapLike (builder.ts's getOwnKeys). No copy is made, so the object keeps its
// identity. What the view writes under the name through its index signature is any value of seen, and
// isn't stopped at the write: the reads hold the contract, as recordComputedEntry leaves a computed
// entry to them, on Language's three conditions (#6c4swvt, 2026-11-06 03:08Z):
//   - (a) Both index value types keep one representation, so a read through either reads the slot as it
//     is stored, and keep everything inside them alike (sameKeeping).
//   - (b) The property is one of its own index signature's values, so its value is stored at the index's
//     representation and a read through the index reads its bytes.
//   - (c) Every named read of the record's value is checked at run time by its declared type, whatever
//     the receiver it's read through: the slot is boxed as a union, so each read goes through
//     recordReadType, and the property is one whose read that check holds (droppedContractChecked): a
//     scalar it proves by its exact tag or value, or an array, which recordReadSlotView reads as an
//     element-checked view origin (#y852c3c), each element checked as it's handed out and every write
//     road stopped at compile time, or stops not yet at the read where V3 can't contract its element;
//     or a dictionary or a fixed object, which recordReadHeapMember narrows, checked, to the slot
//     union's only member of its runtime class, or stops not yet at the read where another member
//     shares it. What a dictionary holds is held as any dictionary's is, by the slot's own relation:
//     tsc admits under the slot only the member's own type, and adamic/invariant-mutable keeps its
//     arrays from widening. A function's tag says only "function", and a union is read unchecked, and a
//     Map has no checked narrow. Language's 08:38Z must, an honest MapLike written through the view
//     read natively as another member, was the literal built fixed: recordUnionDictionaryMember builds
//     it as the slot's dictionary.
//
// The flag is cleared while a function's parameters are walked (parameterStorage): a parameter is
// handed the other side's value, so the view there runs against the flow and would add the contract
// it seems to drop, Language's 08:38Z should.
//
// A readonly property is dropped on the same conditions: the view may write under its name, and the
// read holds what it finds there as it does any other write through an index signature. The other way,
// a record seen as one declaring a property its own values don't promise, is addedContractRead's.
func (lowering *lowering) droppedContractRead(subjectType, held, seen *checker.Type) bool {
	if !lowering.droppedContractsRead {
		return false
	}
	of, known := lowering.recordStorageType(held)
	viewedOf, viewedKnown := lowering.recordStorageType(seen)
	if !known || !viewedKnown || of != viewedOf || !lowering.sameKeeping(held, seen, map[[2]*checker.Type]bool{}) {
		return false
	}
	if !lowering.checker.IsTypeAssignableTo(subjectType, held) {
		return false
	}
	stored, known := lowering.representation(subjectType)
	return of == ir.Union && known && droppedContractChecked[stored.Present()]
}

// parameterStorage is check run with droppedContractsRead cleared, then restored: a function's
// parameter is handed the other side's value, so no named contract is dropped through it, in either
// direction.
func (lowering *lowering) parameterStorage(check func() bool) bool {
	dropping := lowering.droppedContractsRead
	lowering.droppedContractsRead = false
	defer func() { lowering.droppedContractsRead = dropping }()
	return check()
}

// addedContractRead is whether a .ts view may add a named property, a property of type `subjectType` that the view
// declares and the record seen doesn't, whose index signature holds held, through a view whose index
// signature holds seen: the other way of droppedContractRead, tsc's Record<string, CompilerOptionsValue>
// seen as CompilerOptions (commandLineParser.ts:2712), a MapLike seen as WatchOptions (3100), and a field
// held as OptionsBase seen as CompilerOptions (2129) (#6c4swvt). No copy is made, so the object keeps its
// identity, and what the record holds under the name is whatever its index signature took. It rests on
// droppedContractChecked's premise: the view's named read of the property is checked at run time by its
// declared type, so a value the record holds there of another type stops at that read, naming it. The
// conditions are droppedContractRead's, from the view's side:
//   - both index value types keep one representation, a union, and keep everything inside them alike;
//   - the property is one of the view's own index signature's values, so it's stored at the index's
//     representation and a read through the view's index reads its bytes;
//   - its representation is one whose read droppedContractChecked holds;
//   - and it's readonly, or it's one of the record's own index signature's values too, so a value the view
//     writes under its name is one the record's index reads honestly. That's also what the invariance rule
//     asks of the view's index as a whole, but this rule doesn't lean on another one firing at every site.
//
// The optional-widening rule judges the same view after this one (an optional property absent from a
// structural source can hide fields), and keeps its stop.
func (lowering *lowering) addedContractRead(property *ast.Symbol, subjectType, held, seen *checker.Type) bool {
	if !lowering.droppedContractsRead {
		return false
	}
	of, known := lowering.recordStorageType(held)
	viewedOf, viewedKnown := lowering.recordStorageType(seen)
	if !known ||
		!viewedKnown ||
		of != ir.Union ||
		viewedOf != ir.Union ||
		!lowering.sameKeeping(held, seen, map[[2]*checker.Type]bool{}) {
		return false
	}
	if !lowering.checker.IsTypeAssignableTo(subjectType, seen) {
		return false
	}
	if !lowering.checker.IsReadonlySymbol(property) && !lowering.checker.IsTypeAssignableTo(subjectType, held) {
		return false
	}
	stored, known := lowering.representation(subjectType)
	return known && droppedContractChecked[stored.Present()]
}
