package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// The symbol slot has a reserved spelling only in IR. Source string fields may not use it.
const iteratorSlot = "__adamic_symbol_iterator"

func (lowering *lowering) symbolIterator(node *ast.Node) bool {
	member := ast.SkipParentheses(node)
	return member.Kind == ast.KindPropertyAccessExpression &&
		member.Name().Text() == "iterator" &&
		lowering.isLibraryGlobal(member.AsPropertyAccessExpression().Expression, "Symbol")
}

func (lowering *lowering) methodName(node *ast.Node) (string, bool) {
	name := node.Name()
	if name == nil {
		return "", false
	}
	if ast.IsIdentifier(name) || name.Kind == ast.KindStringLiteral {
		return name.Text(), name.Text() != iteratorSlot
	}
	if name.Kind == ast.KindComputedPropertyName {
		if text, known := constantStringKey(name.AsComputedPropertyName().Expression); known {
			return text, text != iteratorSlot
		}
	}
	if name.Kind == ast.KindComputedPropertyName && lowering.symbolIterator(name.AsComputedPropertyName().Expression) {
		return iteratorSlot, true
	}
	return "", false
}

func (lowering *lowering) iteratorMember(proven *checker.Type) *ast.Symbol {
	for _, member := range lowering.checker.GetPropertiesOfType(lowering.concrete(proven)) {
		for _, root := range lowering.checker.GetRootSymbols(member) {
			for _, declaration := range root.Declarations() {
				if name, known := lowering.methodName(
					declaration,
				); known && name == iteratorSlot && !load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
					return member
				}
			}
		}
	}
	return nil
}

// Literal methods receive this as an argument, rather than capturing their owner. Their ordinary
// lexical captures still use the existing cycle analysis and reference-counted closure environment.
func (lowering *lowering) objectMethod(node *ast.Node) (ir.Expression, error) {
	index := len(lowering.result.Functions)
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: "object_method", Closure: true, Receiver: true},
	)
	this := lowering.iterationLocal("this", ir.Object, index)
	lowering.noteLocal(this, lowering.checker.GetTypeAtLocation(node.Parent), node)
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: lowering.checker.GetTypeAtLocation(node), function: index, node: node},
	)
	lowering.closures = append(lowering.closures, index)
	lowerFunctionError := lowering.lowerFunction(index, node, this)
	lowering.closures = lowering.closures[:len(lowering.closures)-1]
	if lowerFunctionError != nil {
		return nil, lowerFunctionError
	}
	return ir.MakeClosure{Function: index}, nil
}

func (lowering *lowering) iterationLocal(name string, of ir.Type, function int) int {
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: name, Type: of, Function: function})
	return local
}

// memberReceiver rejects erased method origins: a class method, a literal method and an arrow
// field have different calling conventions, which a bare structural interface does not preserve.
func (lowering *lowering) memberReceiver(where *ast.Node, member *ast.Symbol) (bool, error) {
	if member == nil || member.Flags()&ast.SymbolFlagsOptional != 0 {
		return false, lowering.notYet(where, "an optional iterator method (runtime method presence is not represented)")
	}
	convention := -1
	for _, root := range lowering.checker.GetRootSymbols(member) {
		for _, declaration := range root.Declarations() {
			current := 0
			switch declaration.Kind {
			case ast.KindMethodDeclaration:
				current = 1
			case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment, ast.KindPropertyDeclaration:
				if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAmbient) {
					return false, lowering.notYet(where, "a declared iterator method with no runtime field")
				}
			default:
				return false, lowering.notYet(
					where,
					"an iterator method whose concrete origin is erased by a structural signature",
				)
			}
			if convention >= 0 && convention != current {
				return false, lowering.notYet(where, "iterator methods with mixed receiver conventions")
			}
			convention = current
		}
	}
	if convention < 0 {
		return false, lowering.notYet(where, "an iterator method without a concrete declaration")
	}
	return convention == 1, nil
}

func (lowering *lowering) memberFunction(
	where *ast.Node,
	proven *checker.Type,
	value ir.Expression,
	member *ast.Symbol,
) (ir.Expression, bool, int, error) {
	receiver, memberReceiverError := lowering.memberReceiver(where, member)
	if memberReceiverError != nil {
		return nil, false, -1, memberReceiverError
	}
	for _, root := range lowering.checker.GetRootSymbols(member) {
		for _, declaration := range root.Declarations() {
			if declaration.Kind == ast.KindMethodDeclaration && declaration.Parent.Kind == ast.KindClassDeclaration {
				if !isClassInstance(lowering.concrete(proven)) {
					return nil, false, -1, lowering.notYet(
						where,
						"a class iterator method through a structural object view",
					)
				}
				class := lowering.classes[lowering.symbol(declaration.Parent.Name())]
				if class == nil {
					return nil, false, -1, lowering.notYet(where, "an iterator class not declared in this program")
				}
				instance, instantiateError := lowering.instantiate(class, proven, where)
				if instantiateError != nil {
					return nil, false, -1, instantiateError
				}
				return nil, true, instance.methods[lowering.methodKey(declaration, instance.class)], nil
			}
		}
	}
	name := member.Name()
	for _, root := range lowering.checker.GetRootSymbols(member) {
		for _, declaration := range root.Declarations() {
			if key, known := lowering.methodName(declaration); known {
				name = key
			}
		}
	}
	return ir.Property{Object: value, Name: name, Of: ir.Closure}, receiver, -1, nil
}

func invokeMember(
	function ir.Expression,
	receiver bool,
	direct int,
	value ir.Expression,
	arguments []ir.Expression,
	returns ir.Type,
) ir.Expression {
	passed := arguments
	if receiver {
		passed = append([]ir.Expression{value}, arguments...)
	}
	if direct >= 0 {
		return ir.Call{Function: direct, Arguments: passed, Returns: returns}
	}
	return ir.CallClosure{Closure: function, Arguments: passed, Returns: returns}
}

func (lowering *lowering) memberResult(where *ast.Node, member *ast.Symbol) (*checker.Type, error) {
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeOfSymbol(member),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 || len(signatures[0].Parameters()) != 0 {
		return nil, lowering.notYet(where, "an iterator protocol method with arguments or overloads")
	}
	result := lowering.concrete(lowering.checker.GetReturnTypeOfSignature(signatures[0]))
	if of, known := lowering.representation(result); !known || of != ir.Object || lowering.includesUndefined(result) {
		return nil, lowering.notYet(where, "an iterator protocol method that does not return a represented object")
	}
	return result, nil
}

type iterationPlan struct {
	source, iterator, step *checker.Type
	entry, next, close     *ast.Symbol
	element                ir.Type
}

func (lowering *lowering) planIteration(where *ast.Node) (*iterationPlan, error) {
	if _, isGenerator, generatorCalleeError := lowering.generatorCallee(where); generatorCalleeError != nil {
		return nil, generatorCalleeError
	} else if isGenerator {
		// Destructuring a generator's call isn't built; a for-of, a spread and Array.from route one by
		// origin before they plan (forOf, iterated, arrayFrom), so only destructuring reaches here.
		return nil, lowering.generatorNotYet(where, "consumed by destructuring")
	}
	source := lowering.concrete(lowering.checker.GetTypeAtLocation(where))
	entry := lowering.iteratorMember(source)
	if entry == nil {
		return nil, nil
	}
	if of, known := lowering.representation(source); !known || of != ir.Object || lowering.includesUndefined(source) {
		return nil, lowering.notYet(where, "a custom iterable without a present object representation")
	}
	if _, memberReceiverError := lowering.memberReceiver(where, entry); memberReceiverError != nil {
		return nil, memberReceiverError
	}
	iterator, memberResultError := lowering.memberResult(where, entry)
	if memberResultError != nil {
		return nil, memberResultError
	}
	next := lowering.checker.GetPropertyOfType(iterator, "next")
	if _, memberReceiverError := lowering.memberReceiver(where, next); memberReceiverError != nil {
		return nil, memberReceiverError
	}
	step, memberResultError := lowering.memberResult(where, next)
	if memberResultError != nil {
		return nil, memberResultError
	}
	done := lowering.checker.GetPropertyOfType(step, "done")
	if done == nil || done.Flags()&ast.SymbolFlagsOptional != 0 {
		return nil, lowering.notYet(where, "an iterator result without a required boolean done field")
	}
	if of, known := lowering.representation(lowering.checker.GetTypeOfSymbol(done)); !known || of != ir.Boolean {
		return nil, lowering.notYet(where, "an iterator result whose done is not a boolean")
	}
	value := lowering.checker.GetPropertyOfType(step, "value")
	if value == nil || value.Flags()&ast.SymbolFlagsOptional != 0 {
		return nil, lowering.notYet(where, "an iterator result without a represented value field")
	}
	element, known := lowering.representation(lowering.checker.GetTypeOfSymbol(value))
	if !known || slotless(element) || element == ir.Weak {
		return nil, lowering.notYet(where, "an iterator result whose value has no single-slot representation")
	}
	close := lowering.checker.GetPropertyOfType(iterator, "return")
	if close != nil {
		if _, memberReceiverError := lowering.memberReceiver(where, close); memberReceiverError != nil {
			return nil, memberReceiverError
		}
		if _, memberResultError := lowering.memberResult(where, close); memberResultError != nil {
			return nil, memberResultError
		}
	}
	// A view which omits return must not hide a runtime close method. Method signatures themselves
	// are refused above, but a concrete literal can also be viewed as another concrete literal type.
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return nil, moduleOrderError
	}
	// Until protocol calls dispatch virtually, prove that a returned receiver cannot
	// override next/return or introduce a close method hidden by the return annotation.
	if lowering.iterationFactoryReturnsThis(entry) &&
		lowering.iteratorReceiverOverrides(modules, iterator, next, close) {
		members := []*ast.Symbol{next}
		if close != nil {
			members = append(members, close)
		}
		presence := close != nil
		if !lowering.iterationOrigin(where, members, &presence, 0) {
			return nil, &Refused{
				Where: lowering.program.Where(where),
				What:  "an iterator factory returning this whose runtime next or return can differ from its declared iterator type (adamic/iterator-receiver-origin)",
				Fix:   "return a separate iterator object with next and return closures; do not erase subclass protocol methods behind the base iterator return type",
			}
		}
	}
	sourceKnown := lowering.iterationOrigin(where, []*ast.Symbol{entry}, nil, 0)
	iteratorKnown := sourceKnown && lowering.iterationFactoryKnown(entry, next, close)
	if isClassInstance(source) &&
		len(lowering.checker.GetTypeArguments(source)) > 0 &&
		!lowering.knownIterationClass(where, source, 0) {
		return nil, lowering.notYet(where, "a generic iterable view without proven native type arguments")
	}
	if isClassInstance(iterator) &&
		len(lowering.checker.GetTypeArguments(iterator)) > 0 &&
		(!sourceKnown || !lowering.genericIteratorFactoryKnown(entry, source, iterator)) {
		return nil, lowering.notYet(where, "a generic iterator view without proven native type arguments")
	}

	var hazard error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if hazard != nil {
			return true
		}
		if node.Kind == ast.KindObjectLiteralExpression || node.Kind == ast.KindNewExpression {
			shape := lowering.checker.GetTypeAtLocation(node)
			if lowering.iterationShapeFits(shape, step) {
				for _, key := range []string{"done", "value"} {
					if field := lowering.checker.GetPropertyOfType(shape, key); field != nil {
						for _, declaration := range field.Declarations() {
							if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAmbient) {
								hazard = lowering.notYet(
									where,
									"an iterator result with declared fields absent at runtime",
								)
								return true
							}
						}
					}
				}
			}
			if !sourceKnown && lowering.iterationShapeFits(shape, source) {
				actual := lowering.iteratorMember(shape)
				if actual == nil || memberConvention(actual) != memberConvention(entry) {
					hazard = lowering.notYet(where, "an iterable view that erases its method receiver convention")
					return true
				}
			}
			if !iteratorKnown && lowering.iterationShapeFits(shape, iterator) {
				actual := lowering.checker.GetPropertyOfType(shape, "next")
				if memberConvention(actual) != memberConvention(next) {
					hazard = lowering.notYet(where, "an iterator view that erases its method receiver convention")
					return true
				}
				actualClose := lowering.checker.GetPropertyOfType(shape, "return")
				if close != nil && memberConvention(actualClose) != memberConvention(close) {
					hazard = lowering.notYet(where, "an iterator view that erases its return receiver convention")
					return true
				}
			}
			if node.Kind == ast.KindObjectLiteralExpression {
				for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
					if property.Kind == ast.KindSpreadAssignment &&
						(lowering.iterationShapeFits(shape, iterator) || lowering.iterationShapeFits(shape, source)) {
						hazard = lowering.notYet(
							where,
							"an iterator built by object spread (own method presence is not proved)",
						)
						return true
					}
				}
			}
			if !iteratorKnown &&
				lowering.iterationShapeFits(shape, iterator) &&
				(lowering.checker.GetPropertyOfType(shape, "return") != nil) != (close != nil) {
				hazard = lowering.notYet(where, "an iterator view that can hide a return method")
				return true
			}
		}
		if node.Kind == ast.KindBinaryExpression &&
			node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
			target := ast.SkipParentheses(node.AsBinaryExpression().Left)
			if target.Kind == ast.KindPropertyAccessExpression {
				access := target.AsPropertyAccessExpression()
				key := access.Name().Text()
				targetType := lowering.checker.GetTypeAtLocation(access.Expression)
				if (key == "next" || key == "return") && (lowering.checker.IsTypeAssignableTo(iterator, targetType) ||
					lowering.checker.IsTypeAssignableTo(targetType, iterator)) {
					hazard = lowering.notYet(where, "replacing an iterator protocol method at runtime")
					return true
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	if hazard != nil {
		return nil, hazard
	}
	return &iterationPlan{
		source:   source,
		iterator: iterator,
		step:     step,
		entry:    entry,
		next:     next,
		close:    close,
		element:  element,
	}, nil
}

type iterationState struct {
	plan     *iterationPlan
	iterator ir.Expression
	next     ir.Expression
	receiver bool
	direct   int
	active   int
}

func (lowering *lowering) startIteration(
	where *ast.Node,
	plan *iterationPlan,
	source ir.Expression,
) ([]ir.Statement, *iterationState, error) {
	function, receiver, direct, memberFunctionError := lowering.memberFunction(where, plan.source, source, plan.entry)
	if memberFunctionError != nil {
		return nil, nil, memberFunctionError
	}
	iterator := lowering.iterationLocal("iterator", ir.Object, lowering.functionIndex)
	active := lowering.iterationLocal("iterator_close_needed", ir.Boolean, lowering.functionIndex)
	read := ir.Read{Local: iterator, Of: ir.Object}
	statements := []ir.Statement{
		ir.Declare{Local: iterator, Value: invokeMember(function, receiver, direct, source, nil, ir.Object)},
		ir.Declare{Local: active, Value: ir.BooleanConstant{Value: false}},
	}
	next, receiver, direct, memberFunctionError := lowering.memberFunction(where, plan.iterator, read, plan.next)
	if memberFunctionError != nil {
		return nil, nil, memberFunctionError
	}
	if direct < 0 {
		cached := lowering.iterationLocal("iterator_next", ir.Closure, lowering.functionIndex)
		statements = append(statements, ir.Declare{Local: cached, Value: next})
		next = ir.Read{Local: cached, Of: ir.Closure}
	}
	return statements, &iterationState{
		plan:     plan,
		iterator: read,
		next:     next,
		receiver: receiver,
		direct:   direct,
		active:   active,
	}, nil
}

func (lowering *lowering) iterationStep(state *iterationState) ([]ir.Statement, ir.Expression) {
	step := lowering.iterationLocal("iterator_result", ir.Object, lowering.functionIndex)
	read := ir.Read{Local: step, Of: ir.Object}
	statements := []ir.Statement{
		ir.Assign{Local: state.active, Value: ir.BooleanConstant{Value: false}},
		ir.Declare{
			Local: step,
			Value: invokeMember(state.next, state.receiver, state.direct, state.iterator, nil, ir.Object),
		},
		ir.If{Condition: ir.Property{Object: read, Name: "done", Of: ir.Boolean}, Then: []ir.Statement{ir.Break{}}},
	}
	value := ir.Property{Object: read, Name: "value", Of: state.plan.element}
	return statements, value
}

// IteratorClose preserves an incoming throw even if return throws. Break and return instead let
// that close failure replace their completion. The active flag excludes exhaustion and next errors.
func (lowering *lowering) closeIteration(
	where *ast.Node,
	state *iterationState,
	body []ir.Statement,
) ([]ir.Statement, error) {
	if state.plan.close == nil {
		return body, nil
	}
	function, receiver, direct, memberFunctionError := lowering.memberFunction(
		where,
		state.plan.iterator,
		state.iterator,
		state.plan.close,
	)
	if memberFunctionError != nil {
		return nil, memberFunctionError
	}
	close := []ir.Statement{
		ir.Evaluate{Value: invokeMember(function, receiver, direct, state.iterator, nil, ir.Object)},
	}
	thrown := lowering.iterationLocal("iterator_pending_throw", ir.Boolean, lowering.functionIndex)
	caught := lowering.iterationLocal("iterator_error", ir.Object, lowering.functionIndex)
	// Distinct branches need distinct statement identities for flow analysis and tracing.
	cleanup := ir.If{Condition: ir.Read{Local: state.active, Of: ir.Boolean}, Then: []ir.Statement{
		ir.If{
			Condition: ir.Read{Local: thrown, Of: ir.Boolean},
			Then:      []ir.Statement{ir.Try{Body: close, HasCatch: true, CatchLocal: -1}},
			Else:      append([]ir.Statement{}, close...),
		},
	}}
	guarded := ir.Try{Body: body, HasCatch: true, CatchLocal: caught, Catch: []ir.Statement{
		ir.Assign{Local: thrown, Value: ir.BooleanConstant{Value: true}},
		ir.Throw{Value: ir.Read{Local: caught, Of: ir.Object}},
	}, HasFinally: true, Finally: []ir.Statement{cleanup}}
	lowering.tries = append(lowering.tries, tryRecord{node: where, body: body})
	return []ir.Statement{ir.Declare{Local: thrown, Value: ir.BooleanConstant{Value: false}}, guarded}, nil
}

func (lowering *lowering) forOfUser(node *ast.Node, plan *iterationPlan, name *ast.Node) ([]ir.Statement, error) {
	var suspends ast.Visitor
	suspends = func(child *ast.Node) bool {
		if ast.IsFunctionLike(child) {
			return false
		}
		return child.Kind == ast.KindAwaitExpression || child.ForEachChild(suspends)
	}
	if (lowering.function != nil && lowering.function.Suspends()) || suspends(node) {
		return nil, lowering.notYet(node, "async for-of over a user iterator")
	}
	source, expressionError := lowering.expression(node.AsForInOrOfStatement().Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	held := lowering.iterationLocal("iterable", ir.Object, lowering.functionIndex)
	read := ir.Read{Local: held, Of: ir.Object}
	setup, state, startIterationError := lowering.startIteration(node, plan, read)
	if startIterationError != nil {
		return nil, startIterationError
	}
	step, value := lowering.iterationStep(state)
	if ast.IsIdentifier(name) {
		local, declareLocalError := lowering.declareLocal(name)
		if declareLocalError != nil {
			return nil, declareLocalError
		}
		if lowering.result.Locals[local].Type != plan.element {
			return nil, lowering.notYet(name, "an iteration variable with a different value representation")
		}
		step = append(step, ir.Declare{Local: local, Value: value})
	} else {
		for _, binding := range name.AsBindingPattern().Elements.Nodes {
			if binding.Kind == ast.KindBindingElement && binding.AsBindingElement().Initializer != nil {
				// A default runs while the step is bound, before state.active is set, so one that throws
				// would leave the iterator unclosed where JavaScript closes it.
				return nil, lowering.notYet(binding, "a destructuring default in a for-of over an iterator")
			}
		}
		valueType := lowering.checker.GetTypeOfSymbol(lowering.checker.GetPropertyOfType(plan.step, "value"))
		heldValue := lowering.iterationLocal("iteration_value", plan.element, lowering.functionIndex)
		bound, destructureFromError := lowering.destructureFrom(name, valueType, plan.element, heldValue)
		if destructureFromError != nil {
			return nil, destructureFromError
		}
		step = append(step, ir.Declare{Local: heldValue, Value: value})
		step = append(step, bound...)
	}
	body, statementError := lowering.statement(node.AsForInOrOfStatement().Statement)
	if statementError != nil {
		return nil, statementError
	}
	step = append(step, ir.Assign{Local: state.active, Value: ir.BooleanConstant{Value: true}})
	step = append(step, body...)
	loop := ir.Loop{
		Condition: ir.BooleanConstant{Value: true},
		Body:      step,
		Update:    []ir.Statement{ir.Assign{Local: state.active, Value: ir.BooleanConstant{Value: false}}},
	}
	guarded, closeIterationError := lowering.closeIteration(node, state, []ir.Statement{loop})
	if closeIterationError != nil {
		return nil, closeIterationError
	}
	statements := append([]ir.Statement{ir.Declare{Local: held, Value: source}}, setup...)
	return []ir.Statement{ir.Block{Body: append(statements, guarded...)}}, nil
}

func (lowering *lowering) userMethodCall(node *ast.Node) (ir.Expression, bool, error) {
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	var receiverNode *ast.Node
	var member *ast.Symbol
	switch callee.Kind {
	case ast.KindElementAccessExpression:
		access := callee.AsElementAccessExpression()
		if !lowering.symbolIterator(access.ArgumentExpression) {
			return nil, false, nil
		}
		receiverNode = access.Expression
		member = lowering.iteratorMember(lowering.checker.GetTypeAtLocation(receiverNode))
		if member == nil {
			return nil, true, lowering.notYet(node, "an explicit Symbol.iterator call on a built-in value")
		}
	case ast.KindPropertyAccessExpression:
		member = lowering.checker.GetSymbolAtLocation(callee)
		if member == nil || !literalMethod(member) {
			return nil, false, nil
		}
		value, callClosureError := lowering.callClosure(node)
		return value, true, callClosureError
	default:
		return nil, false, nil
	}
	value, expressionError := lowering.expression(receiverNode)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments := []ir.Expression{value}
	for _, argument := range node.AsCallExpression().Arguments.Nodes {
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		arguments = append(arguments, lowered)
	}
	proven := lowering.checker.GetTypeAtLocation(node)
	result, known := lowering.representation(proven)
	void := proven.Flags()&(checker.TypeFlagsVoid|checker.TypeFlagsNever) != 0
	if void {
		result = 0
	}
	if (!known && !void) || slotless(result) {
		return nil, true, lowering.notYet(node, "a literal method call with an unrepresented result")
	}
	function := len(lowering.result.Functions)
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "invoke_method", Returns: result})
	parameters := []int{}
	for _, argument := range arguments {
		parameters = append(parameters, lowering.iterationLocal("argument", argument.Type(), function))
	}
	object := ir.Read{Local: parameters[0], Of: ir.Object}
	method, hasReceiver, direct, memberFunctionError := lowering.memberFunction(
		node,
		lowering.checker.GetTypeAtLocation(receiverNode),
		object,
		member,
	)
	if memberFunctionError != nil {
		return nil, true, memberFunctionError
	}
	passed := []ir.Expression{}
	for index, parameter := range parameters[1:] {
		passed = append(passed, ir.Read{Local: parameter, Of: arguments[index+1].Type()})
	}
	call := invokeMember(method, hasReceiver, direct, object, passed, result)
	body := []ir.Statement{ir.Return{Value: call}}
	if void {
		// A void method still runs with its receiver and arguments, but has no value to return.
		body = []ir.Statement{ir.Evaluate{Value: call}}
	}
	lowering.result.Functions[function] = ir.Function{
		Name:       "invoke_method",
		Returns:    result,
		Parameters: parameters,
		Body:       body,
	}
	return ir.Call{Function: function, Arguments: arguments, Returns: result}, true, nil
}
