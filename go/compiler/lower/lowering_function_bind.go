package lower

import (
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Bind arguments enter a normal factory call before any closure is allocated.
// Its captured parameter cells own the snapshots and participate in the cycle proof.
// thisArg is captured, and the kept call hands it to a target that takes a this
// (adamicBoundCall, adamic_bound_closure_call). A bind lowered here hands a this
// body only its own receiver, a class method bound to the object it's read off
// (BoundMethod): expression.go stops this outside methods, a function expression
// refuses it, bindReceiverRule stops a method bound to another object, and a bind
// of a host member value is a use checkHostMemberValues stops. A .call of a host
// member value (hostMemberValueCallThrough) hands thisArg to a literal's method,
// and checkHostMemberValues holds it to the literal the method was read off.
func (lowering *lowering) functionBind(node *ast.Node) (ir.Expression, bool, error) {
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if callee.Kind != ast.KindPropertyAccessExpression ||
		callee.Name().Text() != "bind" ||
		!lowering.libraryMember(callee) {
		return nil, false, nil
	}
	access := callee.AsPropertyAccessExpression()
	target := ast.SkipParentheses(access.Expression)
	if _, builtin := lowering.libraryMethod(target, map[*ast.Symbol]bool{}); builtin {
		return nil, false, nil
	}
	if (node.Flags&ast.NodeFlagsOptionalChain != 0 || access.QuestionDotToken != nil) &&
		target.Kind != ast.KindPropertyAccessExpression {
		return nil, true, lowering.notYet(node, "bind through an optional chain")
	}
	proven := lowering.concrete(lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(target)))
	signatures := lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)
	if lowering.isLibraryType(proven, "Function") || len(signatures) != 1 {
		return nil, true, lowering.notYet(node, "bind without one declared function signature")
	}
	if len(call.Arguments.Nodes) == 0 || hasSpread(node) {
		return nil, true, lowering.notYet(node, "bind without an explicit receiver or with spread fixed arguments")
	}
	method := false
	if target.Kind == ast.KindPropertyAccessExpression {
		if bindReceiverRuleError := lowering.bindReceiverRule(node); bindReceiverRuleError != nil {
			return nil, true, bindReceiverRuleError
		}
		receiver := ast.SkipParentheses(target.AsPropertyAccessExpression().Expression)
		argument := ast.SkipParentheses(call.Arguments.Nodes[0])
		method = ast.IsIdentifier(receiver) &&
			ast.IsIdentifier(argument) &&
			lowering.symbol(receiver) == lowering.symbol(argument)
		if !method && !lowering.bindOwnPlainProperty(receiver) {
			return nil, true, lowering.notYet(node, "bind of a function property without a captured receiver lookup")
		}
	}
	if predicateOfSignature(lowering.checker, signatures[0]) != nil {
		return nil, true, lowering.notYet(node, "bind of a narrowing function signature")
	}
	parameters := signatures[0].Parameters()
	for _, parameter := range parameters {
		for _, declaration := range parameter.Declarations() {
			if declaration.Kind == ast.KindParameter && declaration.AsParameterDeclaration().DotDotDotToken != nil {
				return nil, true, lowering.notYet(node, "bind of a rest-parameter function")
			}
		}
	}
	var value ir.Expression
	var expressionError error
	if method {
		value = ir.Undefined{Of: ir.Closure}
	} else {
		value, expressionError = lowering.expression(target)
	}
	if expressionError != nil {
		return nil, true, expressionError
	}
	values := []ir.Expression{value}
	types := []*checker.Type{proven}
	nodes := []*ast.Node{target}
	for index, written := range call.Arguments.Nodes {
		argument, expressionError := lowering.expression(written)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if index > 0 && index-1 < len(parameters) {
			if of, known := lowering.bindParameterType(parameters[index-1]); known {
				argument = fit(argument, of)
			}
		}
		if argument.Type() == 0 {
			argument = fit(argument, ir.Object)
		}
		values = append(values, argument)
		types = append(types, lowering.checker.GetTypeAtLocation(written))
		nodes = append(nodes, written)
	}
	boundName := ""
	if method {
		boundName = target.Name().Text()
	}
	maker, _, boundFactoryError := lowering.boundFactory(
		node,
		node,
		values,
		types,
		nodes,
		parameters,
		proven,
		lowering.concrete(lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(node))),
		boundName,
	)
	if boundFactoryError != nil {
		return nil, true, boundFactoryError
	}
	if method {
		lowering.wholeObjectCopies = append(lowering.wholeObjectCopies, wholeObjectCopy{
			node:   target,
			source: values[1],
			copied: lowering.checker.GetTypeAtLocation(target.AsPropertyAccessExpression().Expression),
			reader: "bind lookup",
		})
		return ir.BoundMethod{
			Object:   values[1],
			Name:     target.Name().Text(),
			Optional: access.QuestionDotToken != nil,
			Fixed:    values[2:],
			Factory:  maker,
		}, true, nil
	}
	if access.QuestionDotToken != nil {
		function := -1
		if lowering.function != nil {
			function = lowering.functionIndex
		}
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "optional_bind_target", Type: value.Type(), Function: function, ExpressionAssigned: true},
		)
		read := ir.Read{Local: local, Of: value.Type()}
		values[0] = read
		return ir.Effects{Body: []ir.Statement{ir.Declare{Local: local, Value: value}}, Result: ir.Conditional{
			Condition: ir.Unary{
				Operator: ir.Not,
				Operand:  ir.Binary{Operator: ir.Or, Left: ir.IsUndefined{Value: read}, Right: ir.IsNull{Value: read}},
			},
			WhenTrue: ir.Call{Function: maker, Arguments: values, Returns: ir.Closure},
			WhenNot:  ir.Undefined{Of: ir.Closure},
			Of:       ir.Closure,
		}}, true, nil
	}
	return ir.Call{Function: maker, Arguments: values, Returns: ir.Closure}, true, nil
}

// boundFactory makes the factory a bind lowers to and the wrapper its bound closure runs, for node, the
// call that binds: values are the target, the thisArg and the fixed arguments as lowered, types the
// checker's type of each and nodes the nodes that wrote them, parameters the target's declared ones and
// proven its type. bound is the bound function's type, whose one signature gives the wrapper's result, and
// site the node the bound closure is allocated as. boundName names a class method bound through its
// receiver, or is empty. It gives the factory, whose call with values makes the bound closure, and the
// wrapper's result. A .call of a host member value lowers through it too (hostMemberValueCallThrough).
func (lowering *lowering) boundFactory(
	node, site *ast.Node,
	values []ir.Expression,
	types []*checker.Type,
	nodes []*ast.Node,
	parameters []*ast.Symbol,
	proven, bound *checker.Type,
	boundName string,
) (int, ir.Type, error) {
	maker := len(lowering.result.Functions)
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: "bind_factory", Returns: ir.Closure},
	)
	wrapper := len(lowering.result.Functions)
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "bound_function", Closure: true})
	environment := []int{}
	reads := []ir.Expression{}
	for index, value := range values {
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "bound_value", Type: value.Type(), Function: maker, Captured: true},
		)
		lowering.noteLocal(local, types[index], nodes[index])
		environment = append(environment, local)
		reads = append(reads, ir.Read{Local: local, Of: value.Type()})
	}
	boundSignatures := lowering.checker.GetSignaturesOfType(bound, checker.SignatureKindCall)
	if len(boundSignatures) != 1 {
		return 0, 0, lowering.notYet(node, "bind result without one declared function signature")
	}
	function := lowering.result.Functions[wrapper]
	function.Source.Role = "bound_function"
	function.Environment = environment
	arguments := append([]ir.Expression{}, reads[2:]...)
	// The library models bind's remaining parameters as a generic rest tuple.
	// Use the declared target's slots after the fixed prefix, rather than treating
	// that tuple as a single object argument.
	for _, parameter := range parameters[min(len(values)-2, len(parameters)):] {
		proven := lowering.checker.GetTypeOfSymbol(parameter)
		of, known := lowering.bindParameterType(parameter)
		if !known {
			return 0, 0, lowering.notYet(node, "a bound function parameter without a value representation")
		}
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: "argument", Type: of, Function: wrapper})
		lowering.noteLocal(local, proven, node)
		function.Parameters = append(function.Parameters, local)
		arguments = append(arguments, ir.Read{Local: local, Of: of})
	}
	returns := lowering.checker.GetReturnTypeOfSignature(boundSignatures[0])
	if returns.Flags()&(checker.TypeFlagsVoid|checker.TypeFlagsNever) == 0 {
		var known bool
		function.Returns, known = lowering.representation(returns)
		if !known {
			return 0, 0, lowering.notYet(node, "a bound function result without a value representation")
		}
	}
	invoke := ir.CallClosure{
		Bound:        true,
		BoundName:    boundName,
		Closure:      reads[0],
		Arguments:    arguments,
		FunctionType: int(proven.Id()),
		Returns:      function.Returns,
	}
	if function.Returns == 0 {
		function.Body = []ir.Statement{ir.Evaluate{Value: invoke}, ir.Return{}}
	} else {
		function.Body = []ir.Statement{ir.Return{Value: invoke}}
	}
	lowering.result.Functions[wrapper] = function
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: bound, function: wrapper, node: node},
	)
	made, programAllocationError := lowering.programAllocation(
		site,
		lowering.graphAllocation(ir.BoundClosure{Function: wrapper, Fixed: len(values) - 2}, site),
	)
	if programAllocationError != nil {
		return 0, 0, programAllocationError
	}
	lowering.result.Functions[maker].Parameters = environment
	lowering.result.Functions[maker].Body = []ir.Statement{ir.Return{Value: made}}
	return maker, function.Returns, nil
}

// Bound descriptors and rebinding are deliberately separate promises. Follow
// simple aliases before lowering, including underneath typeof, which may erase reads.
// Mutates: seen is the walk's set of aliases followed, shared with every call the walk makes, so a cycle of aliases
// ends.
func (lowering *lowering) boundSource(node *ast.Node, seen map[*ast.Symbol]bool) bool {
	if node == nil {
		return false
	}
	bare := ast.SkipParentheses(node)
	if bare.Kind == ast.KindAsExpression {
		return lowering.boundSource(bare.AsAsExpression().Expression, seen)
	}
	if bare.Kind == ast.KindCallExpression {
		callee := ast.SkipParentheses(bare.AsCallExpression().Expression)
		return callee.Kind == ast.KindPropertyAccessExpression &&
			callee.Name().Text() == "bind" &&
			lowering.libraryMember(callee)
	}
	if !ast.IsIdentifier(bare) {
		return false
	}
	symbol := lowering.symbol(bare)
	if symbol == nil || seen[symbol] {
		return false
	}
	seen[symbol] = true
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindVariableDeclaration &&
			lowering.boundSource(declaration.AsVariableDeclaration().Initializer, seen) {
			return true
		}
	}
	return false
}

func (lowering *lowering) boundObservation(node *ast.Node) error {
	if node.Kind == ast.KindCallExpression {
		if lowering.boundKeyedLength(node) &&
			lowering.boundLengthMethodEntry(node.AsCallExpression().Arguments.Nodes[0], map[*ast.Symbol]bool{}) {
			return lowering.notYet(node, "a bound function's length (bound length metadata)")
		}
		if bindReceiverRuleError := lowering.bindReceiverRule(node); bindReceiverRuleError != nil {
			return bindReceiverRuleError
		}
	}
	if node.Kind == ast.KindPropertyAccessExpression {
		access := node.AsPropertyAccessExpression()
		if lowering.boundSource(access.Expression, map[*ast.Symbol]bool{}) {
			switch node.Name().Text() {
			case "length":
				if lowering.boundLengthMethodEntry(access.Expression, map[*ast.Symbol]bool{}) {
					return lowering.notYet(node, "a bound function's length (bound length metadata)")
				}
			case "name":
				return lowering.notYet(node, "a bound function's name (bound name metadata)")
			case "bind":
				return lowering.notYet(node, "bind of a bound function (keeping its first receiver)")
			}
		}
	}
	if node.Kind == ast.KindNewExpression &&
		lowering.boundSource(node.AsNewExpression().Expression, map[*ast.Symbol]bool{}) {
		return lowering.notYet(node, "new on a bound function (bound construction)")
	}
	return nil
}

// Class method entries carry code, not a runtime source length. Their bound
// wrappers can be hidden in ordinary callable slots too; unproven origins stop.
// Mutates: seen is the walk's set of aliases followed, shared with every call the walk makes, so a cycle of aliases
// ends.
func (lowering *lowering) boundLengthMethodEntry(node *ast.Node, seen map[*ast.Symbol]bool) bool {
	bare := ast.SkipParentheses(node)
	if bare.Kind == ast.KindAsExpression {
		return lowering.boundLengthMethodEntry(bare.AsAsExpression().Expression, seen)
	}
	if bare.Kind == ast.KindCallExpression {
		call := bare.AsCallExpression()
		callee := ast.SkipParentheses(call.Expression)
		if callee.Kind != ast.KindPropertyAccessExpression {
			return true
		}
		target := ast.SkipParentheses(callee.AsPropertyAccessExpression().Expression)
		if target.Kind != ast.KindPropertyAccessExpression || len(call.Arguments.Nodes) == 0 {
			return !lowering.boundLengthOriginal(target, seen)
		}
		return true // Own slots can also be overwritten with entry-backed bound wrappers.
	}
	if !ast.IsIdentifier(bare) {
		return true
	}
	symbol := lowering.symbol(bare)
	if symbol == nil || seen[symbol] || lowering.assignedSymbol(symbol) {
		return true
	}
	seen[symbol] = true
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindVariableDeclaration && declaration.AsVariableDeclaration().Initializer != nil {
			return lowering.boundLengthMethodEntry(declaration.AsVariableDeclaration().Initializer, seen)
		}
	}
	return true
}

// A closure's source length is available for original source functions. An
// erased bound method can itself occupy a closure slot while lacking that
// metadata, so unproven and reassigned sources keep the observation stop.
// Mutates: seen is the walk's set of aliases followed, shared with every call the walk makes, so a cycle of aliases
// ends.
func (lowering *lowering) boundLengthOriginal(node *ast.Node, seen map[*ast.Symbol]bool) bool {
	if node == nil {
		return false
	}
	bare := ast.SkipParentheses(node)
	if bare.Kind == ast.KindAsExpression {
		return lowering.boundLengthOriginal(bare.AsAsExpression().Expression, seen)
	}
	switch bare.Kind {
	case ast.KindFunctionDeclaration, ast.KindFunctionExpression, ast.KindArrowFunction:
		return true
	case ast.KindIdentifier:
		symbol := lowering.symbol(bare)
		if symbol == nil || seen[symbol] || lowering.assignedSymbol(symbol) {
			return false
		}
		seen[symbol] = true
		for _, declaration := range symbol.Declarations() {
			if declaration.Kind == ast.KindFunctionDeclaration {
				return true
			}
			if declaration.Kind == ast.KindVariableDeclaration {
				return lowering.boundLengthOriginal(declaration.AsVariableDeclaration().Initializer, seen)
			}
		}

	}
	return false
}

// Recognize literal length reads through the Reflect.get helper before the
// unknown-view guard loses the adapter's provenance.
// Match the helper's parameter symbols and read shape, never its written name.
func (lowering *lowering) boundKeyedLength(node *ast.Node) bool {
	call := node.AsCallExpression()
	if len(call.Arguments.Nodes) != 2 {
		return false
	}
	key := ast.SkipParentheses(call.Arguments.Nodes[1])
	if key.Kind != ast.KindStringLiteral ||
		key.Text() != "length" ||
		!lowering.boundSource(call.Arguments.Nodes[0], map[*ast.Symbol]bool{}) {
		return false
	}
	signature := lowering.checker.GetResolvedSignature(node)
	if signature == nil || signature.Declaration() == nil || !ast.IsFunctionLike(signature.Declaration()) {
		return false
	}
	declaration := signature.Declaration()
	parameters := declaration.Parameters()
	if parameters == nil || len(parameters) != 2 || declaration.Body() == nil {
		return false
	}
	valueSymbol, keySymbol := lowering.symbol(parameters[0].Name()), lowering.symbol(parameters[1].Name())
	if valueSymbol == nil || keySymbol == nil {
		return false
	}
	matches := func(read *ast.Node) bool {
		if read.Kind != ast.KindCallExpression {
			return false
		}
		invoke := read.AsCallExpression()
		callee := ast.SkipParentheses(invoke.Expression)
		if callee.Kind != ast.KindPropertyAccessExpression ||
			callee.Name().Text() != "get" ||
			!lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "Reflect") ||
			len(invoke.Arguments.Nodes) != 3 {
			return false
		}
		arguments := invoke.Arguments.Nodes
		if lowering.symbol(ast.SkipParentheses(arguments[1])) != keySymbol ||
			lowering.symbol(ast.SkipParentheses(arguments[2])) != valueSymbol {
			return false
		}
		wrapped := ast.SkipParentheses(arguments[0])
		if wrapped.Kind != ast.KindCallExpression {
			return false
		}
		wrapper := wrapped.AsCallExpression()
		return lowering.isLibraryGlobal(wrapper.Expression, "Object") &&
			len(wrapper.Arguments.Nodes) == 1 &&
			lowering.symbol(ast.SkipParentheses(wrapper.Arguments.Nodes[0])) == valueSymbol
	}
	found := false
	var visit ast.Visitor
	visit = func(read *ast.Node) bool {
		found = matches(read)
		if found {
			return true
		}
		return read.ForEachChild(visit)
	}
	declaration.Body().ForEachChild(visit)
	return found
}

func init() { refusalRules.register(2890, "boundObservation", (*lowering).boundObservation) }

// declaresBeyond is whether candidate declares more parameters than a call passing passed arguments
// fills: a value held as a narrower type, `(shape: Shape, index?: number) => boolean` held as
// `(shape: Shape) => boolean`, is called with the type's arguments alone, while JavaScript hands it
// every argument its caller passed (#04f5s0s, #jqf1drp). Parameters holds the declared parameters in
// order (a destructured or defaulted one arrives as one incoming local), behind a method's leading
// receiver, which Receiver marks and no argument fills, so it's left out of the count. The environment
// is Environment, never Parameters. A lone this parameter is counted, which can only stop more.
func declaresBeyond(candidate ir.Function, passed int) bool {
	return declaredParameters(candidate) > passed
}

// declaredParameters is how many parameters candidate declares, its leading receiver left out
// (declaresBeyond).
func declaredParameters(candidate ir.Function) int {
	if candidate.Receiver {
		return len(candidate.Parameters) - 1
	}
	return len(candidate.Parameters)
}

// boundReachObserved, when a test sets it, hears each bound value's reach as checkBoundArguments asks
// it: the bind's place, the names of the functions it reached, and whether the reach was known. It's
// nil outside that test (function_bind_reach_test.go).
var boundReachObserved atomic.Pointer[func(where string, functions []string, known bool)]

// parameterCount is count parameters, in the singular for one.
func parameterCount(count int) string {
	if count == 1 {
		return "1 parameter"
	}
	return strconv.Itoa(count) + " parameters"
}

// boundValueReach is, for a bound closure's target value, the functions that can be it by the
// allocation flow, asked once lowering is done as checkHostMemberWrites asks it (ReachingAllocations):
// a MakeClosure or BoundClosure reaching the value names its function, and undefined or null names
// none. Anything else reaching it, or a reach the graph calls Unknown (a parameter with unseen
// callers, an opaque call, a host value), is unknown. checkBoundArguments then asks boundNameReach
// for a property target, retaining every function of the bound type when the name is unreadable,
// so unknown fails closed. The graph is built once, on the first bind that needs it, its entry
// naming those values as the iterable views' proof names its origins
// (lowering_iterable_views.go); every road the graph follows, and every allocation it names itself, is left
// to it (closureValueReach).
func (lowering *lowering) boundValueReach() func(ir.Expression) ([]int, bool) {
	assignAllocationSites(lowering.result)
	return closureValueReach(lowering.flowGraph(lowering.result))
}

// closureValueReach is, for a function value, the functions that can be it by graph's allocation flow, as
// boundValueReach says, and whether that's known. It sets graph's entry, so a graph is read through one of these
// alone. countTypeTargets reads one on a graph of its own (lowering_count_types_reach.go).
//
// Mutates: graph is the caller's, built for this reach alone, and its entry names the values this reads.
func closureValueReach(graph *allocationFlowGraph) func(ir.Expression) ([]int, bool) {
	const nothing = -1
	const other = -2
	named := []int{}
	site := func(function int) int {
		named = append(named, function)
		return len(named)
	}
	graph.entry = func(value ir.Expression) int {
		switch value := value.(type) {
		case ir.MakeClosure:
			return site(value.Function)
		case ir.BoundClosure:
			return site(value.Function)
		case ir.Undefined, ir.Null:
			return site(nothing)
		case ir.Read, ir.Call, ir.CallClosure, ir.Conditional, ir.Box, ir.Narrow, ir.Unwrap, ir.CheckedCast, ir.Defined,
			ir.Coalesce, ir.Logical, ir.Property, ir.ArrayIndex, ir.ObjectLiteral, ir.ArrayLiteral:
			return 0
		default:
			// Every other expression makes a value that is no function, an allocation of its own.
		}
		return site(other)
	}
	return func(value ir.Expression) ([]int, bool) {
		reaches := graph.ReachingAllocations(value)
		if reaches.Unknown {
			return nil, false
		}
		functions := []int{}
		for _, reached := range reaches.Sites {
			if reached <= 0 || reached > len(named) || named[reached-1] == other {
				// An allocation the graph names itself, an object or an array, or a value made
				// another way.
				return nil, false
			}
			if named[reached-1] != nothing {
				functions = append(functions, named[reached-1])
			}
		}
		return functions, true
	}
}

// Until bound adapters forward an unbounded argument vector, fail closed when a
// possible implementation observes its exact count, collects a rest tail or
// declares more parameters than the type it's bound as names (declaresBeyond).
func (lowering *lowering) checkBoundArguments() error {
	var reach func(ir.Expression) ([]int, bool)
	var named func(*ast.Node) ([]int, bool)
	for _, record := range lowering.closureRecords {
		if lowering.firstLinkSkips(record.node) {
			continue
		}
		function := lowering.result.Functions[record.function]
		if function.Source.Role != "bound_function" {
			continue
		}
		var found error
		walk(function.Body, func(node any) bool {
			if call, ok := node.(ir.CallClosure); ok && call.Bound {
				typed := lowering.result.FunctionTypeTargets[call.FunctionType]
				candidates := append([]int{}, typed...)
				methods := []int{}
				if call.BoundName != "" {
					methods = lowering.result.MethodsNamed(call.BoundName)
					candidates = append(candidates, methods...)
				}
				for _, target := range candidates {
					if candidate := lowering.result.Functions[target]; candidate.ReadsArguments ||
						candidate.RestElement != 0 {
						found = lowering.notYet(
							record.node,
							"bind of a function that observes its argument count or collects rest arguments",
						)
					}
				}
				if found != nil {
					// The count's stop gives way to the arguments and rest one, whose words stay as pinned.
					return true
				}
				// The count asks only what can be the bound value: every function of its type counts
				// functions the program never binds here, such as one taking an optional parameter held as
				// () => number elsewhere, which stopped function_bind.a's honest absentProperty.f?.bind.
				// A method bind keeps every method of the name.
				counted := append([]int{}, methods...)
				if slices.ContainsFunc(
					typed,
					func(
						target int,
					) bool {
						return declaresBeyond(lowering.result.Functions[target], len(call.Arguments))
					},
				) {
					if reach == nil {
						reach = lowering.boundValueReach()
					}
					reached, known := reach(call.Closure)
					if observe := boundReachObserved.Load(); observe != nil {
						names := []string{}
						for _, function := range reached {
							names = append(names, lowering.result.Functions[function].Name)
						}
						(*observe)(lowering.program.Where(record.node), names, known)
					}
					if known {
						counted = append(counted, reached...)
					} else {
						if named == nil {
							named = lowering.boundNameReach()
						}
						if functions, readable := named(boundMemberTarget(record.node)); readable {
							counted = append(counted, functions...)
						} else {
							counted = append(counted, typed...)
						}
					}
				}
				for _, target := range counted {
					if candidate := lowering.result.Functions[target]; declaresBeyond(candidate, len(call.Arguments)) {
						found = lowering.notYet(record.node, "bind of a function that declares "+
							parameterCount(declaredParameters(candidate))+
							" where the type it's bound as names "+
							strconv.Itoa(len(call.Arguments)))
						break
					}
				}
			}
			return true
		})
		if found != nil {
			return found
		}
	}
	return nil
}

func (lowering *lowering) bindParameterType(parameter *ast.Symbol) (ir.Type, bool) {
	of, known := lowering.representation(lowering.checker.GetTypeOfSymbol(parameter))
	for _, declaration := range parameter.Declarations() {
		if declaration.Kind == ast.KindParameter && declaration.AsParameterDeclaration().Initializer != nil {
			of = ir.Maybe(of)
		}
	}
	return of, known
}

// A function-typed field can be satisfied by a class method. Until form two's
// lookup is installed, only a literal's own data fields have a proven closure arm.
func (lowering *lowering) bindOwnPlainProperty(receiver *ast.Node) bool {
	literal := ast.SkipParentheses(receiver)
	if ast.IsIdentifier(literal) {
		symbol := lowering.symbol(literal)
		if symbol == nil || len(symbol.Declarations()) != 1 {
			return false
		}
		declaration := symbol.Declarations()[0]
		if declaration.Kind != ast.KindVariableDeclaration ||
			declaration.Parent == nil ||
			declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
			return false
		}
		initializer := declaration.AsVariableDeclaration().Initializer
		if initializer == nil {
			return false
		}
		literal = ast.SkipParentheses(initializer)
	}
	if literal.Kind != ast.KindObjectLiteralExpression {
		return false
	}
	for _, field := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if field.Kind != ast.KindPropertyAssignment && field.Kind != ast.KindShorthandPropertyAssignment {
			return false
		}
	}
	return true
}

// Only the direct X.m.bind(X) head owns dispatch. All paths are stopped even
// when a type declares plain fields: an actual getter can satisfy that view.
func (lowering *lowering) bindReceiverRule(node *ast.Node) error {
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if callee.Kind != ast.KindPropertyAccessExpression ||
		callee.Name().Text() != "bind" ||
		!lowering.libraryMember(callee) {
		return nil
	}
	target := ast.SkipParentheses(callee.AsPropertyAccessExpression().Expression)
	if target.Kind == ast.KindElementAccessExpression {
		return lowering.notYet(node, "bind through an indexed receiver")
	}
	if target.Kind != ast.KindPropertyAccessExpression {
		return nil
	}
	if _, builtin := lowering.libraryMethod(target, map[*ast.Symbol]bool{}); builtin {
		return nil
	}
	if lowering.inheritedLibraryMember(target) {
		return lowering.notYet(node, "bind of an inherited library function without a declared callback type")
	}
	receiver := ast.SkipParentheses(target.AsPropertyAccessExpression().Expression)
	if !ast.IsIdentifier(receiver) {
		if receiver.Kind == ast.KindCallExpression {
			return lowering.notYet(node, "bind with a call as its method receiver")
		}
		return lowering.notYet(node, "bind through a receiver path (a getter can change the receiver)")
	}
	if len(call.Arguments.Nodes) == 0 {
		return lowering.notYet(node, "method bind without its receiver")
	}
	argument := ast.SkipParentheses(call.Arguments.Nodes[0])
	same := ast.IsIdentifier(argument) && lowering.symbol(receiver) == lowering.symbol(argument)
	symbol := lowering.memberSymbol(target)
	if !same {
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsMethod != 0 {
			return lowering.notYet(node, "method bind with a different receiver")
		}
		return nil
	}
	if !lowering.stableBindReceiver(receiver) {
		return lowering.notYet(node, "method bind whose receiver "+
			sourceExpression(receiver)+
			" isn't a const or a parameter the function never assigns ("+
			lowering.bindReceiverKind(receiver)+
			")")
	}
	if target.AsPropertyAccessExpression().QuestionDotToken != nil || call.QuestionDotToken != nil {
		return lowering.notYet(node, "bind outside the direct method optional-chain head")
	}
	if lowering.bindGetters == nil {
		lowering.bindGetters = map[string]bool{}
		var visit ast.Visitor
		visit = func(current *ast.Node) bool {
			if name, named := memberKeyText(current); named && current.Kind == ast.KindGetAccessor {
				lowering.bindGetters[name] = true
			}
			current.ForEachChild(visit)
			return false
		}
		for _, file := range lowering.program.Files() {
			file.AsNode().ForEachChild(visit)
		}
	}
	if lowering.bindGetters[target.Name().Text()] {
		return lowering.notYet(node, "bind of a getter-backed method value")
	}
	return nil
}

func (lowering *lowering) stableBindReceiver(node *ast.Node) bool {
	symbol := lowering.symbol(node)
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return false
	}
	declaration := symbol.Declarations()[0]
	if declaration.Kind == ast.KindParameter {
		return !lowering.assignedSymbol(symbol)
	}
	return declaration.Kind == ast.KindVariableDeclaration &&
		declaration.Parent != nil &&
		declaration.Parent.Flags&ast.NodeFlagsConst != 0
}

// bindReceiverKind says what a receiver stableBindReceiver turns down is, for its stop's words: the old
// words said "assigned" of every one, a destructured binding never assigned included (#d6jncyx, family 66).
func (lowering *lowering) bindReceiverKind(node *ast.Node) string {
	symbol := lowering.symbol(node)
	switch {
	case symbol == nil || len(symbol.Declarations()) == 0:
		return "a name with no declaration"
	case len(symbol.Declarations()) != 1:
		return "a name declared more than once"
	}
	declaration := symbol.Declarations()[0]
	switch {
	case declaration.Kind == ast.KindParameter:
		return "a parameter the function assigns"
	case declaration.Kind == ast.KindBindingElement:
		return "a destructured binding"
	case declaration.Kind == ast.KindVariableDeclaration:
		return "a let or var"
	}
	return describe(declaration)
}

func (lowering *lowering) directBindMethodRead(node *ast.Node) bool {
	if node.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	parent := node.Parent
	if parent == nil ||
		parent.Kind != ast.KindPropertyAccessExpression ||
		parent.Name().Text() != "bind" ||
		!called(parent) ||
		!lowering.libraryMember(parent) {
		return false
	}
	receiver := ast.SkipParentheses(node.AsPropertyAccessExpression().Expression)
	outer := parent.Parent
	for outer != nil && outer.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer == nil || outer.Kind != ast.KindCallExpression || len(outer.AsCallExpression().Arguments.Nodes) == 0 {
		return false
	}
	argument := ast.SkipParentheses(outer.AsCallExpression().Arguments.Nodes[0])
	return ast.IsIdentifier(receiver) &&
		ast.IsIdentifier(argument) &&
		lowering.symbol(receiver) == lowering.symbol(argument) &&
		lowering.stableBindReceiver(receiver) &&
		lowering.bindReceiverRule(outer) == nil
}

// The links of ordinary and bound closures are the cells their environment owns.
// The cycle proof and Program membership must read the same kept edges;
// allocation and destruction continue to use the owning environment itself.
func (lowering *lowering) closureLinks(closure closureRecord) []int {
	return lowering.result.Functions[closure.function].Environment
}
