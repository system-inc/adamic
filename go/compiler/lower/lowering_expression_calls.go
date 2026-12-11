package lower

import (
	"path/filepath"
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// call lowers a call to one of the module's functions, or to a function value.
func (lowering *lowering) call(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	lowering.noteOverloadCall(node)
	if overloadCertificateCallError := lowering.overloadCertificateCall(node); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if function, isNested := lowering.nestedGeneratorCallee(callee); isNested {
		// As a module generator's call below: its consumers lower it before this, and one passed
		// straight into a one-body function's Iterable<T> parameter goes in through IterableOf
		// (#qk8rztp S3a).
		if lowering.iterableArgument(node) {
			return lowering.iterableOfGenerator(node, function)
		}
		return nil, lowering.generatorNotYet(
			node,
			"whose generator is used other than by a for-of over its call or a call as a statement",
		)
	}
	if generatorInPlace(callee) {
		// A generator written in place and called (#qk8rztp S3b): its for-of and its call as a
		// statement lower it before this, and the one-read Iterable<T> parameter takes it here, as a
		// named generator's call. Any other use is a value no slot can hold yet, stopped before its
		// body is lowered.
		if !lowering.iterableArgument(node) {
			return nil, lowering.inPlaceNotYet(node)
		}
		function, inPlaceGeneratorError := lowering.inPlaceGenerator(callee)
		if inPlaceGeneratorError != nil {
			return nil, inPlaceGeneratorError
		}
		return lowering.iterableOfGenerator(node, function)
	}
	if direct := lowering.nestedSibling(callee); direct >= 0 {
		arguments := []ir.Expression{}
		for _, argument := range call.Arguments.Nodes {
			value, expressionError := lowering.expression(argument)
			if expressionError != nil {
				return nil, expressionError
			}
			position := len(arguments)
			if position < len(lowering.result.Functions[direct].Parameters) {
				value = fit(value, lowering.result.Locals[lowering.result.Functions[direct].Parameters[position]].Type)
			}
			arguments = append(arguments, value)
		}
		carrier := ir.Expression(ir.ClosureSelf{})
		if lowering.function.NestedParent != lowering.result.Functions[direct].NestedParent {
			// Anonymous captures have their own layout. Materialize a temporary carrier
			// for the target layout; do not capture a sibling's canonical function value.
			carrier = ir.MakeClosure{Function: direct}
		}
		// A nested overload set is called through its closure, so a narrow overload's result is checked
		// here, as a direct call's is in censusOverloadResult.
		return lowering.overloadResultCheck(node, ir.CallClosure{
			Closure:   carrier,
			Direct:    direct + 1,
			Arguments: arguments,
			Returns:   lowering.result.Functions[direct].Returns,
		})
	}
	qualified := lowering.namespaceMember(callee)
	if declaration, isGeneric := lowering.generics[lowering.symbol(
		callee,
	)]; (ast.IsIdentifier(callee) || qualified) && isGeneric {
		instance, instantiateFunctionError := lowering.instantiateFunction(node, declaration)
		if instantiateFunctionError != nil {
			return nil, instantiateFunctionError
		}
		if lowering.result.Functions[instance].Generator {
			// A generic generator's instance, called anywhere but by a consumer, stops as a
			// non-generic generator's call does below, and goes into an Iterable<T> parameter as
			// one does.
			if lowering.iterableArgument(node) {
				return lowering.iterableOfGenerator(node, instance)
			}
			return nil, lowering.generatorNotYet(
				node,
				"whose generator is used other than by a for-of over its call or a call as a statement",
			)
		}
		if lowering.result.Functions[instance].Closure {
			arguments := []ir.Expression{}
			for position, argument := range call.Arguments.Nodes {
				value, expressionError := lowering.expression(argument)
				if expressionError != nil {
					return nil, expressionError
				}
				if position < len(lowering.result.Functions[instance].Parameters) {
					value = fit(
						value,
						lowering.result.Locals[lowering.result.Functions[instance].Parameters[position]].Type,
					)
				}
				arguments = append(arguments, value)
			}
			value, overloadResultCheckError := lowering.overloadResultCheck(node, ir.CallClosure{
				Closure:   ir.MakeClosure{Function: instance},
				Arguments: arguments,
				Returns:   lowering.result.Functions[instance].Returns,
			})
			if overloadResultCheckError != nil {
				return nil, overloadResultCheckError
			}
			return lowering.namespaceReadyCall(callee, value), nil
		}
		value, callFunctionError := lowering.callFunction(call, instance)
		if callFunctionError == nil {
			value = lowering.namespaceReadyCall(callee, value)
		}
		return value, callFunctionError
	}
	function, isFunction := lowering.functions[lowering.symbol(callee)]
	if (!ast.IsIdentifier(callee) && !qualified) || !isFunction {
		if calleeType, _ := lowering.representation(
			lowering.checker.GetTypeAtLocation(callee),
		); calleeType == ir.Closure {
			return lowering.callClosure(node)
		}
		return nil, lowering.notYet(node, "a call to "+describe(callee))
	}
	if signatureTrapError := lowering.signatureTrap(node, lowering.symbol(callee)); signatureTrapError != nil {
		return nil, signatureTrapError
	}
	if lowering.result.Functions[function].Generator {
		// The two consumers that keep a generator to themselves lower its call before this, and one
		// passed straight into a one-body function's Iterable<T> parameter goes in through
		// IterableOf (#qk8rztp S2c-1); a generator anywhere else is a value no slot can hold yet.
		if lowering.iterableArgument(node) {
			return lowering.iterableOfGenerator(node, function)
		}
		return nil, lowering.generatorNotYet(
			node,
			"whose generator is used other than by a for-of over its call or a call as a statement",
		)
	}
	value, callFunctionError := lowering.callFunction(call, function)
	if callFunctionError == nil {
		value = lowering.namespaceReadyCall(callee, value)
	}
	return value, callFunctionError
}

// callFunction lowers a call's arguments, in order, and the call to function.
func (lowering *lowering) callFunction(call *ast.CallExpression, function int) (ir.Expression, error) {
	lowering.noteOverloadCall(call.AsNode())
	if overloadCertificateCallError := lowering.overloadCertificateCall(
		call.AsNode(),
	); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	if checkNeverArgumentsError := lowering.checkNeverArguments(call, function); checkNeverArgumentsError != nil {
		return nil, checkNeverArgumentsError
	}
	arguments, spread, callArgumentsForError := lowering.callArgumentsFor(call.Arguments.Nodes, call, function)
	if callArgumentsForError != nil {
		return nil, callArgumentsForError
	}
	lowering.fitCallArguments(function, arguments, spread)
	slots, rest := lowering.functionSlots(function)
	if spreadPackFitError := lowering.spreadPackFit(
		call.Arguments.Nodes,
		arguments,
		spread,
		0,
		slots,
		rest,
	); spreadPackFitError != nil {
		return nil, spreadPackFitError
	}
	return lowering.censusOverloadResult(call, ir.Call{
		Function:  function,
		Arguments: arguments,
		Spread:    spread,
		Returns:   lowering.result.Functions[function].Returns,
	})
}

// coalesce lowers value ?? fallback, and value ?? panic('why'), evaluating the right side only when
// the left is missing.
func (lowering *lowering) coalesce(node *ast.Node) (ir.Expression, error) {
	binary := node.AsBinaryExpression()
	value, expressionError := lowering.expression(binary.Left)
	if expressionError != nil {
		return nil, expressionError
	}
	// What ?? makes is the checker's: the left side's present members and the right side's, which
	// may be held differently (text ?? count is string | number, a Union).
	of, typeOfError := lowering.typeOf(node)
	if typeOfError != nil && lowering.placeholderReadOrigin(ast.SkipParentheses(binary.Left)) != "" {
		declared, known := lowering.representation(
			lowering.checker.GetNonNullableType(
				lowering.checker.GetTypeOfSymbol(lowering.symbol(ast.SkipParentheses(binary.Left))),
			),
		)
		fallback, fallbackKnown := lowering.representation(lowering.checker.GetTypeAtLocation(binary.Right))
		if known && fallbackKnown {
			of, typeOfError = declared, nil
			if declared != fallback {
				of = ir.Union
			}
		}
	}
	if typeOfError != nil {
		return nil, typeOfError
	}
	if present := value.Type(); !present.IsMaybe() && !present.IsReference() {
		// A value that can't be missing: ?? never runs its right side.
		return fit(value, of), nil
	}
	right := ast.SkipParentheses(binary.Right)
	if right.Kind == ast.KindCallExpression &&
		lowering.isPreludeFunction(right.AsCallExpression().Expression, "panic") &&
		len(right.AsCallExpression().Arguments.Nodes) == 1 {
		message, expressionError := lowering.expression(right.AsCallExpression().Arguments.Nodes[0])
		if expressionError != nil {
			return nil, expressionError
		}
		return ir.Coalesce{Value: value, Panic: message, Of: of}, nil
	}
	if lowering.isNever(binary.Right) {
		fallback, neverValueError := lowering.neverValue(binary.Right, of)
		if neverValueError != nil {
			return nil, neverValueError
		}
		return ir.Coalesce{Value: value, Fallback: fallback, Of: of}, nil
	}
	fallback, expressionError := lowering.expression(binary.Right)
	if expressionError != nil {
		return nil, expressionError
	}
	fallback = fit(fallback, of)
	if _, isUndefined := fallback.(ir.Undefined); fallback.Type() != of && !(isUndefined && of.IsReference()) {
		return nil, lowering.notYet(node, "?? whose sides have different types")
	}
	return ir.Coalesce{Value: value, Fallback: fallback, Of: of}, nil
}

// closure lowers an arrow function to a function of its own and the closure that captures it.
func (lowering *lowering) closure(node *ast.Node) (ir.Expression, error) {
	index := len(lowering.result.Functions)
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "closure", Closure: true})
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: lowering.concrete(lowering.checker.GetTypeAtLocation(node)), function: index, node: node},
	)
	if lowering.instance != nil {
		lowering.instance.templates = append(
			lowering.instance.templates,
			template{closure: index, proven: lowering.checker.GetTypeAtLocation(node), isClosure: true},
		)
	}
	lowering.closures = append(lowering.closures, index)
	lowerFunctionError := lowering.lowerFunction(index, node, -1)
	lowering.closures = lowering.closures[:len(lowering.closures)-1]
	if lowerFunctionError != nil {
		return nil, lowerFunctionError
	}
	return ir.MakeClosure{Function: index}, nil
}

// overloadSetValueStop stops an overload set read as a value. A call through the value resolves to
// the slot's own signature, never to an overload, so a narrow overload's result check would never
// run there (#z5d0jye, Compiler's must on 19ab1c58). functionValue asks it of a module-level set and
// nestedReference of a nested one, so both say the same words. A set with an unserved overload says that
// overload's words first, as its whole set's verdict, at the use (overloadSetStop, #4czdn4q).
func (lowering *lowering) overloadSetValueStop(node *ast.Node, symbol *ast.Symbol) error {
	if symbol == nil {
		return nil
	}
	if callbackOverloadSetStopError := lowering.callbackOverloadSetStop(
		node,
		symbol,
	); callbackOverloadSetStopError != nil {
		return callbackOverloadSetStopError
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindFunctionDeclaration &&
			declaration.Body() == nil &&
			lowering.censusImplementation(declaration) != nil {
			return lowering.notYet(node, "an overloaded function as a value")
		}
	}
	return nil
}

// functionValue makes one stable adapter per named function. It binds optional
// and rest parameters and forwards the original count, even though its ordinary
// parameters have been padded or collected before reaching the target.
func (lowering *lowering) functionValue(node *ast.Node, target int) (ir.Expression, error) {
	symbol := lowering.symbol(node)
	if node.Kind == ast.KindShorthandPropertyAssignment {
		symbol = lowering.checker.GetShorthandAssignmentValueSymbol(node)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = lowering.checker.GetAliasedSymbol(symbol)
		}
		symbol = lowering.checker.GetExportSymbolOfSymbol(symbol)
	}
	if overloadSetValueStopError := lowering.overloadSetValueStop(node, symbol); overloadSetValueStopError != nil {
		return nil, overloadSetValueStopError
	}
	if lowering.result.Functions[target].Generator {
		return nil, lowering.generatorNotYet(node, "used as a value")
	}
	if held, isMade := lowering.forwarders[target]; isMade {
		return ir.Read{Local: held, Of: ir.Closure}, nil
	}
	for _, parameter := range symbol.Declarations()[0].Parameters() {
		if parameter.Name().Text() == "this" {
			return nil, lowering.notYet(
				parameter,
				"a function with a this parameter used as a value; pass the receiver explicitly or use an arrow",
			)
		}
	}
	callee := lowering.result.Functions[target]
	if censusCallableSlotless(callee.Returns) {
		return nil, lowering.notYet(node, "a function value returning "+typeName(callee.Returns))
	}
	index := len(lowering.result.Functions)
	forwarder := ir.Function{
		SourceLength:      callee.SourceLength,
		Name:              callee.Name + "_value",
		Source:            callee.Source,
		Closure:           true,
		Returns:           callee.Returns,
		RestElement:       callee.RestElement,
		ForwardsArguments: target + 1,
	}
	forwarder.Source.Role = "value_adapter"
	forwarder.Source.Declaration = append(append([]string{}, callee.Source.Declaration...), "value_adapter")
	arguments := []ir.Expression{}
	for _, parameter := range callee.Parameters {
		declared := lowering.result.Locals[parameter]
		if censusCallableSlotless(declared.Type) {
			return nil, lowering.notYet(node, "a function value taking "+typeName(declared.Type))
		}
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: declared.Name, Type: declared.Type, Function: index},
		)
		forwarder.Parameters = append(forwarder.Parameters, local)
		arguments = append(arguments, ir.Read{Local: local, Of: declared.Type})
	}
	call := ir.Call{
		Function:     target,
		Arguments:    arguments,
		Returns:      callee.Returns,
		ForwardCount: true,
		RestPacked:   true,
	}
	if callee.Returns == 0 {
		forwarder.Body = []ir.Statement{ir.Evaluate{Value: call}}
	} else {
		forwarder.Body = []ir.Statement{ir.Return{Value: call}}
	}
	lowering.result.Functions = append(lowering.result.Functions, forwarder)
	// A checked predicate's value checks its own claim at every call through it (#vdt9f1q).
	checked, isChecked, checkedPredicateForwarderError := lowering.checkedPredicateForwarder(node, symbol, index, call)
	if checkedPredicateForwarderError != nil {
		return nil, checkedPredicateForwarderError
	}
	if isChecked {
		lowering.result.Functions[index].Body = checked
	}
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: lowering.concrete(lowering.checker.GetTypeAtLocation(node)), function: index, node: node},
	)
	// One function value for the function, made before anything runs and held by a global of its
	// own, so reading the function twice gives the same value, === as JavaScript's.
	held := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "value_adapter", Source: forwarder.Source, Type: ir.Closure, Global: true, Function: -1},
	)
	lowering.forwarderValues = append(
		lowering.forwarderValues,
		ir.Declare{Local: held, Value: ir.MakeClosure{Function: index}},
	)
	if lowering.forwarders == nil {
		lowering.forwarders = map[int]int{}
	}
	lowering.forwarders[target] = held
	return ir.Read{Local: held, Of: ir.Closure}, nil
}

// optionalCall refuses a call in an optional chain that no earlier lowering took: the receiver has to
// be evaluated once and tested before the call, and lowered as a plain call it ran the method on
// undefined. Before it's asked, optionalIntrinsic lowers a library method on an optional receiver,
// text?.trim(), keeping the receiver once and evaluating the call only when it's present, unless the
// chain continues past the call or an argument spreads; and optionalMethodCall lowers an optional
// method's object?.method?.(...) and object.method?.(...). Here, object?.method(...) on a method the
// program declares (a class's, an interface's, or a function value in a field) goes through the
// object's methods, which stop at undefined as JavaScript's chain does (optionalHostCall, ir.Property's
// Method). A call in a chain longer than one step is optionalChain's, which reaches here only with the
// chain guarded, where the call is a plain one. Anything else, a function value called directly as
// run?.() among them, is NotYet.
func (lowering *lowering) optionalCall(call *ast.Node) error {
	if !lowering.inOptionalChain(call) || lowering.isOptionalJoin(call) {
		return nil
	}
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if callee.Kind == ast.KindPropertyAccessExpression &&
		callee.AsPropertyAccessExpression().QuestionDotToken != nil &&
		call.AsCallExpression().QuestionDotToken == nil {
		if method := lowering.checker.GetSymbolAtLocation(callee); method != nil &&
			len(method.Declarations()) > 0 &&
			!load.IsLibrary(ast.GetSourceFileOfNode(method.Declarations()[0])) {
			return lowering.optionalHostCall(call, method)
		}
	}
	return lowering.notYet(call, optionalCallNotYet)
}

// callClosure lowers a call through a function value.
func (lowering *lowering) callClosure(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	lowering.noteOverloadCall(node)
	if overloadCertificateCallError := lowering.overloadCertificateCall(node); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	// In a guarded optional chain the callee is read where its object is there (lowering_optional_chain.go).
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.optionalChainOperandType(node.AsCallExpression().Expression),
		checker.SignatureKindCall,
	)
	if len(signatures) == 1 && lowering.censusNeverRestSignature(signatures[0]) {
		// never[] admits a zero-argument call in TypeScript. The erased slot does
		// not retain a source signature to prove its required arguments or `ABI`.
		return nil, lowering.notYet(node, "a call through an erased never-rest callable marker")
	}
	// A forEach through a collection view parameter keeps what its callback is, for the MapForEach it
	// becomes once a Map or a Set is proven to feed the parameter (lowering_collection_views.go, #8vcnjma).
	lowering.noteCollectionViewForEach(node)
	// A hand-driven `x.next()` over an Iterable view parameter: property lets its callee past the
	// library-member guard, and handNextView records the call for checkIterableViews to prove.
	hand := lowering.handDrivenNext(node)
	if hand && len(node.AsCallExpression().Arguments.Nodes) != 0 {
		return nil, lowering.notYet(node, "next(x) through a view, whose value is sent in (#qk8rztp S2c-2)")
	}
	if hand {
		lowering.handNext = node.AsCallExpression().Expression
	}
	// A nested overload set called by name resolves to its overload here and is checked, so its
	// callee alone passes nestedReference's value stop.
	enclosingCallee := lowering.nestedCallee
	lowering.nestedCallee = ast.SkipOuterExpressions(node.AsCallExpression().Expression, ast.OEKParentheses)
	closure, expressionError := lowering.expression(node.AsCallExpression().Expression)
	lowering.nestedCallee = enclosingCallee
	lowering.handNext = nil
	if expressionError != nil {
		return nil, expressionError
	}
	if hand {
		if handNextViewError := lowering.handNextView(node, closure); handNextViewError != nil {
			return nil, handNextViewError
		}
	}
	ownField := ast.SkipOuterExpressions(
		node.AsCallExpression().Expression,
		ast.OEKParentheses|ast.OEKAssertions,
	).Kind == ast.KindPropertyAccessExpression
	switch callee := closure.(type) {
	case ir.Property:
		// object.name(...) through an interface: the object may be a class's, whose methods aren't
		// fields (ir.Property's Method).
		callee.Method = true
		closure = callee
		member := ast.SkipParentheses(node.AsCallExpression().Expression)
		if ownField &&
			!callee.Optional &&
			member.Kind == ast.KindPropertyAccessExpression &&
			lowering.requiredStructuralMethod(member) {
			// The base name keeps the build path out of emitted products, as Program.Source does.
			// Files with the same base name, such as compiler/utilities.ts and services/utilities.ts, read alike.
			closure = ir.Defined{
				Value:   callee,
				Message: filepath.Base(lowering.program.Where(member)) + ": method " + callee.Name + " is absent",
			}
		}
	case ir.Defined:
		// The same call where the checker narrowed undefined out of an optional field, if (o.m) o.m():
		// defined (lowering_narrowed.go) checks the read, and the call keeps its object, so a host's method or
		// a literal method gets its receiver as JavaScript's does, where the plain road called the
		// value with none (#0bxc4jh). The check stays the Defined's own, made on what the object's
		// lookup finds, in its words (ir.MethodCallee). Only the call's own field read moves: an alias
		// (const f = o.m; if (f) f()) reads a variable, and a computed key, o['m'](), a read through
		// ?. (if (o?.m) o?.m(), whose missing object the Defined's check stops) or a Defined around
		// anything else keeps the plain road.
		if property, isProperty := callee.Value.(ir.Property); isProperty && !property.Optional && ownField {
			property.Method = true
			callee.Value = property
			closure = callee
		}
	case ir.Coalesce:
		// o.m!(): the non-null assertion's check (lowering_non_null.go) around the call's own field read, which
		// JavaScript runs as o.m(), with o as this. It moves as the Defined does, on the same terms,
		// and its check stays the assertion's own, its words and its panic, made on what the lookup
		// finds (ir.MethodCallee). A ?? panic(...) and an assertion around anything else keep the
		// plain road.
		if property, isProperty := callee.Value.(ir.Property); isProperty &&
			callee.Panic != nil &&
			callee.Fallback == nil &&
			!property.Optional &&
			ownField {
			property.Method = true
			callee.Value = property
			closure = callee
		}
	default:
		// Every other callee is a plain function value, called with no receiver.
	}
	arguments, spread, callArgumentsError := lowering.callArguments(node.AsCallExpression().Arguments.Nodes)
	if callArgumentsError != nil {
		return nil, callArgumentsError
	}
	// The native emitter packs a bare field's call through a checked callable view by the view's
	// signature, which has no spread; a narrowed one keeps the plain road's packing (callThrough).
	if property, ok := closure.(ir.Property); ok && property.ViewContract > 0 && len(spread) != 0 {
		contract := lowering.result.ViewContracts[property.ViewContract-1]
		if contract.Of == ir.Closure &&
			contract.Unsupported == "" &&
			(contract.Kind == ir.ViewUnion || contract.Kind == ir.ViewCallable) {
			return nil, lowering.notYet(node, "spread arguments through a checked callable view")
		}
	}
	var returns ir.Type
	if result := lowering.concrete(
		lowering.optionalChainResult(node),
	); result.Flags()&(checker.TypeFlagsVoid|checker.TypeFlagsNever) == 0 {
		var isKnown bool
		if returns, isKnown = lowering.representation(result); !isKnown {
			return nil, lowering.notYet(node, "a call returning "+lowering.checker.TypeToString(result))
		}
	}
	// Each argument is made what the function value takes: a number or undefined where it takes
	// number | undefined is packed as one.
	if signatures := lowering.checker.GetSignaturesOfType(
		lowering.optionalChainOperandType(node.AsCallExpression().Expression),
		checker.SignatureKindCall,
	); len(signatures) == 1 {
		parameters := signatures[0].Parameters()
		position := 0
		expanded := false
		for index := range arguments {
			if len(spread) > index && spread[index] {
				expanded = true
				continue
			}
			if len(parameters) == 0 {
				break
			}
			parameter := parameters[min(position, len(parameters)-1)]
			rest := len(parameter.Declarations()) > 0 &&
				parameter.Declarations()[0].Kind == ast.KindParameter &&
				parameter.Declarations()[0].AsParameterDeclaration().DotDotDotToken != nil
			proven := lowering.checker.GetTypeOfSymbol(parameter)
			if rest {
				// Only a reference has type arguments to read. The checker dereferences nil for a rest
				// parameter typed as anything else, a union of tuples or a type parameter (#egxccg8).
				if proven.Flags()&checker.TypeFlagsObject == 0 ||
					proven.ObjectFlags()&checker.ObjectFlagsReference == 0 {
					return nil, lowering.notYet(
						node,
						"a call through a function value whose rest parameter isn't an array",
					)
				}
				elements := lowering.checker.GetTypeArguments(proven)
				if len(elements) == 1 {
					proven = elements[0]
				}
			} else if expanded || position >= len(parameters) {
				position++
				continue
			}
			if takes, known := lowering.representation(proven); known {
				// The checker describes a defaulted parameter by its present type,
				// but its incoming slot must preserve undefined until the body runs.
				if !rest &&
					len(parameter.Declarations()) > 0 &&
					parameter.Declarations()[0].Kind == ast.KindParameter &&
					parameter.Declarations()[0].AsParameterDeclaration().Initializer != nil {
					takes = ir.Maybe(takes)
				}
				arguments[index] = fit(arguments[index], takes)
			}
			position++
		}
	}
	// A spread through a function value packs as a direct call's does, so it's fitted to the one
	// signature its fixed arguments are fitted by; with more than one there's no single slot to fit
	// to, and it stops (#p9zm9q5).
	if len(spread) != 0 {
		signatures := lowering.checker.GetSignaturesOfType(
			lowering.optionalChainOperandType(node.AsCallExpression().Expression),
			checker.SignatureKindCall,
		)
		if len(signatures) != 1 {
			return nil, lowering.notYet(
				node,
				"a call with a spread through a function value with more than one signature",
			)
		}
		slots, rest, signatureSlotsError := lowering.signatureSlots(node, signatures[0])
		if signatureSlotsError != nil {
			return nil, signatureSlotsError
		}
		if spreadPackFitError := lowering.spreadPackFit(
			node.AsCallExpression().Arguments.Nodes,
			arguments,
			spread,
			0,
			slots,
			rest,
		); spreadPackFitError != nil {
			return nil, spreadPackFitError
		}
	}
	for _, argument := range arguments {
		if censusCallableSlotless(argument.Type()) {
			return nil, lowering.notYet(node, "passing "+typeName(argument.Type())+" to a function value")
		}
	}
	if censusCallableSlotless(returns) {
		return nil, lowering.notYet(node, "a function value returning "+typeName(returns))
	}
	call := ir.CallClosure{
		Closure:   closure,
		Arguments: arguments,
		Spread:    spread,
		FunctionType: int(
			lowering.concrete(lowering.optionalChainOperandType(node.AsCallExpression().Expression)).Id(),
		),
		Returns:         returns,
		ArgumentTypeIds: lowering.argumentTypeIds(node.AsCallExpression().Arguments.Nodes),
	}
	if len(spread) != 0 {
		// Read last, from the arguments as they're packed (spreadPackFit's conversions among them), and
		// one list for both readers: checkClosureSpreadLayouts judges it and the emitter copies by it.
		call.Packs = lowering.spreadPacks(node.AsCallExpression().Arguments.Nodes, arguments, spread)
	}
	// A call through a checked function-type claim checks it (lowering_predicates_function_type.go).
	value, checkedFunctionTypeCallError := lowering.checkedFunctionTypeCall(node, closure, call)
	if checkedFunctionTypeCallError != nil {
		return nil, checkedFunctionTypeCallError
	}
	// Its layout packs for every target its function type admits, known once findCycles has filled
	// FunctionTypeTargets, so the spread is judged against those too then (checkClosureSpreadLayouts,
	// #wzr4atz).
	if len(spread) != 0 {
		lowering.closureSpreadSites = append(
			lowering.closureSpreadSites,
			closureSpreadSite{nodes: node.AsCallExpression().Arguments.Nodes, call: call},
		)
	}
	// A nested overload set that captures is called through its closure value, so a narrow overload's
	// result is checked here too.
	return lowering.overloadResultCheck(node, value)
}

// valueSlotStops is lowering's own judgment of a value seen as the slot it goes into, beside the refusal
// registry's: valueSlotTags, and valueSlotKeeps for a value held by reference. expression runs the two
// halves where it lowers the value, against the value's own slot. A write that can land under a slot it
// isn't lowered against, a computed-key record write under a declared property, runs both against that
// slot too (namedWriteStop, #b6m00y7), so one list of these checks serves both.
func (lowering *lowering) valueSlotStops(node *ast.Node, slot *checker.Type, reference bool) error {
	if valueSlotTagsError := lowering.valueSlotTags(node, slot); valueSlotTagsError != nil {
		return valueSlotTagsError
	}
	if reference {
		return lowering.valueSlotKeeps(node, slot)
	}
	return nil
}

// valueSlotTags is a value's null and undefined tags against the slot's, and an unknown view.
func (lowering *lowering) valueSlotTags(node *ast.Node, slot *checker.Type) error {
	if lowering.nullableObjectViewHazard(node, slot) {
		return lowering.notYet(
			node,
			"sharing nullable object storage with different null/undefined tags; copy values into tagged storage",
		)
	}
	if unknownElementViewError := lowering.unknownElementView(node, slot); unknownElementViewError != nil {
		return unknownElementViewError
	}
	return lowering.unknownView(node, lowering.checker.GetTypeAtLocation(node), slot)
}

// valueSlotKeeps is a value held by reference against the slot it goes into: a Buffer or Hash seen as
// another type, a host object's view (#8k12t4s), a weak or strong keep, a typed array's buffer and a
// tuple seen as an array. A literal is made as its slot, so it's never judged here.
func (lowering *lowering) valueSlotKeeps(node *ast.Node, slot *checker.Type) error {
	if literal := ast.SkipParentheses(
		node,
	).Kind; literal == ast.KindArrayLiteralExpression || literal == ast.KindObjectLiteralExpression {
		return nil
	}
	// The checker lets { v: Box } be seen as { v: Weak<Box> } and back, an array of Box as one of
	// Weak<Box>, and (x: Weak<Box>) => ... as (x: Box) => ...; but one keeps a handle where the
	// other keeps the target, so the same object, array or function can't be both. A tuple is held
	// as an object, so it can't be seen as an array either, here or anywhere inside. A literal is
	// made as the type it's written into, so it never differs.
	// A Buffer goes into a union slot only as nodeBufferSlotView says.
	if own := lowering.checker.GetTypeAtLocation(
		node,
	); !lowering.nodeBufferSlotView(own, slot) &&
		!lowering.nodeBufferReadArgument(node) &&
		!lowering.nodeFileSystemFileBufferArgument(node) {
		return lowering.notYet(node, "Buffer or Hash viewed as another object type (native host internal slots)")
	}
	// Any other host object may be seen through a type only as far as its registration names
	// the members that type reaches (#8k12t4s); Buffer and Hash are refused whole above.
	if own := lowering.checker.GetTypeAtLocation(
		node,
	); !lowering.nodeBufferType(lowering.present(own), "Buffer") &&
		!lowering.nodeBufferType(lowering.present(own), "Hash") {
		if reached := lowering.nodeHostViewAt(own, slot); reached != "" {
			return lowering.nodeHostViewRefusal(node, own, slot, reached)
		}
	}
	// A union holding a Buffer as itself goes only into its own type or another nodeBufferUnion. Seen as
	// unknown, {} or string | object, it could be narrowed by instanceof to a Uint8Array, whose slice
	// copies where the Buffer's shares (must 10). A slot reaching a member no host registration names
	// stops at the host view check above first. The keeping walk below asks the same of every pair
	// inside the value.
	if own := lowering.checker.GetTypeAtLocation(node); lowering.nodeBufferUnionSeenAs(own, slot) {
		return lowering.notYet(node, "Buffer or Hash viewed as another object type (native host internal slots)")
	}
	// A listed adapter's own callback literal is the one rest function that may meet a view hiding its
	// rest: only the adapter calls it, by its own signature (restAdapterCallback).
	keeps := lowering.sameKeeping
	if lowering.restAdapterCallback(node) {
		keeps = lowering.sameKeepingWalk
	}
	lowering.keptBufferUnionView = false
	if own := lowering.contextualGenericType(
		node,
		lowering.checker.GetTypeAtLocation(node),
	); !lowering.typedArraySetArgument(node) &&
		!lowering.nodeBufferReadArgument(node) &&
		!lowering.nodeFileSystemFileBufferArgument(node) &&
		!keeps(own, slot, map[[2]*checker.Type]bool{}) {
		if lowering.keptBufferUnionView {
			return lowering.notYet(node, "Buffer or Hash viewed as another object type (native host internal slots)")
		}
		if lowering.typedArrayKind(lowering.checker.GetNonNullableType(own)) != 0 {
			return lowering.notYet(
				node,
				"a typed array seen through a structural view that loses its buffer representation",
			)
		}
		if !lowering.restAdapterCallback(node) &&
			lowering.restHiddenWithin(own, slot, false, map[restHiddenPair]bool{}) {
			return lowering.notYet(node, "a rest function seen through a view that hides its rest isn't built yet: a "+
				lowering.checker.TypeToString(own)+
				" seen as a "+
				lowering.checker.TypeToString(slot))
		}
		if element, parameter, position, differs := lowering.restElementHeldOtherwise(own, slot); differs {
			elementName := lowering.checker.TypeToString(element)
			signature := lowering.checker.GetSignaturesOfType(lowering.present(own), checker.SignatureKindCall)[0]
			parameters := signature.Parameters()
			restType := lowering.checker.GetTypeOfSymbol(parameters[len(parameters)-1])
			restName := "values"
			viewSignature := lowering.checker.GetSignaturesOfType(lowering.present(slot), checker.SignatureKindCall)[0]
			if viewSignature.HasRestParameter() {
				viewParameters := viewSignature.Parameters()
				restName = viewParameters[len(viewParameters)-1].Name()
			}
			return lowering.notYet(node, "a "+
				lowering.checker.TypeToString(own)+
				" seen as a "+
				lowering.checker.TypeToString(slot)+
				", whose rest's element "+
				elementName+
				" is held otherwise than the "+
				lowering.checker.TypeToString(parameter)+
				" the view hands it at parameter "+
				strconv.Itoa(position+1)+
				" (give the view's rest that element, ..."+
				restName+
				": "+
				lowering.checker.TypeToString(restType)+
				", or declare the function's parameters one by one)")
		}
		if where, inside, viewed, split := lowering.callableBoxedSplit(own, slot); split {
			return lowering.notYet(node, "a "+
				lowering.checker.TypeToString(own)+
				" seen as a "+
				lowering.checker.TypeToString(slot)+
				", whose "+
				where+
				" is "+
				lowering.boxedOrNot(inside)+
				" in one and "+
				lowering.boxedOrNot(viewed)+
				" in the other (a callable's boxed and unboxed representations differ, and the adapter between them isn't built)")
		}
		return lowering.notYet(node, "a "+
			lowering.checker.TypeToString(own)+
			" seen as a "+
			lowering.checker.TypeToString(slot)+
			" (one keeps something weakly that the other keeps strongly)")
	} else if tuple, array := lowering.tupleSeenAsArray(own, slot, map[[2]*checker.Type]bool{}); tuple != nil {
		return lowering.notYet(node, "a "+
			lowering.checker.TypeToString(tuple)+
			" seen as a "+
			lowering.checker.TypeToString(array)+
			" (a tuple is held as an object, not an array, so far; write it as an array where it's made, or copy it into one: [pair[0], pair[1]])")
	}
	return nil
}
