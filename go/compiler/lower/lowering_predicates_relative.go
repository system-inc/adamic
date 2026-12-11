package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// relativeRefinedField is a field of an untagged predicate target that its source doesn't already
// guarantee (relativePredicateFields), checked at the call: of is the representation its checked read
// takes.
type relativeRefinedField struct {
	name     string
	declared *checker.Type
	of       ir.Type
}

// relativePredicateFields judges an untagged checked predicate target relative to its source, by Adamic's
// ruling 11 on the scout pass (#bbssdcy, Nov 24), which amends the letter of #c7w6j0y's rule 3 ("unless a
// structural check reads every required field it claims") and keeps its intent. A target field needs no
// read at the call when every object member of the source already holds it: declared there by name, never
// answered by an index signature (Language's condition (b), her p03), required there when the target
// requires it (her condition (a), p02: under exactOptionalPropertyTypes an optional field's declared type
// passes assignability alone), and of a type castAssignable to the target's. The premise is
// Adamic.md#casts.view-checked-everywhere: a value a checked view admitted stays checked at its own read of every
// field, under every type it's later seen as, so a field skipped here trusts nothing.
//
// Every other field is refined, and checked at the call by its own membership. A required field of a
// number, a string or a boolean, its literals included, is read through the view's checked read, which
// checks its presence, its representation and its literals. A required field holding a plain untagged
// record is read the same way, which checks that it's an object and reads none of its structure: its
// structure is checked as a view at its read.
//
// A string array or true | undefined is tested by the value's own contents at the call, never
// trusted (Adamic.md#narrowing.checked-predicate, ruling 11 widened Nov 29 on #etgb12g).
//
// A refined field whose membership the compiler can't express leaves its target where it was, with the
// words it had: ok is false, and the caller takes checkedPredicateTargetCause's road, by Adamic's road (a)
// (#bbssdcy, 19:54:35Z). An optional field, a union of representations, undefined or null alone or in a
// union (no checked read takes one, and a raw read would trust a value a checked view admitted, Lower's must
// on #4cvdkk3), apart from the two cases above, and an array of other elements, a class instance,
// a callable, a dictionary, and a Map, a ReadonlyMap, a Set or a ReadonlySet, which share one
// representation (expression.go's representation), so no read of it can tell one from another. That is
// decided by what a membership can express, never by a name, and no collection-kind test stands in for
// one. So is a target a view can't check at its reads, one that reaches a callable contract anywhere in it
// (family 9 A's Program): its view would refuse what is a NotYet today. The depth bound (untaggedRecord) is
// unchanged and still judges every target this road doesn't take.
func (lowering *lowering) relativePredicateFields(source, target *checker.Type) ([]relativeRefinedField, bool) {
	if !lowering.plainViewObject(target) ||
		lowering.checker.GetPropertyOfType(target, "kind") != nil ||
		lowering.reachesCallableContract(target, map[*checker.Type]bool{}) {
		return nil, false
	}
	var members []*checker.Type
	sources := []*checker.Type{source}
	if source.Flags()&checker.TypeFlagsUnion != 0 {
		sources = source.Types()
	}
	for _, member := range sources {
		if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull|checker.TypeFlagsVoid) != 0 {
			continue
		}
		// The call tests that the value is an object, so every other source member is one held as an
		// object: no class instance, callable, array or tuple.
		if member.Flags()&checker.TypeFlagsObject == 0 ||
			isClassInstance(member) ||
			lowering.callableViewContract(member) ||
			lowering.arrayLikeType(member) ||
			checker.IsTupleType(member) {
			return nil, false
		}
		if of, known := lowering.representation(member); !known || of != ir.Object {
			return nil, false
		}
		members = append(members, member)
	}
	if len(members) == 0 {
		return nil, false
	}
	var refined []relativeRefinedField
	for _, property := range lowering.checker.GetPropertiesOfType(target) {
		optional := property.Flags()&ast.SymbolFlagsOptional != 0
		declared := lowering.checker.GetTypeOfSymbol(property)
		held := true
		for _, member := range members {
			// GetPropertyOfType answers a declared property alone, never an index signature's.
			field := lowering.checker.GetPropertyOfType(member, property.Name())
			if field == nil {
				held = false
				continue
			}
			of := lowering.checker.GetTypeOfSymbol(field)
			if !optional && field.Flags()&ast.SymbolFlagsOptional != 0 || !lowering.castAssignable(of, declared) {
				held = false
			}
		}
		if held {
			continue
		}
		if optional ||
			accessorSymbol(property) ||
			property.Flags()&ast.SymbolFlagsMethod != 0 ||
			lowering.accessorNames[property.Name()] {
			return nil, false
		}
		field := relativeRefinedField{name: property.Name(), declared: declared}
		of, known := lowering.representation(declared)
		switch {
		case !known || declared.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0:
			return nil, false
		case of == ir.Array &&
			lowering.isArrayType(declared) &&
			lowering.elementTypeOfArray(declared).Flags() == checker.TypeFlagsString:
			field.of = ir.Array
		case lowering.relativeTrueOrUndefined(declared):
			if lowering.relativePrototypeReadUnsupported(members, field.name) {
				return nil, false
			}
			field.of = ir.MaybeBoolean
		case of == ir.Number || of == ir.String || of == ir.Boolean:
			field.of = of
		case of == ir.Object && lowering.plainViewObject(declared) && !lowering.isLibrary(declared):
			field.of = of
		default:
			return nil, false
		}
		refined = append(refined, field)
	}
	return refined, true
}

func (lowering *lowering) relativeTrueOrUndefined(declared *checker.Type) bool {
	if declared.Flags()&checker.TypeFlagsUnion == 0 || len(declared.Types()) != 2 {
		return false
	}
	for _, member := range declared.Types() {
		if member.Flags()&checker.TypeFlagsUndefined == 0 &&
			(member.Flags()&checker.TypeFlagsBooleanLiteral == 0 || lowering.checker.TypeToString(member) != "true") {
			return false
		}
	}
	return true
}

// The keyed read still stops at class methods and some prototype properties. Keep those targets
// pending: absence from own storage cannot stand for Node's read.
func (lowering *lowering) relativePrototypeReadUnsupported(sources []*checker.Type, name string) bool {
	// The checker supplies Object's declared names. The existing record gate also knows the legacy
	// Object.prototype names the bundled library doesn't declare.
	object := lowering.checker.GetGlobalSymbol("Object", ast.SymbolFlagsInterface, nil)
	if object == nil || recordPrototypeName(name) {
		return true
	}
	for _, member := range lowering.checker.GetPropertiesOfType(lowering.checker.GetDeclaredTypeOfSymbol(object)) {
		if member.Name() == name {
			return true
		}
	}
	for _, class := range lowering.declaredClasses() {
		instance := lowering.enumerationAnyInstance(class, false)
		for _, source := range sources {
			if lowering.checker.IsTypeAssignableTo(instance, source) {
				return true
			}
		}
	}
	return false
}

// relativeTypeOf is what typeof answers for a refined field's checked read.
var relativeTypeOf = map[ir.Type]string{
	ir.Number:  "number",
	ir.String:  "string",
	ir.Boolean: "boolean",
	ir.Object:  "object",
}

// relativePredicateMembership is the membership of an untagged target relativePredicateFields takes, for a
// check whose failure stops (a true side, an asserts claim, an overload's result): the value is an object,
// and each refined field holds what the target says. The refined fields are read as the tagged road reads
// kind, through the view's checked read, which stops at a field the value lacks or holds otherwise, so it's
// never a membership a false side may test. The target's view is registered (relativeView), so every read
// narrowed to the target, a refined record's structure included, is checked at the read. site is where the
// checked reads say they failed. ok is false where relativePredicateFields leaves the target on the pin's
// road.
func (lowering *lowering) relativePredicateMembership(
	site, node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
	local func(string, ir.Type) int,
) ([]ir.Statement, ir.Expression, bool, error) {
	concreteSource, concreteTarget := lowering.concrete(source), lowering.concrete(target)
	if value.Type() != ir.Object || concreteTarget.Flags()&checker.TypeFlagsUnion != 0 {
		return nil, nil, false, nil
	}
	refined, ok := lowering.relativePredicateFields(concreteSource, concreteTarget)
	if !ok {
		return nil, nil, false, nil
	}
	if relativeViewError := lowering.relativeView(node, concreteSource, concreteTarget); relativeViewError != nil {
		return nil, nil, true, relativeViewError
	}
	// The checked reads name the value as the program wrote it, the call's argument, where the site is a
	// call with one; a predicate's value or an overload's result has no argument text of its own.
	subject := "predicate argument"
	if site != nil && site.Kind == ast.KindCallExpression {
		if claim := predicateOfSignature(lowering.checker, lowering.checker.GetResolvedSignature(site)); claim != nil {
			if index := int(
				claim.ParameterIndex(),
			); index >= 0 && index < len(site.AsCallExpression().Arguments.Nodes) {
				subject = sourceExpression(site.AsCallExpression().Arguments.Nodes[index])
			}
		}
	}
	membership := censusCondition(value)
	var setup []ir.Statement
	for _, field := range refined {
		if field.of == ir.Array || field.of == ir.MaybeBoolean {
			matches := local("refined_matches", ir.Boolean)
			read := ir.DynamicKeyedProperty{
				Object: fit(value, ir.Union),
				Key:    ir.StringConstant{Index: lowering.constant(field.name)},
			}
			whenPresent := lowering.relativeRefinedRead(read, field.of, matches, local)
			setup = append(setup, ir.Declare{Local: matches, Value: ir.BooleanConstant{Value: false}}, ir.If{
				Condition: membership,
				Then:      whenPresent,
			})
			membership = ir.Read{Local: matches, Of: ir.Boolean}
			continue
		}
		// Keyed by the target, as the view registered its fields (viewSchema), so the read is checked natively
		// too (Program.CheckedRead) though no read in the program names the field.
		read := ir.Property{
			Object:             value,
			Name:               field.name,
			Of:                 field.of,
			View:               subject + "." + field.name,
			ViewType:           lowering.checker.TypeToString(field.declared),
			ViewWhere:          lowering.program.Where(site),
			ViewAllowed:        lowering.viewLiterals(field.declared),
			ViewReceiverTypeId: lowering.viewFieldReceiverTypeId(nil, concreteTarget),
			ViewTypeId:         lowering.viewTypeId(field.declared),
		}
		read.ViewContract = lowering.result.ViewContractTypes[read.ViewTypeId]
		if !lowering.result.CheckedRead(read) {
			return nil, nil, true, lowering.notYet(
				node,
				"a checked predicate target's refined field "+field.name+" its view doesn't check",
			)
		}
		test := ir.Binary{
			Operator: ir.Equal,
			Left:     ir.TypeOf{Value: read},
			Right:    ir.StringConstant{Index: lowering.constant(relativeTypeOf[field.of])},
		}
		membership = ir.Binary{Operator: ir.And, Left: membership, Right: test}
	}
	return setup, membership, true, nil
}

func (lowering *lowering) relativeRefinedRead(
	read ir.DynamicKeyedProperty,
	of ir.Type,
	matches int,
	local func(string, ir.Type) int,
) []ir.Statement {
	field := local("refined_value", ir.Union)
	value := ir.Read{Local: field, Of: ir.Union}
	setup := []ir.Statement{ir.Declare{Local: field, Value: read}}
	if of == ir.MaybeBoolean {
		test := ir.Binary{Operator: ir.Or,
			Left:  ir.Binary{Operator: ir.Equal, Left: value, Right: fit(ir.BooleanConstant{Value: true}, ir.Union)},
			Right: ir.IsUndefined{Value: value},
		}
		return append(setup, ir.Assign{Local: matches, Value: test})
	}
	// One scan per call, over the array's length. Read each element by key as a tagged value:
	// an unboxed number is boxed by its actual storage kind, and a hole reads undefined.
	// UnknownArray is Array.isArray, including tuples, which native holds as objects.
	array := ir.Binary{
		Operator: ir.Equal,
		Left:     ir.UnknownKind{Value: value},
		Right:    ir.NumberConstant{Value: ir.UnknownArray},
	}
	length := ir.Narrow{
		Value: ir.DynamicKeyedProperty{Object: value, Key: ir.StringConstant{Index: lowering.constant("length")}},
		To:    ir.Number,
	}
	counter := local("array_index", ir.Number)
	element := ir.DynamicKeyedProperty{
		Object: value,
		Key:    ir.NumberToString{Value: ir.Read{Local: counter, Of: ir.Number}},
	}
	test := ir.Binary{
		Operator: ir.Equal,
		Left:     ir.TypeOf{Value: element},
		Right:    ir.StringConstant{Index: lowering.constant("string")},
	}
	scanned := local("array_matches", ir.Boolean)
	setup = append(setup, predicateArrayScan(scanned, counter, array, length, nil, test)...)
	return append(setup, ir.Assign{Local: matches, Value: ir.Read{Local: scanned, Of: ir.Boolean}})
}

// relativeView registers target's checked view over source as the tagged road registers its own (the view
// is keyed by target's type across the program), marked narrowing, so a read the checker narrows to target
// reads through it, and untagged, since nothing at the call tells source's members apart by a tag:
// viewPairGuard pairs every source arm with the target's.
func (lowering *lowering) relativeView(node *ast.Node, source, target *checker.Type) error {
	views := len(lowering.viewSources)
	if _, viewError := lowering.view(node, nil, source, target); viewError != nil {
		return viewError
	}
	lowering.viewSources[views].narrows = true
	for index := views; index < len(lowering.viewSources); index++ {
		lowering.viewSources[index].untagged = true
	}
	return nil
}

// relativePredicateRemainder judges the false side of an untagged claim this rule takes (Adamic on #4cvdkk3,
// Nov 24, yes to Diagnostics' proposal, [L]): #w3e1vr8's closed-remainder road applied to an untagged
// target. The remainder, what the argument narrows to where the predicate answers false, is judged relative
// to the same source by relativePredicateFields, and its view is registered, so a lying false stops at the
// first read of the value in the false branch, never at the branch's entry, by ruling 12 A's stop placement:
// a continuation that doesn't read it runs on as Node does. A remainder may hold undefined or null beside its
// one object member, which the view's reads already stop on. ok is false, and the false side keeps
// predicateMembership's road, for a claim this rule doesn't take, an argument that isn't a reference, a
// remainder of two object members, or one this rule can't take. Language attacks the remainder judgment.
func (lowering *lowering) relativePredicateRemainder(
	node *ast.Node,
	call *ast.CallExpression,
	index int,
	source, claim *checker.Type,
) (bool, error) {
	concreteSource, concreteClaim := lowering.concrete(source), lowering.concrete(claim)
	if concreteClaim.Flags()&checker.TypeFlagsUnion != 0 || index < 0 || index >= len(call.Arguments.Nodes) {
		return false, nil
	}
	if _, ok := lowering.relativePredicateFields(concreteSource, concreteClaim); !ok {
		return false, nil
	}
	argument := ast.SkipParentheses(call.Arguments.Nodes[index])
	if argument.Kind != ast.KindIdentifier &&
		argument.Kind != ast.KindPropertyAccessExpression &&
		argument.Kind != ast.KindElementAccessExpression &&
		argument.Kind != ast.KindThisKeyword {
		return false, nil
	}
	incoming := lowering.checker.GetTypeAtLocation(argument)
	flow := &ast.FlowNode{
		Flags:      ast.FlowFlagsFalseCondition,
		Node:       call.AsNode(),
		Antecedent: &ast.FlowNode{Flags: ast.FlowFlagsStart},
	}
	remainder := lowering.concrete(predicateFlowType(lowering.checker, argument, incoming, incoming, nil, flow))
	if remainder.Flags()&checker.TypeFlagsNever != 0 {
		return false, nil
	}
	object := remainder
	if remainder.Flags()&checker.TypeFlagsUnion != 0 {
		object = nil
		for _, member := range remainder.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
				continue
			}
			if object != nil {
				return false, nil
			}
			object = member
		}
		if object == nil {
			return false, nil
		}
	}
	if _, ok := lowering.relativePredicateFields(concreteSource, object); !ok {
		return false, nil
	}
	return true, lowering.relativeView(node, concreteSource, object)
}

// predicateMembershipHeld is predicateMembership for a check whose failure stops: an untagged target
// relativePredicateMembership takes, and every other target as predicateMembership lowers it.
func (lowering *lowering) predicateMembershipHeld(
	site, node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
	local func(string, ir.Type) int,
) ([]ir.Statement, ir.Expression, error) {
	if setup, membership, ok, relativePredicateMembershipError := lowering.relativePredicateMembership(
		site,
		node,
		value,
		source,
		target,
		local,
	); ok {
		return setup, membership, relativePredicateMembershipError
	}
	return lowering.predicateMembership(node, value, source, target, local, 0, true)
}

// isLibrary is whether `subjectType` is declared by TypeScript's or Node's own declarations, or the prelude.
func (lowering *lowering) isLibrary(subjectType *checker.Type) bool {
	if symbol := subjectType.Symbol(); symbol != nil && len(symbol.Declarations()) > 0 {
		file := ast.GetSourceFileOfNode(symbol.Declarations()[0])
		return load.IsLibrary(file) || load.IsPrelude(file)
	}
	return false
}

// reachesCallableContract is whether a checked view of `subjectType` would meet a callable contract anywhere in it:
// `subjectType` itself, a union's or an intersection's member, an array's or a tuple's element, or a field or method of
// a record the program declares, at any depth. A library type's own members are the library's.
//
// Mutates: visited is the walk's set of types already asked, shared with every call it makes so a recursive type is
// asked once.
func (lowering *lowering) reachesCallableContract(subjectType *checker.Type, visited map[*checker.Type]bool) bool {
	if visited[subjectType] {
		return false
	}
	visited[subjectType] = true
	if lowering.callableViewContract(subjectType) {
		return true
	}
	if subjectType.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range subjectType.Types() {
			if lowering.reachesCallableContract(member, visited) {
				return true
			}
		}
		return false
	}
	if lowering.isArrayType(subjectType) || checker.IsTupleType(subjectType) {
		for _, element := range lowering.checker.GetTypeArguments(subjectType) {
			if lowering.reachesCallableContract(element, visited) {
				return true
			}
		}
		return false
	}
	if subjectType.Flags()&checker.TypeFlagsObject == 0 || lowering.isLibrary(subjectType) {
		return false
	}
	for _, property := range lowering.checker.GetPropertiesOfType(subjectType) {
		if property.Flags()&ast.SymbolFlagsMethod != 0 ||
			lowering.reachesCallableContract(lowering.checker.GetTypeOfSymbol(property), visited) {
			return true
		}
	}
	return false
}
