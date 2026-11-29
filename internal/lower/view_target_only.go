package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// A checked view's target-only field is one its target declares and its source doesn't: an optional field of a
// sideways view's target (sidewaysView, cast_sideways_view.go), which tsc's createDiagnosticMessageChainFromDiagnostic
// reads as `(diagnostic as DiagnosticMessageChain).next` (utilities.ts:2485). Adamic's head A on #b5w3ycg N4 admits
// such a view on one condition: every target-only field is read by name and checked against its declared type, never
// located by layout. A truly absent field reads undefined, and a present one of another type stops at the read. That
// reads what Node reads only where no value the source can hold answers the name from its prototype, a method's or an
// accessor's, which a read of the value's own slot doesn't see; targetOnlyGate asks that of every type the program
// forms.
//
// The premise every rule here leans on: a value reaches the source type only through roads Adamic checks, and the roads
// that forge a prototype are refused. Re-read at 89903efc: Object.setPrototypeOf, Object.create and
// Object.getPrototypeOf are Refused at library_object.go:34, and on a record at records.go:543, which leaves them to
// that refusal; a __proto__ key in an object literal is Refused at object.go:105; Reflect.setPrototypeOf has no lowered
// binding and stops at namespaces.go:135's NotYet, and host_binding_absent_members.go:230 stops it beside a host
// binding. A class instance's prototype is the one its class declares, which the gate's world holds.

// targetOnlyGate is "" where a view's target-only field name, over values of type source, is one the read by name
// answers as Node does, and otherwise the words of why not, which a stop appends after the field's name. field is the
// view's declared type for the field when its read hands back a mutable array (admitTargetOnlyArrays), nil for head
// A's gate alone. It's cached per source, name and field on the lowering, since tsc asks it of one source many times.
//
// Head A's gate (Adamic): name is no member of Object.prototype (objectPrototypeName), no primitive can be seen as the
// source (a string's or a number's prototype answers by name too), and no type the program forms that's assignable to
// the source declares or inherits the name other than as an own data field: a method, an accessor, a property of a
// function's type (a mapped type over a method keeps the method's type and loses its flag), or a declaration of the
// library's, the prelude's or Node's (an iterator's next, Map's or an array's methods).
//
// With field, Adamic's ruling on #d0p628g: every such type holds the name at exactly the view's type, so every alias of
// a handed-back array holds it at the view's own type, and a write through it is a write of the one element type every
// reader expects. Language's two musts on the gate (binding): the world is every type the checker forms at any node,
// inferred literal types, spread types, mapped instantiations and return types included, never a walk of declarations
// (targetOnlyTypes); and the same type is checker identity, where any, unknown or a type parameter on either side
// refuses (targetOnlyOpaque), so any[] is never Chain[]. Undefined is taken out of both sides first, since an optional
// field's declared type holds it and a required one's doesn't.
func (l *lowering) targetOnlyGate(source *checker.Type, name string, field *checker.Type) string {
	key := strconv.Itoa(int(source.Id())) + ":" + name
	if field != nil {
		key += ":" + strconv.Itoa(int(field.Id()))
	}
	if words, judged := l.targetOnlyGates[key]; judged {
		return words
	}
	words := l.judgeTargetOnlyName(source, name, field)
	if l.targetOnlyGates == nil {
		l.targetOnlyGates = map[string]string{}
	}
	l.targetOnlyGates[key] = words
	return words
}

// judgeTargetOnlyName is targetOnlyGate's judgment, uncached.
func (l *lowering) judgeTargetOnlyName(source *checker.Type, name string, field *checker.Type) string {
	if l.objectPrototypeName(name) {
		return "which names a member of Object.prototype, so every object answers it from its prototype"
	}
	for _, primitive := range []*checker.Type{l.checker.GetStringType(), l.checker.GetNumberType(), l.checker.GetBooleanType(), l.checker.GetBigIntType(), l.checker.GetESSymbolType()} {
		if l.checker.IsTypeAssignableTo(primitive, source) {
			return "over " + l.checker.TypeToString(source) + ", which a " + l.checker.TypeToString(primitive) + " can be seen as, whose prototype answers names a read of its own slots doesn't see"
		}
	}
	if field != nil && l.targetOnlyOpaque(l.withoutUndefined(field), map[*checker.Type]bool{}) {
		return "whose type " + l.checker.TypeToString(field) + " holds any, unknown or a type parameter, which no identity can compare"
	}
	for _, held := range l.targetOnlyTypes() {
		if words := l.targetOnlyHolder(held, source, name, field); words != "" {
			return words
		}
	}
	// Every instantiation lowering made is asked too, Box<Node> inside Maker<Node> included, which no node may name.
	for _, held := range l.instantiated {
		if words := l.targetOnlyHolder(held, source, name, field); words != "" {
			return words
		}
	}
	return ""
}

// targetOnlyHolder is the words of why held, one type of the gate's world, keeps name out of source's view, or "".
// The property is asked first, since it's the cheap question and most types don't hold the name.
func (l *lowering) targetOnlyHolder(held, source *checker.Type, name string, field *checker.Type) string {
	property := l.checker.GetPropertyOfType(held, name)
	if property == nil || !l.checker.IsTypeAssignableTo(held, source) {
		return ""
	}
	holder := l.checker.TypeToString(held)
	const notData = ast.SymbolFlagsMethod | ast.SymbolFlagsGetAccessor | ast.SymbolFlagsSetAccessor
	symbols := append([]*ast.Symbol{property}, l.checker.GetRootSymbols(property)...)
	for _, symbol := range symbols {
		if symbol.Flags&notData != 0 || accessorSymbol(symbol) {
			return "since " + holder + ", which can be seen as " + l.checker.TypeToString(source) + ", declares or inherits " + name + " as a method or an accessor, which its prototype answers"
		}
		for _, declaration := range symbol.Declarations {
			if file := ast.GetSourceFileOfNode(declaration); load.IsLibrary(file) || load.IsPrelude(file) || load.IsNodeLibrary(file) {
				return "since " + holder + ", which can be seen as " + l.checker.TypeToString(source) + ", holds " + name + " as the library declares it"
			}
		}
	}
	declared := l.checker.GetTypeOfSymbol(property)
	present := l.checker.GetNonNullableType(declared)
	if len(l.checker.GetSignaturesOfType(present, checker.SignatureKindCall)) != 0 || len(l.checker.GetSignaturesOfType(present, checker.SignatureKindConstruct)) != 0 {
		return "since " + holder + ", which can be seen as " + l.checker.TypeToString(source) + ", holds " + name + " as a function, which may be a method its prototype answers"
	}
	if field == nil {
		return ""
	}
	if l.targetOnlyOpaque(l.withoutUndefined(declared), map[*checker.Type]bool{}) || !checker.Checker_isTypeIdenticalTo(l.checker, l.withoutUndefined(declared), l.withoutUndefined(field)) {
		return "since " + holder + ", which can be seen as " + l.checker.TypeToString(source) + ", holds " + name + " as " + l.checker.TypeToString(declared) + ", not as the view's own " + l.checker.TypeToString(field)
	}
	return ""
}

// targetOnlyOpaque is whether proven is or holds any, unknown or a type parameter, in a union's or an intersection's
// member, a reference's type argument or an object's property: a type identity can't vouch for, since any is identical
// to any whatever either holds.
func (l *lowering) targetOnlyOpaque(proven *checker.Type, seen map[*checker.Type]bool) bool {
	if proven == nil || seen[proven] {
		return false
	}
	seen[proven] = true
	if proven.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter) != 0 {
		return true
	}
	if proven.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
		for _, member := range proven.Types() {
			if l.targetOnlyOpaque(member, seen) {
				return true
			}
		}
		return false
	}
	if proven.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 {
		for _, argument := range l.checker.GetTypeArguments(proven) {
			if l.targetOnlyOpaque(argument, seen) {
				return true
			}
		}
	}
	if l.isArrayType(proven) || checker.IsTupleType(proven) {
		return false
	}
	for _, property := range l.checker.GetPropertiesOfType(proven) {
		if l.targetOnlyOpaque(l.checker.GetTypeOfSymbol(property), seen) {
			return true
		}
	}
	return false
}

// targetOnlyTypes is the gate's world, found once: the checker's type at every expression, type node and declaration of
// every source file the program holds, the library's, the prelude's and every declaration file's included, each union taken apart into its members
// and each intersection kept whole beside its members, keeping the object types and the intersections. A type at a
// node is what a value can be made at or seen as there: an object literal's own inferred type (Language's g01), a
// spread's, a call's result, a mapped instantiation a type node names, a class's declared instance type at its
// declaration. A type nothing names at any node is an instantiation lowering made, which judgeTargetOnlyName asks
// beside these.
//
// The walk asks the checker about each such node, which at tsc's size, its own files and the library's, is some millions
// of lookups, most of them cached by the checker already, once per lowering and only when some view has a target-only
// field left to judge (Adamic's ask: say so, never narrow the world).
func (l *lowering) targetOnlyTypes() []*checker.Type {
	if l.targetOnlyWorld != nil {
		return l.targetOnlyWorld
	}
	world := []*checker.Type{}
	seen := map[*checker.Type]bool{}
	var hold func(*checker.Type)
	hold = func(proven *checker.Type) {
		if proven == nil || seen[proven] {
			return
		}
		seen[proven] = true
		if proven.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
			for _, member := range proven.Types() {
				hold(member)
			}
		}
		if proven.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) != 0 {
			world = append(world, proven)
		}
	}
	// Every expression, type node and declaration is asked, Language's "any expression or declaration"; a token, a
	// modifier or a name that is neither a declaration's nor an expression carries no type of its own (cycleDiscovery
	// skips such names too).
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsExpressionNode(node) || ast.IsTypeNode(node) || ast.IsDeclaration(node) {
			hold(l.checker.GetTypeAtLocation(node))
		}
		node.ForEachChild(visit)
		return false
	}
	for _, file := range l.program.CompilerProgram().GetSourceFiles() {
		file.AsNode().ForEachChild(visit)
	}
	l.targetOnlyWorld = world
	return world
}

// targetOnlyEdge is one way into a view contract: from holder's field of that name, or, where field is "", any other
// way (a union's member, an array's element, a tuple's position, a map's key or payload, a signature's part).
type targetOnlyEdge struct {
	holder   ir.ViewContractID
	field    string
	optional bool
}

// targetOnlyRead is a checked read or an element check that names a view contract directly: the field a read reads and
// its receiver's contract, both empty for an element check.
type targetOnlyRead struct {
	field    string
	receiver ir.ViewContractID
}

// admitTargetOnlyArrays lets a target-only field's contract be supported though its array is mutable, under Adamic's
// ruling on #d0p628g, and leaves every other mutable array as view_unions_dispatch.go marks it, "mutable array", whose
// demanded read stops (TestViewMutableArrayFieldNotYet). It runs once lowering has made every view, before
// checkViewArrays reads the contracts. Contracts are shared by type, by every view and every read whose type is theirs,
// so the question is the whole program's, and each part of it fails closed.
//
// A candidate is a union contract of one mutable array A and undefined, an optional field's, reached only as field f of
// object contracts H, each of whose ways in is one of these:
//   - a view whose target is H's type, over a source that holds no f (a target-only field), where the gate holds for
//     the source at f's type (targetOnlyGate): every value the source can hold that has an f has it at exactly the
//     view's type;
//   - A's own element, where the gate holds for H's type at f's type: a Chain inside a handed-back Chain[] is a value
//     of Chain, whose next every type assignable to Chain holds at Chain[], so a read of its next hands back an array
//     every alias holds at the view's type too.
//
// Any other way into H, U or A (a field of another object, a union's member, another array's element, a checked read
// or element check that names A or U where it isn't f on H, a view with no source) keeps the stop. Admitted, U and A
// are supported, and A is marked ArrayTargetOnly, so its elements are checked at each read as a readonly array's are
// (elementContractCheckable, checkViewArrays' hasArrayView) and a push through the field read itself is admitted. A
// present value that isn't an array stops at the field read, by U's membership. Where the gate is all that keeps a
// candidate out, its words are kept (targetOnlyArrayRefusals) for the read's stop.
//
// The mutant this guards: admitting every candidate, so U is supported wherever a view reads it, turns
// TestViewMutableArrayFieldNotYet red, since its Holder's items is a mutable array whose source doesn't hold it at
// Node[].
func (l *lowering) admitTargetOnlyArrays() {
	program := l.result
	if len(program.ViewContracts) == 0 || len(l.viewSources) == 0 {
		return
	}
	into := map[ir.ViewContractID][]targetOnlyEdge{}
	for index, contract := range program.ViewContracts {
		holder := ir.ViewContractID(index + 1)
		other := func(id ir.ViewContractID) {
			if id != 0 {
				into[id] = append(into[id], targetOnlyEdge{holder: holder})
			}
		}
		for _, field := range contract.Fields {
			if field.Contract != 0 {
				into[field.Contract] = append(into[field.Contract], targetOnlyEdge{holder: holder, field: field.Name, optional: field.Optional})
			}
		}
		for _, member := range contract.Members {
			other(member)
		}
		for _, id := range append(append(append([]ir.ViewContractID{}, contract.Tuple...), contract.Parameters...), contract.Element, contract.Key, contract.Payload, contract.ObjectPresent, contract.TupleRest, contract.Result) {
			other(id)
		}
	}
	roots := map[ir.ViewContractID][]viewSource{}
	for _, view := range l.viewSources {
		if view.target == nil {
			continue
		}
		if id := program.ViewContractTypes[int(view.target.Id())]; id != 0 {
			roots[id] = append(roots[id], view)
		}
	}
	// Every checked read and element check that names a contract directly, found once.
	named := map[ir.ViewContractID][]targetOnlyRead{}
	inspect := func(node any) bool {
		switch value := node.(type) {
		case ir.Property:
			if value.ViewTypeID != 0 && viewReadOf(program, value) == viewReadChecks {
				if id := program.ViewContractTypes[value.ViewTypeID]; id != 0 {
					named[id] = append(named[id], targetOnlyRead{field: value.Name, receiver: program.ViewContractTypes[value.ViewReceiverTypeID]})
				}
			}
		case ir.ViewElement:
			named[value.Contract] = append(named[value.Contract], targetOnlyRead{})
		case ir.ArrayVisit:
			if value.ElementCheck != nil {
				named[value.ElementCheck.Contract] = append(named[value.ElementCheck.Contract], targetOnlyRead{})
			}
		case ir.ArrayMap:
			if value.ElementCheck != nil {
				named[value.ElementCheck.Contract] = append(named[value.ElementCheck.Contract], targetOnlyRead{})
			}
		case ir.ArrayReduce:
			if value.ElementCheck != nil {
				named[value.ElementCheck.Contract] = append(named[value.ElementCheck.Contract], targetOnlyRead{})
			}
		case ir.ForOf:
			if value.ElementCheck != nil {
				named[value.ElementCheck.Contract] = append(named[value.ElementCheck.Contract], targetOnlyRead{})
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	for index := range program.ViewContracts {
		union := ir.ViewContractID(index + 1)
		array := l.targetOnlyArrayCandidate(union)
		if array == 0 {
			continue
		}
		admitted, refusal := l.targetOnlyArrayAdmitted(union, array, into, roots, named)
		if !admitted {
			if refusal != "" {
				if l.targetOnlyArrayRefusals == nil {
					l.targetOnlyArrayRefusals = map[ir.ViewContractID]string{}
				}
				l.targetOnlyArrayRefusals[union] = refusal
			}
			continue
		}
		program.ViewContracts[union-1].Unsupported = ""
		program.ViewContracts[array-1].Unsupported = ""
		program.ViewContracts[array-1].ArrayTargetOnly = true
	}
}

// targetOnlyArrayCandidate is the mutable array contract of union when union is the contract of a mutable array and
// undefined, which an optional field of an array type is, and 0 otherwise: union is a union contract marked "mutable
// array" that holds no null and isn't held as an object (an untagged object union's read is another road), and its
// members are one mutable array, unsupported for its mutability alone, and undefined.
func (l *lowering) targetOnlyArrayCandidate(union ir.ViewContractID) ir.ViewContractID {
	program := l.result
	contract := program.ViewContracts[union-1]
	if contract.Kind != ir.ViewUnion || contract.Unsupported != "mutable array" || contract.Null || contract.Of == ir.Object || !contract.Undefined {
		return 0
	}
	array := ir.ViewContractID(0)
	for _, member := range contract.Members {
		child := program.ViewContracts[member-1]
		switch {
		case child.Kind == ir.ViewUndefined:
		case child.Kind == ir.ViewArray && !child.ArrayReadonly && child.Unsupported == "mutable array" && array == 0 && child.Element != 0:
			array = member
		default:
			return 0
		}
	}
	return array
}

// targetOnlyArrayAdmitted is admitTargetOnlyArrays' judgment of one candidate, union and its array: whether every way
// in is one it admits, and, where only the gate refused, the gate's words.
func (l *lowering) targetOnlyArrayAdmitted(union, array ir.ViewContractID, into map[ir.ViewContractID][]targetOnlyEdge, roots map[ir.ViewContractID][]viewSource, named map[ir.ViewContractID][]targetOnlyRead) (bool, string) {
	program := l.result
	for _, edge := range into[array] {
		if edge.holder != union {
			return false, ""
		}
	}
	if len(named[array]) != 0 || len(into[union]) == 0 {
		return false, ""
	}
	holders := map[ir.ViewContractID]string{}
	for _, edge := range into[union] {
		if edge.field == "" || !edge.optional || program.ViewContracts[edge.holder-1].Kind != ir.ViewObject {
			return false, ""
		}
		if previous, held := holders[edge.holder]; held && previous != edge.field {
			return false, ""
		}
		holders[edge.holder] = edge.field
	}
	for _, read := range named[union] {
		if field, held := holders[read.receiver]; !held || field != read.field {
			return false, ""
		}
	}
	element := program.ViewContracts[array-1].Element
	for holder, field := range holders {
		// The one way into H that isn't a view of it is A's own element.
		for _, edge := range into[holder] {
			if edge.holder != array || edge.field != "" || holder != element {
				return false, ""
			}
		}
		// The views of H first, so a stop names the source the program cast from.
		for _, view := range roots[holder] {
			if view.source == nil {
				return false, ""
			}
			for _, member := range castMembers(view.source) {
				if l.checker.GetPropertyOfType(member, field) != nil {
					return false, ""
				}
			}
			property := l.checker.GetPropertyOfType(view.target, field)
			if property == nil {
				return false, ""
			}
			if words := l.targetOnlyGate(view.source, field, l.checker.GetTypeOfSymbol(property)); words != "" {
				return false, words
			}
		}
		types := l.targetOnlyContractTypes(holder)
		if len(types) == 0 {
			return false, ""
		}
		// A value read through H's contract that no view of H made is a value of H's type: a Chain inside the
		// handed-back Chain[], or one an element check reads from any Chain[]. A read of its own next asks the gate of
		// Chain, so every type assignable to Chain holds next at Chain[] too. It's asked of every holder, whether or
		// not anything but a view reaches it, which only ever keeps more out.
		for _, held := range types {
			property := l.checker.GetPropertyOfType(held, field)
			if property == nil || property.Flags&ast.SymbolFlagsOptional == 0 {
				return false, ""
			}
			if words := l.targetOnlyGate(held, field, l.checker.GetTypeOfSymbol(property)); words != "" {
				return false, words
			}
		}
	}
	return true, ""
}

// targetOnlyContractTypes is every checker type whose view contract is id, as viewContract registered them.
func (l *lowering) targetOnlyContractTypes(id ir.ViewContractID) []*checker.Type {
	types := []*checker.Type{}
	for typeID, contract := range l.result.ViewContractTypes {
		if contract != id {
			continue
		}
		held := l.viewContractTargets[typeID]
		if held == nil {
			return nil
		}
		types = append(types, held)
	}
	return types
}

// targetOnlyArrayPush is whether node is a push straight through a read of a target-only field whose array
// admitTargetOnlyArrays admitted (`chain.next.push(more)`): every alias of that array holds it at the view's element
// type, so the push writes the one element type every reader expects, and checkViewArrays lets it through where its
// array is demanded. A push through any other expression, a local holding the field among them, keeps the stop.
//
// The read comes as lowering leaves it: past `if (chain.next === undefined) return`, the push's receiver is the field
// read under defined's presence check (narrowed.go:85), ir.Defined, which hands on the same array or stops, and a read
// held as a union is under an ir.Narrow. Both are looked through, and nothing else is.
func targetOnlyArrayPush(program *ir.Program, node any) bool {
	push, isPush := node.(ir.ArrayPush)
	if !isPush {
		return false
	}
	array := push.Array
	for {
		if narrowed, isNarrow := array.(ir.Narrow); isNarrow {
			array = narrowed.Value
			continue
		}
		if checked, isDefined := array.(ir.Defined); isDefined {
			array = checked.Value
			continue
		}
		break
	}
	read, isRead := array.(ir.Property)
	if !isRead || read.ViewTypeID == 0 || !program.CheckedRead(read) {
		return false
	}
	id := program.ViewContractTypes[read.ViewTypeID]
	if id <= 0 || int(id) > len(program.ViewContracts) {
		return false
	}
	contract := program.ViewContracts[id-1]
	if contract.Kind == ir.ViewArray {
		return contract.ArrayTargetOnly
	}
	if contract.Kind != ir.ViewUnion || contract.Unsupported != "" {
		return false
	}
	for _, member := range contract.Members {
		if program.ViewContracts[member-1].ArrayTargetOnly {
			return true
		}
	}
	return false
}
