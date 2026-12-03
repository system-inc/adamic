package lower

import (
	"sort"
	"strings"
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// instance is one instantiation of a class, lowered: its constructor, and its methods by name.
//
// Each instantiation has one nominal identity and one prefix layout. A virtual call keeps its
// static signature while selecting the implementation from the object's dynamic table.
type instance struct {
	static         bool
	constructor    int
	methods        map[string]int
	slots          map[string]int
	class          int
	base           *instance
	initializer    int
	superReady     int
	unreadyThis    map[*ast.Node]bool
	superStates    map[*ast.Node]uint8
	constructing   bool
	hasDescendants bool
	// staticMethods are the methods declared static, which no object of the class has.
	staticMethods map[string]bool

	// thisLocals are the this of its constructor and methods, which every instantiation sharing it
	// records at its call sites, for the cycle finder.
	thisLocals []int

	// templates are the instance's locals and function values with their types as the source writes
	// them, so an instantiation that shares the instance notes each as its own type makes it.
	templates []template
}

// methodList is this side's methods by name in order, so its named dispatch map is stable.
// Static instances keep a separate map; methods on the other side never enter it.
func (lowered *instance) methodList() []ir.Method {
	names := []string{}
	for name := range lowered.methods {
		if !lowered.staticMethods[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	methods := []ir.Method{}
	for _, name := range names {
		methods = append(methods, ir.Method{Name: name, Function: lowered.methods[name]})
	}
	return methods
}

// template is a local, or a function value (closure set), and its type with type parameters left in.
type template struct {
	local, closure int
	proven         *checker.Type
	isClosure      bool
}

// instantiate lowers a class for the type arguments of a type of it, once per distinct set.
func (l *lowering) instantiate(declaration *ast.Node, classType *checker.Type, where *ast.Node) (*instance, error) {
	// Box<T> inside Maker<Node> is a Box<Node>: what it is, for the cycle finder.
	classType = l.concrete(classType)
	if view := l.classView(classType, declaration); view != nil {
		classType = view
	} else {
		return nil, l.notYet(where, "a method receiver without a nominal class view")
	}
	arguments := []ir.Type{}
	substitution := map[*checker.Type]ir.Type{}
	parameters := declaration.TypeParameters()
	var typeArguments []*checker.Type
	if len(parameters) > 0 {
		typeArguments = l.checker.GetTypeArguments(classType)
	}
	if len(parameters) != len(typeArguments) {
		return nil, l.notYet(where, "a class whose type arguments aren't known here")
	}
	if len(parameters) > 0 {
		if refuseGenericVoidReadsError := l.refuseGenericVoidReads(
			where,
			declaration,
			l.genericVoidBinding(declaration, typeArguments),
			nil,
			nil,
		); refuseGenericVoidReadsError != nil {
			return nil, refuseGenericVoidReadsError
		}
	}
	for index, parameter := range parameters {
		representation, isKnown := l.representation(typeArguments[index])
		if !isKnown {
			return nil, l.notYet(where, "a class instantiated with "+l.checker.TypeToString(typeArguments[index]))
		}
		substitution[l.checker.GetTypeAtLocation(parameter.Name())] = representation
		arguments = append(arguments, representation)
	}
	key := l.classInstanceKey(declaration, typeArguments)
	mapper := l.typeMapperOf(declaration, classType)
	if nominalTypeArgumentsError := l.nominalTypeArguments(
		declaration,
		typeArguments,
		mapper,
		where,
	); nominalTypeArgumentsError != nil {
		return nil, nominalTypeArgumentsError
	}
	l.instantiated = append(l.instantiated, classType)
	// Every request is judged, hit or miss, before the table is read (predicates_branded.go).
	if brandedRequestError := l.brandedRequest("class:"+key, declaration, mapper); brandedRequestError != nil {
		return nil, brandedRequestError
	}
	if existing, isLowered := l.instances[key]; isLowered {
		for _, this := range existing.thisLocals {
			l.noteAlso(this, classType)
		}
		// The instance is shared, and so are its locals and function values: each is also what this
		// instantiation makes it.
		outerMapper := l.typeMapper
		l.typeMapper = mapper
		for _, shared := range existing.templates {
			if shared.isClosure {
				l.closureRecords = append(l.closureRecords, closureRecord{
					proven:   l.concrete(shared.proven),
					function: shared.closure,
					node:     l.closureNodeOf(shared.closure),
				})
			} else {
				l.noteAlso(shared.local, l.concrete(shared.proven))
			}
		}
		l.typeMapper = outerMapper
		return existing, nil
	}

	if len(parameters) > 0 {
		if l.genericDepth >= maximumGenericDepth {
			return nil, &Refused{
				Where: l.program.Where(where),
				What:  "a generic class instantiated without end (polymorphic recursion)",
				Fix:   "keep recursive type arguments unchanged, or write a class per type",
			}
		}
		l.genericDepth++
		defer func() { l.genericDepth-- }()
	}

	base, baseInstanceError := l.baseInstance(declaration, classType)
	if baseInstanceError != nil {
		return nil, baseInstanceError
	}
	if checkOverridesError := l.checkOverrides(declaration, classType); checkOverridesError != nil {
		return nil, checkOverridesError
	}

	// Register every function of the instantiation first, so methods can find each other.
	name := declaration.Name().Text()
	for _, argument := range arguments {
		name += "_" + typeName(argument)
	}
	lowered := &instance{
		constructor:   len(l.result.Functions),
		methods:       map[string]int{},
		staticMethods: map[string]bool{},
		slots:         map[string]int{},
		initializer:   -1,
		superReady:    -1,
	}
	source := l.functionSource(declaration)
	source.Specialization = l.sourceTypeKey(classType, map[*checker.Type]bool{})
	source.Role = "allocate"
	source.Declaration = append(append([]string{}, source.Declaration...), "allocate")
	l.result.Functions = append(
		l.result.Functions,
		ir.Function{Name: name + "_new", Source: source, Returns: ir.Object},
	)
	lowered.hasDescendants = l.derivedAncestors[l.symbol(declaration.Name())]
	lowered.base = base
	lowered.class = len(l.result.Classes) + 1
	l.classHolder(lowered.class, classType)
	metadata := ir.Class{
		Source:      l.functionSource(declaration),
		Name:        name,
		Constructor: lowered.constructor,
		Definition:  l.classDefinition(declaration),
	}
	if base != nil {
		metadata.Base = base.class
		metadata.Fields = append(metadata.Fields, l.result.Classes[base.class-1].Fields...)
		metadata.Methods = append(metadata.Methods, l.result.Classes[base.class-1].Methods...)
		for method, function := range base.methods {
			lowered.methods[method] = function
			lowered.staticMethods[method] = base.staticMethods[method]
		}
		for method, slot := range base.slots {
			lowered.slots[method] = slot
		}
	}
	metadata.OwnStart = len(metadata.Fields)
	l.result.Classes = append(l.result.Classes, metadata)
	members := declaration.Members()
	for _, member := range members {
		switch member.Kind {
		case ast.KindMethodDeclaration, ast.KindGetAccessor, ast.KindSetAccessor:
			if !ast.IsIdentifier(member.Name()) &&
				member.Name().Kind != ast.KindPrivateIdentifier &&
				!(member.Kind == ast.KindMethodDeclaration &&
					member.Name().Kind == ast.KindComputedPropertyName &&
					l.symbolIterator(member.Name().AsComputedPropertyName().Expression)) {
				return nil, l.notYet(member, "a method with a computed name")
			}
			if ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
				continue
			}
			methodName := l.methodKey(member, lowered.class)
			if accessorMember(member) {
				l.registerAccessor(lowered.class, member, len(l.result.Functions))
			}
			lowered.methods[methodName] = len(l.result.Functions)
			lowered.staticMethods[methodName] = ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic)
			if !lowered.staticMethods[methodName] {
				meta := &l.result.Classes[lowered.class-1]
				slot, exists := lowered.slots[methodName]
				if !exists {
					slot = len(meta.Methods)
					lowered.slots[methodName] = slot
					meta.Methods = append(meta.Methods, -1)
				}
				meta.Methods[slot] = len(l.result.Functions)
			}
			l.result.Functions = append(
				l.result.Functions,
				ir.Function{Name: name + "_" + methodName, MethodName: methodName},
			)
		case ast.KindPropertyDeclaration, ast.KindConstructor, ast.KindClassStaticBlockDeclaration:
		default:
			return nil, l.notYet(member, describe(member)+" in a class")
		}
	}
	if l.instances == nil {
		l.instances = map[string]*instance{}
	}
	l.instances[key] = lowered

	// Lower with this instantiation's meaning of each type parameter, and locals of its own: the
	// same parameter is a string here and may be a number in another instantiation.
	outerSubstitution, outerLocals, outerInstance := l.substitution, l.locals, l.instance
	outerClassType, outerClassNode, outerMapper := l.classType, l.classNode, l.typeMapper
	l.substitution, l.instance = substitution, lowered
	l.classType, l.classNode, l.typeMapper = classType, declaration.Name(), mapper
	defer func() { l.classType, l.classNode, l.typeMapper = outerClassType, outerClassNode, outerMapper }()
	l.locals = map[*ast.Symbol]int{}
	for symbol, local := range outerLocals {
		if l.result.Locals[local].Global {
			l.locals[symbol] = local
		}
	}
	defer func() { l.substitution, l.locals, l.instance = outerSubstitution, outerLocals, outerInstance }()

	// Every method's signature is written before any body is lowered, the constructor's included, so a
	// method can call one declared below it, and two can call each other.
	for _, member := range members {
		if !classFunction(member) || ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		method := lowered.methods[l.methodKey(member, lowered.class)]
		if signatureError := l.signature(method, member, l.thisLocal(method)); signatureError != nil {
			return nil, signatureError
		}
		if validateAccessorSignatureError := l.validateAccessorSignature(
			member,
			method,
		); validateAccessorSignatureError != nil {
			return nil, validateAccessorSignatureError
		}
	}
	if constructorError := l.constructor(lowered.constructor, declaration); constructorError != nil {
		return nil, constructorError
	}
	for _, member := range members {
		if !classFunction(member) || ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		method := lowered.methods[l.methodKey(member, lowered.class)]
		if member.Body() == nil {
			continue
		}
		if lowerFunctionError := l.lowerFunction(method, member, -1); lowerFunctionError != nil {
			return nil, lowerFunctionError
		}
	}
	return lowered, nil
}

// thisLocal makes a fresh local for the this of the method or constructor at owner.
func (l *lowering) thisLocal(owner int) int {
	l.result.Locals = append(l.result.Locals, ir.Local{Name: "this", Type: ir.Object, Function: owner})
	l.noteLocal(len(l.result.Locals)-1, l.classType, l.classNode)
	l.instance.thisLocals = append(l.instance.thisLocals, len(l.result.Locals)-1)
	return len(l.result.Locals) - 1
}

// constructor lowers a class's construction: an object with the class's fields, each from its
// initializer (or its type's zero until the constructor body assigns it, which the checker requires),
// then the constructor's body, which returns the object.
func (l *lowering) constructor(index int, declaration *ast.Node) error {
	return l.inheritanceConstructor(index, declaration)
}

// zeroValue is a field's value before its constructor assigns it.
func zeroValue(of ir.Type) ir.Expression {
	switch of {
	case ir.Number:
		return ir.NumberConstant{}
	case ir.Boolean:
		return ir.BooleanConstant{}
	case ir.MaybeNumber, ir.MaybeBoolean:
		// A field of number | undefined left without a value is undefined, as JavaScript leaves it.
		return ir.MaybeOf{Of: of}
	}
	return ir.Undefined{}
}

func containsThis(node *ast.Node) bool {
	found := false
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if child.Kind == ast.KindThisKeyword {
			found = true
			return true
		}
		return child.ForEachChild(visit)
	}
	if node.Kind == ast.KindThisKeyword {
		return true
	}
	node.ForEachChild(visit)
	return found
}

// construct lowers new Class(...).
func (l *lowering) construct(node *ast.Node, declaration *ast.Node) (ir.Expression, error) {
	if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAbstract) {
		return nil, &Refused{
			Where: l.program.Where(node),
			What:  "new of an abstract class",
			Fix:   "construct a concrete subclass that implements its abstract methods",
		}
	}
	lowered, instantiateError := l.instantiate(declaration, l.checker.GetTypeAtLocation(node), node)
	if instantiateError != nil {
		return nil, instantiateError
	}
	arguments := []ir.Expression{}
	if node.AsNewExpression().Arguments != nil {
		for _, argument := range node.AsNewExpression().Arguments.Nodes {
			value, expressionError := l.expression(argument)
			if expressionError != nil {
				return nil, expressionError
			}
			arguments = append(arguments, value)
		}
	}
	return l.staticConstruct(node, declaration, lowered.constructor, arguments), nil
}

// callOrMethod lowers a call to one of the module's functions, or to a method of one of its classes.
func (l *lowering) callOrMethod(node *ast.Node) (ir.Expression, error) {
	l.noteOverloadCall(node)
	if overloadCertificateCallError := l.overloadCertificateCall(node); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	if value, handled, classGenericCallError := l.classGenericCall(node); handled {
		return value, classGenericCallError
	}
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if callee.Kind == ast.KindSuperKeyword {
		return l.superCall(node)
	}
	if callee.Kind != ast.KindPropertyAccessExpression {
		return l.call(node)
	}
	receiver := callee.AsPropertyAccessExpression().Expression
	// In a guarded optional chain the receiver is the object that's there (optional_chain.go).
	receiverType := l.concrete(l.optionalChainOperandType(receiver))
	method := l.checker.GetSymbolAtLocation(callee)
	if isClassInstance(receiverType) {
		if actual := l.checker.GetPropertyOfType(receiverType, callee.Name().Text()); actual != nil {
			method = actual
		}
	}
	// A structural signature identifies neither the static side nor an instance.
	// Leave it to callClosure's receiver lookup, using that object's named method map.
	if method == nil || len(method.Declarations) == 0 || method.Declarations[0].Kind != ast.KindMethodDeclaration {
		return l.call(node)
	}
	class := method.Declarations[0].Parent
	declaration, isClass := l.classes[l.symbol(class.Name())]
	if !isClass {
		return nil, l.notYet(node, "a method of a class stage 0 doesn't have")
	}
	if len(l.definedMembers(receiverType)) > 1 {
		return nil, l.notYet(receiver, "a method call through a union of class types; narrow with instanceof first")
	}
	// `(object?.method)()` calls what the chain gives, undefined when object is, and throws, so neither the
	// optional road below, which skips the call, nor the plain one after it, which reads the receiver as
	// present, is it (optionalCallee, #492fbpd). A structural method took l.call above, the general road,
	// which already holds the parentheses as the chain's end (grouped_call.a, #cdpxjmb).
	if parenthesizedOptionalCallee(node) {
		return nil, l.notYet(node, "a call of a parenthesized optional chain, whose parentheses end the chain")
	}
	if l.questionDot(callee) {
		// object?.method(...), the object perhaps undefined: the class is instantiated for what the
		// object is when it's there, and the call is made through the object's methods, which stops
		// at undefined as JavaScript's chain does (ir.Property's Method).
		if _, instantiateError := l.instantiate(
			declaration,
			l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(receiver)),
			callee,
		); instantiateError != nil {
			return nil, instantiateError
		}
		return l.callClosure(node)
	}
	// this.method() is the instantiation being lowered: this is the polymorphic this type there,
	// which carries no type arguments of its own.
	lowered := l.instance
	if ast.HasSyntacticModifier(method.Declarations[0], ast.ModifierFlagsStatic) {
		var staticInstanceError error
		if lowered == nil || !lowered.static || (ast.SkipParentheses(receiver).Kind != ast.KindThisKeyword &&
			ast.SkipParentheses(receiver).Kind != ast.KindSuperKeyword) {
			lowered, staticInstanceError = l.staticInstance(l.staticClass(receiverType, declaration))
			if staticInstanceError != nil {
				return nil, staticInstanceError
			}
		}
	} else if (ast.SkipParentheses(receiver).Kind != ast.KindThisKeyword &&
		ast.SkipParentheses(receiver).Kind != ast.KindSuperKeyword) || lowered == nil {
		var instantiateError error
		if lowered, instantiateError = l.instantiate(declaration, receiverType, callee); instantiateError != nil {
			return nil, instantiateError
		}
	}
	if ast.SkipParentheses(receiver).Kind == ast.KindSuperKeyword {
		if l.instance == nil || l.instance.base == nil {
			return nil, l.notYet(node, "super outside a derived class")
		}
		lowered = l.instance.base
	}
	var object ir.Expression
	var expressionError error
	if ast.SkipParentheses(receiver).Kind == ast.KindSuperKeyword {
		if useOfThisError := l.useOfThis(receiver); useOfThisError != nil {
			return nil, useOfThisError
		}
		// super.method() reads this as this.method() does, and inside an arrow that's a capture.
		l.touch(l.this)
		object = ir.Read{Local: l.this, Of: ir.Object}
	} else {
		object, expressionError = l.expression(receiver)
	}
	if expressionError != nil {
		return nil, expressionError
	}
	if !ast.HasSyntacticModifier(method.Declarations[0], ast.ModifierFlagsStatic) {
		l.notePrototypeMemberUse(callee, object)
	}
	object = l.privateStaticReceiver(callee.Name(), object, false)
	values, spread, callArgumentsError := l.callArguments(node.AsCallExpression().Arguments.Nodes)
	if callArgumentsError != nil {
		return nil, callArgumentsError
	}
	arguments := append([]ir.Expression{object}, values...)
	if len(spread) > 0 {
		spread = append([]bool{false}, spread...)
	}
	function := lowered.methods[l.fieldName(callee.Name())]
	l.fitCallArguments(function, arguments, spread)
	slots, rest := l.functionSlots(function)
	if spreadPackFitError := l.spreadPackFit(
		node.AsCallExpression().Arguments.Nodes,
		arguments,
		spread,
		1,
		slots,
		rest,
	); spreadPackFitError != nil {
		return nil, spreadPackFitError
	}
	virtual := lowered.slots[l.fieldName(callee.Name())] + 1
	if ast.SkipParentheses(receiver).Kind == ast.KindSuperKeyword {
		virtual = 0
	}
	return ir.Call{
		Function:  function,
		Arguments: arguments,
		Spread:    spread,
		Returns:   l.result.Functions[function].Returns,
		Virtual:   virtual,
	}, nil
}

// setProperty lowers object.name = value, as a statement.
func (l *lowering) setProperty(target *ast.Node, valueNode *ast.Node) ([]ir.Statement, error) {
	if statements, handled, foreignSetPropertyError := l.foreignSetProperty(target, valueNode); handled {
		return statements, foreignSetPropertyError
	}
	// A tuple is an object of fields "0", "1" and on, with no length field to store into; its length is
	// written by tupleLengthWrite, as it's read by tupleLength (#87dwc5c).
	if target.Name().Text() == "length" &&
		checker.IsTupleType(l.checker.GetTypeAtLocation(target.AsPropertyAccessExpression().Expression)) {
		return l.tupleLengthWrite(target, valueNode)
	}
	if l.uninitializedInitializer(valueNode) {
		if absentOptionalWriteError := l.absentOptionalWrite(target); absentOptionalWriteError != nil {
			return nil, absentOptionalWriteError
		}
		member := l.checker.GetSymbolAtLocation(target)
		if member == nil {
			return nil, l.notYet(target, "resetting an unknown placeholder field")
		}
		for _, declaration := range member.Declarations {
			if declaration.Kind == ast.KindGetAccessor || declaration.Kind == ast.KindSetAccessor {
				return nil, l.notYet(target, "resetting a placeholder through an accessor")
			}
		}
		if target.Name().Kind == ast.KindPrivateIdentifier {
			return nil, l.notYet(target, "resetting a private placeholder field")
		}
		object, expressionError := l.expression(target.AsPropertyAccessExpression().Expression)
		if expressionError != nil {
			return nil, expressionError
		}
		if object.Type() != ir.Object {
			return nil, l.notYet(target, "resetting a placeholder field without object storage")
		}
		of, typeOfSymbolError := l.typeOfSymbol(target, member)
		if typeOfSymbolError != nil || censusFieldSlotless(of) {
			return nil, l.notYet(target, "resetting a placeholder field without supported storage")
		}
		return []ir.Statement{ir.SetProperty{
			Object:        object,
			Name:          l.fieldName(target.Name()),
			Value:         l.placeholderInitialValue(valueNode, of),
			Uninitialized: true,
			Unset:         true,
			Class:         l.classOf(target),
			Site:          l.writeSite(target.AsPropertyAccessExpression().Expression),
		}}, nil
	}
	if call, handled, superAccessorError := l.superAccessor(target, valueNode); handled {
		if superAccessorError != nil {
			return nil, superAccessorError
		}
		return []ir.Statement{ir.Evaluate{Value: call}}, nil
	}
	hostMember := false
	if member := l.checker.GetSymbolAtLocation(target); member != nil && member.Flags&ast.SymbolFlagsMethod != 0 {
		replacing := l.notYet(target, "replacing a represented method at runtime")
		if !l.hostMemberWritable(target) {
			return nil, replacing
		}
		// A method a program's interface or type literal declares, written as tsc writes its host's
		// members: a field store, judged once lowering is done (checkHostMemberWrites, #fj0vqtf), which
		// gives this stop back where it can't admit the write and methodValueRefusal deferred none first.
		l.deferHostMemberWrite(target, replacing)
		hostMember = true
	}
	if absentOptionalWriteError := l.absentOptionalWrite(target); absentOptionalWriteError != nil {
		return nil, absentOptionalWriteError
	}
	object, expressionError := l.expression(target.AsPropertyAccessExpression().Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if receiver := target.AsPropertyAccessExpression().Expression; object.Type() == ir.Union &&
		!hostMember &&
		l.rangeReceiver(receiver) {
		// A closed range type's field, through the Union it's held as where a NodeArray may stand for it: pos and
		// end are written by kind (range_fields.go), and any other write through one stops.
		if name := l.fieldName(target.Name()); !l.rangeReceiverOnly(receiver) || name != "pos" && name != "end" {
			return nil, l.notYet(
				target,
				"a write of field "+name+" through a range type held as a union, where a NodeArray may stand for it",
			)
		}
		return l.rangeFieldWrite(target, valueNode, object)
	}
	_, _, nodeArray := l.nodeArrayLayoutOf(l.checker.GetTypeAtLocation(target.AsPropertyAccessExpression().Expression))
	if object.Type() == ir.Array && !nodeArray {
		// An upcast hands back its operand's value unchanged (castValue), so in an instance whose T is a
		// NodeArray, setTextRangeEnd's (range as TextRange).end = end writes the array itself. Its layout is the
		// operand's type's, read under the instance's mapper, never the cast's TextRange.
		operand := ast.SkipParentheses(target.AsPropertyAccessExpression().Expression)
		for operand.Kind == ast.KindAsExpression {
			operand = ast.SkipParentheses(operand.AsAsExpression().Expression)
		}
		_, _, nodeArray = l.nodeArrayLayoutOf(l.concrete(l.checker.GetTypeAtLocation(operand)))
	}
	if object.Type() != ir.Object && !(object.Type() == ir.Array && nodeArray) {
		return nil, l.notYet(target, "assigning a field of a "+typeName(object.Type()))
	}
	value, expressionError := l.expression(valueNode)
	if expressionError != nil {
		return nil, expressionError
	}
	field := l.checker.GetSymbolAtLocation(target.Name())
	value, _, declared, fieldWriteValueError := l.fieldWriteValue(target, field, value)
	if fieldWriteValueError != nil {
		return nil, fieldWriteValueError
	}
	if call, handled := l.privateStaticStore(target, object, value, l.fieldNullish(valueNode, value)); handled {
		return []ir.Statement{ir.Evaluate{Value: call}}, nil
	}
	// A #private field is stored under its name, # and all, which nothing else can spell.
	store := l.fieldStore(
		target,
		target.AsPropertyAccessExpression().Expression,
		valueNode,
		field,
		declared,
		l.fieldName(target.Name()),
		object,
		value,
	)
	if hostMember {
		l.hostMemberStored(target, store.Site)
	}
	return []ir.Statement{store}, nil
}

// fieldWriteValue is value as a write to field stores it, with the representation the field keeps and the
// type it's declared with: field may be nil for a write the checker names no symbol for, which keeps what
// the write's own type says. target is the write, where a value no slot can hold is NotYet.
func (l *lowering) fieldWriteValue(
	target *ast.Node,
	field *ast.Symbol,
	value ir.Expression,
) (ir.Expression, ir.Type, *checker.Type, error) {
	declared := l.checker.GetTypeAtLocation(target)
	of, err := l.typeOf(target)
	if field != nil {
		declared = l.checker.GetTypeOfSymbol(field)
		// What the field is declared to keep, not what the checker narrowed this write to.
		of, err = l.typeOfSymbol(target, field)
	}
	if err != nil || censusFieldSlotless(of) || censusFieldSlotless(value.Type()) {
		return nil, 0, nil, l.notYet(
			target,
			"storing "+l.checker.TypeToString(l.checker.GetTypeAtLocation(target))+" in a field",
		)
	}
	// A field of number | undefined is given a packed word, whatever it's assigned.
	return fit(value, of), of, declared, nil
}

// fieldStore is the SetProperty o.name = value makes, for a receiver and a value already lowered (the value
// as fieldWriteValue gives it): target is the write, receiver its object's node, valueNode the value's, and
// field the symbol it names, nil when the checker names none. setProperty makes every named store with it,
// and finiteElementWrite each arm of a computed one, so a checked view, the cycle finder and Nullish bytes
// see the two writes alike.
func (l *lowering) fieldStore(
	target, receiver, valueNode *ast.Node,
	field *ast.Symbol,
	declared *checker.Type,
	name string,
	object, value ir.Expression,
) ir.SetProperty {
	return ir.SetProperty{
		Object:             object,
		Name:               name,
		Value:              value,
		Nullish:            l.fieldNullish(valueNode, value),
		DeclaredType:       l.checker.TypeToString(declared),
		Class:              l.classOfField(field),
		Site:               l.writeSite(receiver),
		ViewReceiverTypeID: l.viewWriteReceiverTypeID(target, receiver, name),
	}
}

// absentOptionalWrite judges a write to an optional own field of a plain object when some producer left a
// field of that name out: such an object has no slot for it, and the write would find none and stop at
// adamic_object_find's missing field (object.c), whatever the field's representation. A field held in a Union is
// refused wherever it's written, as before. A class instance declares every field, so it has the slot.
// The field is matched by name, never by the declaration that spelled it: a literal typed Link, seen
// through another interface or a generic's constraint that declares next again, is the same object with
// no slot, which declaration keying missed (#g2aj1pb's g3 and g6, panicking on main 72f23939). A write to
// a name some producer left out, unless a presence test of its spelling or a const literal giving it admits
// it here, is recorded, and admitted once the program is lowered only where every allocation reaching it
// holds the slot (checkSlotWrites, #w8nanzw).
//
// A write to an Error's cause stops here. Lifting this stop reopens a road into a catch, which the catch narrowing
// stands on (looseCaughtRoad, loose_slots.go).
func (l *lowering) absentOptionalWrite(target *ast.Node) error {
	access := target.AsPropertyAccessExpression()
	return l.absentOptionalFieldWrite(
		target,
		access.Expression,
		l.checker.GetSymbolAtLocation(target),
		access.Name().Text(),
		presentBeforeWrite(target),
	)
}

// absentOptionalFieldWrite is absentOptionalWrite's judgment for a write however it names its field: target
// is the write, receiver its object's node, member the field's symbol and name its spelling, and present
// whether a test of the same spelling proved a value there (presentBeforeWrite).
func (l *lowering) absentOptionalFieldWrite(
	target, receiver *ast.Node,
	member *ast.Symbol,
	name string,
	present bool,
) error {
	if member == nil || member.Flags&ast.SymbolFlagsOptional == 0 {
		return nil
	}
	if class := l.checker.GetTypeAtLocation(receiver); isClassInstance(class) && l.classSlot(class, name).holds {
		return nil
	}
	// A closed range type's Union (range_types.go) is a Union only because a NodeArray may stand for the object
	// it would be, so its optional field takes the road below, which judges every allocation reaching the write
	// by the checker's types alone, whatever the field is held as: tsc's setCommentRange writes
	// EmitNode.commentRange?: TextRange (#hae423v wave 2).
	if stored, _ := l.representation(
		l.checker.GetTypeOfSymbol(member),
	); stored == ir.Union && !l.rangeOnly(l.checker.GetTypeOfSymbol(member)) {
		return l.notYet(target, "writing a possibly absent optional own field")
	}
	if l.omittedOptionals[member.Name] && !present && !l.literalReceiverGivesField(receiver, name) {
		l.recordSlotWrite(slotWrite{
			part:     target,
			receiver: receiver,
			name:     name,
			opening:  "writing a possibly absent optional own field",
			written:  l.checker.GetTypeOfSymbol(member),
		})
	}
	return nil
}

// presentBeforeWrite is a write to object.name inside the then branch of an if that tested
// object.name !== undefined (or != null), the same spelling, directly or as a term of &&: a value was
// there, so the object has the slot.
func presentBeforeWrite(target *ast.Node) bool {
	spelled := accessPath(target)
	if spelled == "" {
		return false
	}
	for child, parent := target, target.Parent; parent != nil; child, parent = parent, parent.Parent {
		if parent.Kind == ast.KindFunctionDeclaration ||
			parent.Kind == ast.KindArrowFunction ||
			parent.Kind == ast.KindFunctionExpression ||
			parent.Kind == ast.KindMethodDeclaration {
			return false
		}
		if parent.Kind != ast.KindIfStatement || parent.AsIfStatement().ThenStatement != child {
			continue
		}
		if testsPresence(parent.AsIfStatement().Expression, spelled) {
			return true
		}
	}
	return false
}

func testsPresence(condition *ast.Node, spelled string) bool {
	condition = ast.SkipParentheses(condition)
	if condition.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := condition.AsBinaryExpression()
	switch binary.OperatorToken.Kind {
	case ast.KindAmpersandAmpersandToken:
		return testsPresence(binary.Left, spelled) || testsPresence(binary.Right, spelled)
	case ast.KindExclamationEqualsEqualsToken, ast.KindExclamationEqualsToken:
		left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
		absent := right.Kind == ast.KindUndefinedKeyword ||
			right.Kind == ast.KindNullKeyword ||
			(right.Kind == ast.KindIdentifier && right.Text() == "undefined")
		return absent && accessPath(left) == spelled
	}
	return false
}

// plainPropertyName is a literal member's name when it's spelled as an identifier, a string or a
// number, and "" for a computed name, which gives no field this can see.
func plainPropertyName(property *ast.Node) string {
	name := property.Name()
	if name == nil {
		return ""
	}
	switch name.Kind {
	case ast.KindIdentifier, ast.KindStringLiteral, ast.KindNumericLiteral:
		return name.Text()
	}
	return ""
}

// accessPath spells a chain of names (this.a.b, node.flow), and gives "" for anything else, which
// matches nothing.
func accessPath(node *ast.Node) string {
	node = ast.SkipParentheses(node)
	switch node.Kind {
	case ast.KindIdentifier:
		return node.Text()
	case ast.KindThisKeyword:
		return "this"
	case ast.KindPropertyAccessExpression:
		if inner := accessPath(node.AsPropertyAccessExpression().Expression); inner != "" {
			return inner + "." + node.AsPropertyAccessExpression().Name().Text()
		}
	}
	return ""
}

// literalReceiverGivesField is a write or read through a const whose initializer is an object literal
// naming the field: a write's slot is there (absentOptionalFieldWrite), and so is a read's field that's
// otherwise phantom.
func (l *lowering) literalReceiverGivesField(receiver *ast.Node, name string) bool {
	receiver = ast.SkipParentheses(receiver)
	if receiver.Kind != ast.KindIdentifier {
		return false
	}
	symbol := l.checker.GetSymbolAtLocation(receiver)
	if symbol == nil || symbol.ValueDeclaration == nil || symbol.ValueDeclaration.Kind != ast.KindVariableDeclaration {
		return false
	}
	declaration := symbol.ValueDeclaration
	if declaration.Parent == nil || declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
		return false
	}
	initializer := declaration.AsVariableDeclaration().Initializer
	if initializer == nil || ast.SkipParentheses(initializer).Kind != ast.KindObjectLiteralExpression {
		return false
	}
	for _, property := range ast.SkipParentheses(initializer).AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind != ast.KindSpreadAssignment && plainPropertyName(property) == name {
			return true
		}
	}
	return false
}

// noteOmittedOptionals finds every producer that can leave an optional property out and records the
// property's name. An object literal whose context types it leaves out the optional properties of that
// type it doesn't give; a spread counts as giving a property its source declares required. A context
// that's an intersection of object types is one object, whose optional properties the literal leaves out
// as an interface's (#krv1hgh). A decodeJson call leaves out every optional property of every type its
// schema reaches, whenever the text has no such key (#g2aj1pb).
func (l *lowering) noteOmittedOptionals(modules []*ast.SourceFile) {
	l.omittedOptionals = map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindObjectLiteralExpression:
			l.noteOmittedOptionalsOf(node)
		case ast.KindCallExpression:
			l.noteDecodedOptionals(node)
		case ast.KindClassDeclaration, ast.KindClassExpression:
			l.noteMergedClassOptionals(node)
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
}

// noteMergedClassOptionals records optional names that instances can leave out
// of their layout, including merged members without a known representation.
func (l *lowering) noteMergedClassOptionals(class *ast.Node) {
	symbol := l.checker.GetSymbolOfDeclaration(class)
	if symbol == nil {
		return
	}
	instance := l.checker.GetDeclaredTypeOfSymbol(symbol)
	if instance == nil {
		return
	}
	for _, property := range l.checker.GetPropertiesOfType(instance) {
		if property.Flags&ast.SymbolFlagsOptional != 0 && !l.classSlot(instance, property.Name).holds {
			l.omittedOptionals[property.Name] = true
		}
	}
}

func (l *lowering) noteOmittedOptionalsOf(literal *ast.Node) {
	contextual := l.slotType(literal)
	if contextual == nil {
		return
	}
	given := map[string]bool{}
	var spreads []*checker.Type
	for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			spreads = append(spreads, l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression))
			continue
		}
		if name := plainPropertyName(property); name != "" {
			given[name] = true
		}
	}
	members := []*checker.Type{contextual}
	if contextual.Flags()&checker.TypeFlagsUnion != 0 {
		members = contextual.Types()
	}
	for _, member := range members {
		if member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
			continue
		}
		for _, property := range l.checker.GetPropertiesOfType(member) {
			if property.Flags&ast.SymbolFlagsOptional == 0 || given[property.Name] {
				continue
			}
			spread := false
			for _, source := range spreads {
				if inside := l.checker.GetPropertyOfType(
					source,
					property.Name,
				); inside != nil && inside.Flags&ast.SymbolFlagsOptional == 0 {
					spread = true
				}
			}
			if !spread {
				l.omittedOptionals[property.Name] = true
			}
		}
	}
}

// noteDecodedOptionals records, for a decodeJson call, every optional property of every type its target
// reaches: through fields, array and tuple elements, and union and intersection members. A decoded object
// holds only the keys its text has, so each is one a decoded object can leave out. The walk reads types
// only, never the schema (jsonDecodeSchema interns constants as it builds), and a type it can't decode is
// left to the call's own refusal.
func (l *lowering) noteDecodedOptionals(node *ast.Node) {
	call := node.AsCallExpression()
	if !l.isPreludeFunction(call.Expression, "decodeJson") ||
		call.TypeArguments == nil ||
		len(call.TypeArguments.Nodes) != 1 {
		return
	}
	seen := map[*checker.Type]bool{}
	var walk func(*checker.Type)
	walk = func(proven *checker.Type) {
		if proven == nil || seen[proven] {
			return
		}
		seen[proven] = true
		if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
			for _, member := range proven.Types() {
				walk(member)
			}
			return
		}
		if proven.Flags()&checker.TypeFlagsObject == 0 {
			return
		}
		if l.isArrayType(proven) || checker.IsTupleType(proven) {
			for _, element := range l.checker.GetTypeArguments(proven) {
				walk(element)
			}
			return
		}
		for _, property := range l.checker.GetPropertiesOfType(proven) {
			if property.Flags&ast.SymbolFlagsOptional != 0 {
				l.omittedOptionals[property.Name] = true
			}
			walk(l.checker.GetTypeOfSymbol(property))
		}
	}
	walk(l.checker.GetTypeFromTypeNode(call.TypeArguments.Nodes[0]))
}

// updateProperty lowers object.name op= value, and object.name++ and -- (a nil value, a step of 1).
// JavaScript evaluates the object once, reads the field, then evaluates the value: a variable may be
// read twice, since nothing runs between the two reads, and anything else is held in a local of its
// own for the statement, so make().count++ makes one object.
func (l *lowering) updateProperty(
	node *ast.Node,
	target *ast.Node,
	operator ast.Kind,
	valueNode *ast.Node,
) ([]ir.Statement, error) {
	if absentOptionalWriteError := l.absentOptionalWrite(target); absentOptionalWriteError != nil {
		return nil, absentOptionalWriteError
	}
	if foreignUpdatePropertyError := l.foreignUpdateProperty(target); foreignUpdatePropertyError != nil {
		return nil, foreignUpdatePropertyError
	}
	object, expressionError := l.expression(target.AsPropertyAccessExpression().Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if object.Type() != ir.Object {
		return nil, l.notYet(target, "assigning a field of a "+typeName(object.Type()))
	}
	of, typeOfError := l.typeOf(target)
	if typeOfError != nil {
		return nil, typeOfError
	}
	object = l.privateStaticReceiver(target.Name(), object, false)
	statements := []ir.Statement{}
	field := l.checker.GetSymbolAtLocation(target.Name())
	_, isRead := object.(ir.Read)
	if !isRead || (field != nil && accessorSymbol(field)) {
		held := len(l.result.Locals)
		l.result.Locals = append(l.result.Locals, ir.Local{Name: "object", Type: ir.Object, Function: l.functionIndex})
		l.noteLocal(
			held,
			l.concrete(l.checker.GetTypeAtLocation(target.AsPropertyAccessExpression().Expression)),
			target,
		)
		statements = append(statements, ir.Declare{Local: held, Value: object})
		object = ir.Read{Local: held, Of: ir.Object}
	}
	value := ir.Expression(ir.NumberConstant{Value: 1})
	if valueNode != nil {
		if value, expressionError = l.expression(valueNode); expressionError != nil {
			return nil, expressionError
		}
	}
	name := l.fieldName(target.Name())
	current := l.readObjectField(target, ir.Property{Object: object, Name: name, Of: of, Class: l.classOf(target)})
	if operator == ast.KindPlusToken && valueNode != nil {
		current, value = l.spelled(target, current), l.spelled(valueNode, value)
	}
	updated, combineError := l.combine(node, operator, current, value)
	if combineError != nil {
		return nil, combineError
	}
	statements = append(statements, ir.SetProperty{
		Object:             object,
		Name:               name,
		Value:              updated,
		Class:              l.classOf(target),
		Site:               l.writeSite(target.AsPropertyAccessExpression().Expression),
		ViewReceiverTypeID: l.viewWriteReceiverTypeID(target, target.AsPropertyAccessExpression().Expression, name),
	})
	if len(statements) == 1 {
		return statements, nil
	}
	return []ir.Statement{ir.Block{Body: statements}}, nil
}

// classOf is, for an access to a class's field, that class's constructor plus one, and 0 for any other
// access, so the emitter can find the field where the class's layout puts it. Only a class without
// type parameters, already lowered, is looked up: one with them has a layout per instantiation, and
// looking up never lowers a class, so a program that compiled before can't stop compiling here.
func (l *lowering) classOf(access *ast.Node) int {
	return l.classOfField(l.checker.GetSymbolAtLocation(access.Name()))
}

// classOfField is classOf for the field's symbol, nil for none, so a write that names its field by a
// computed key finds it where the class's layout puts it as a named access does.
func (l *lowering) classOfField(field *ast.Symbol) int {
	if field == nil ||
		len(field.Declarations) != 1 ||
		(field.Declarations[0].Kind != ast.KindPropertyDeclaration && !parameterProperty(field.Declarations[0])) {
		return 0
	}
	if ast.HasSyntacticModifier(field.Declarations[0], ast.ModifierFlagsStatic) {
		return 0
	}
	class := field.Declarations[0].Parent
	if parameterProperty(field.Declarations[0]) {
		class = class.Parent
	}
	if class == nil || class.Kind != ast.KindClassDeclaration || len(class.TypeParameters()) > 0 {
		return 0
	}
	if lowered, isLowered := l.instances[l.classInstanceKey(class, nil)]; isLowered {
		return lowered.constructor + 1
	}
	return 0
}

func nodesOf(list *ast.NodeList) []*ast.Node {
	if list == nil {
		return nil
	}
	return list.Nodes
}

// lastFieldAssignment is where, in the constructor body, every field without an initializer has
// been assigned: the end of the latest of their first assignments, each a statement of the body
// itself, which run in order and unconditionally. A field first assigned anywhere else (in a branch,
// a loop or a closure) is set by no point the body can be sure of, so it's the body's end; 0 when
// there are no such fields. Before that point, JavaScript reads an unset field as undefined, which a
// field of number or string can't hold: the checker proves the constructor itself never reads one,
// but not a method it calls, nor anything it hands this to (useOfThis).
func lastFieldAssignment(declaration *ast.Node, constructor *ast.Node) int {
	unset := map[string]bool{}
	for _, member := range declaration.Members() {
		if member.Kind == ast.KindPropertyDeclaration &&
			member.AsPropertyDeclaration().Initializer == nil &&
			!(member.PostfixToken() != nil && member.PostfixToken().Kind == ast.KindExclamationToken) &&
			!ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			unset[member.Name().Text()] = true
		}
	}
	if len(unset) == 0 || constructor.Body() == nil {
		return 0
	}
	last := 0
	for _, statement := range constructor.Body().AsBlock().Statements.Nodes {
		if len(unset) == 0 {
			break
		}
		if statement.Kind != ast.KindExpressionStatement {
			continue
		}
		assignment := ast.SkipParentheses(statement.AsExpressionStatement().Expression)
		if assignment.Kind != ast.KindBinaryExpression ||
			assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken {
			continue
		}
		target := ast.SkipParentheses(assignment.AsBinaryExpression().Left)
		if target.Kind == ast.KindPropertyAccessExpression &&
			ast.SkipParentheses(target.AsPropertyAccessExpression().Expression).Kind == ast.KindThisKeyword &&
			unset[target.Name().Text()] {
			delete(unset, target.Name().Text())
			last = statement.End()
		}
	}
	if len(unset) > 0 {
		return constructor.Body().End()
	}
	return last
}

// useOfThis refuses this, in a constructor before its last field is assigned, anywhere but as the
// object of a field it reads or writes: a method it calls, or a function it's handed to, could read a
// field not set yet.
func (l *lowering) useOfThis(node *ast.Node) error {
	if l.instance != nil && l.instance.unreadyThis[node] {
		return &Refused{
			Where: l.program.Where(node),
			What:  "this before super returns",
			Fix:   "call super(...) before using this",
		}
	}
	if l.instance != nil && l.instance.constructing && l.instance.hasDescendants {
		if parent := node.Parent; parent != nil && parent.Kind == ast.KindPropertyAccessExpression {
			if field := l.checker.GetSymbolAtLocation(
				parent.Name(),
			); field != nil && field.Flags&ast.SymbolFlagsProperty != 0 {
				return nil
			}
		}
		return &Refused{
			Where: l.program.Where(node),
			What:  "this escaping a base constructor before derived fields are initialized",
			Fix:   "use this only to read or write initialized base fields; call methods and publish the object after construction",
		}
	}
	if l.unsetUntil == 0 || node.Pos() >= l.unsetUntil {
		return nil
	}
	if parent := node.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Expression == node {
		if field := l.checker.GetSymbolAtLocation(parent.Name()); field != nil &&
			len(field.Declarations) > 0 &&
			(field.Declarations[0].Kind == ast.KindPropertyDeclaration || parameterProperty(field.Declarations[0])) {
			return nil
		}
	}
	return &Refused{
		Where: l.program.Where(node),
		What:  "this escaping a constructor before every field is set (stored, passed, or a method called on it, which could read a field that holds undefined while its type says otherwise)",
		Fix:   "assign every field first, then use this",
	}
}

// The checker owns type identity, including recursive structural types. Reuse the
// first representative's key rather than treating a fresh checker object as a new type.
//
//go:linkname identicalTypes github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).isTypeIdenticalTo
func identicalTypes(checker *checker.Checker, source, target *checker.Type) bool

// The checker's own test of a generic object type, for the cycle finder's relation for selection
// (shared_allocation.go's allocationPlain, #nxb3xh1 head 6): for an object type, a generic mapped type (its
// constraint a generic index type, or its as clause generic past the iteration type) or a tuple with a variadic
// element (getGenericObjectFlags). Kept beside identicalTypes, the checker's identity, as lower's links to the
// checker's own judgments of a type.
//
//go:linkname allocationGeneric github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).isGenericObjectType
func allocationGeneric(checker *checker.Checker, proven *checker.Type) bool

func (l *lowering) classKeyPrefix(declaration *ast.Node) string {
	return l.program.Where(declaration) + ":" + declaration.Name().Text()
}

func (l *lowering) sameClassArguments(from, to []*checker.Type) bool {
	if len(from) != len(to) {
		return false
	}
	for index := range from {
		if !identicalTypes(l.checker, from[index], to[index]) {
			return false
		}
	}
	return true
}

func (l *lowering) classInstanceKey(declaration *ast.Node, arguments []*checker.Type) string {
	prefix := l.classKeyPrefix(declaration)
	key := prefix
	for _, argument := range arguments {
		key += "," + l.genericTypeKey(argument)
	}
	return key
}

func (l *lowering) classKeyMatches(key string, declaration *ast.Node) bool {
	prefix := l.classKeyPrefix(declaration)
	return key == prefix || strings.HasPrefix(key, prefix+",")
}
