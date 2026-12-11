package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// setTimeout and clearTimeout called directly (#995spev), in the shapes tsc's sys.ts calls them:
// host.setTimeout(callback, interval, label, queue) at :377, whose extra arguments reach the
// callback, setTimeout(pollQueue, PollingInterval.High, "pollQueue") at :490, whose callback takes
// fewer than it's handed, and clearTimeout(timer) then timer = setTimeout(...) at :767 and :770. The
// Timeout is a host object (the timer provider's, timers.h) whose methods stay NotYet, unregistered.
// Either global read as a value is nodeTimerValue's.
const (
	nodeSetTimeoutName   = "node:timers.setTimeout"
	nodeClearTimeoutName = "node:timers.clearTimeout"
	nodeTimeoutName      = "node:timers.Timeout"
)

func (lowering *lowering) nodeTimer(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind != ast.KindCallExpression {
		return nil, false, nil
	}
	name := lowering.nodeLibraryMember(node)
	if name != nodeSetTimeoutName && name != nodeClearTimeoutName {
		return nil, false, nil
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, true, lowering.notYet(node, name+" through an optional call; use a direct call")
	}
	written := node.AsCallExpression().Arguments.Nodes
	for _, argument := range written {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, lowering.notYet(argument, name+" with spread arguments; write the arguments explicitly")
		}
	}
	if name == nodeClearTimeoutName {
		value, nodeClearTimeoutError := lowering.nodeClearTimeout(node, written)
		return value, true, nodeClearTimeoutError
	}
	value, nodeSetTimeoutError := lowering.nodeSetTimeout(node, written)
	return value, true, nodeSetTimeoutError
}

// nodeSetTimeout admits a callback that's one plain function the program can call, a delay that's a
// number or absent, and extra arguments each made what the callback's parameter at its position
// takes, as a call through the function value makes them. One past the callback's parameters is
// still evaluated and handed over, as Node hands it, and the callback ignores it.
func (lowering *lowering) nodeSetTimeout(node *ast.Node, written []*ast.Node) (ir.Expression, error) {
	if len(written) == 0 {
		return nil, lowering.notYet(node, nodeSetTimeoutName+" without a callback")
	}
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeAtLocation(written[0]),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 {
		return nil, lowering.notYet(written[0], nodeSetTimeoutName+" with a callback that isn't one plain function")
	}
	signature := signatures[0]
	if len(signature.TypeParameters()) != 0 || signature.ThisParameter() != nil || signature.HasRestParameter() {
		return nil, lowering.notYet(
			written[0],
			nodeSetTimeoutName+" with a generic, this-typed or rest-parameter callback",
		)
	}
	// Node drops what a callback returns; a promise's rejection would be an unhandled one, which this
	// head doesn't report. A union may hold one too.
	returned := lowering.checker.GetReturnTypeOfSignature(signature)
	results := []*checker.Type{returned}
	if returned.Flags()&checker.TypeFlagsUnion != 0 {
		results = returned.Types()
	}
	for _, result := range results {
		if of, known := lowering.representation(result); known && of == ir.Promise {
			return nil, lowering.notYet(written[0], nodeSetTimeoutName+" with a callback returning a promise")
		}
	}
	callback, expressionError := lowering.expression(written[0])
	if expressionError != nil {
		return nil, expressionError
	}
	if callback.Type() != ir.Closure {
		return nil, lowering.notYet(written[0], nodeSetTimeoutName+" with a callback that isn't a function value")
	}
	delay := ir.Expression(ir.NumberConstant{Value: 1})
	if len(written) > 1 {
		if delay, expressionError = lowering.expression(written[1]); expressionError != nil {
			return nil, expressionError
		}
		if delay.Type() != ir.Number {
			return nil, lowering.notYet(written[1], nodeSetTimeoutName+" with a delay that isn't a number")
		}
	}
	arguments := []ir.Expression{callback, delay}
	parameters := signature.Parameters()
	for index, argument := range written[min(len(written), 2):] {
		value, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, expressionError
		}
		if index < len(parameters) {
			parameter := parameters[index]
			takes, known := lowering.representation(lowering.checker.GetTypeOfSymbol(parameter))
			if !known {
				return nil, lowering.notYet(
					argument,
					nodeSetTimeoutName+" with a callback whose parameter "+parameter.Name()+" can't be held",
				)
			}
			// The checker describes a defaulted parameter by its present type, but its incoming slot
			// must preserve undefined until the body runs.
			if len(parameter.Declarations()) > 0 &&
				parameter.Declarations()[0].Kind == ast.KindParameter &&
				parameter.Declarations()[0].AsParameterDeclaration().Initializer != nil {
				takes = ir.Maybe(takes)
			}
			value = fit(value, takes)
		}
		if censusCallableSlotless(value.Type()) {
			return nil, lowering.notYet(
				argument,
				nodeSetTimeoutName+" passing "+typeName(value.Type())+" to its callback",
			)
		}
		arguments = append(arguments, value)
	}
	return ir.NodeFsFile{
		Operation:    "set_timeout",
		Arguments:    arguments,
		Of:           ir.Object,
		CallbackType: int(lowering.concrete(lowering.checker.GetTypeAtLocation(written[0])).Id()),
	}, nil
}

// nodeClearTimeout takes any value (Adamic's ruling on #b5w3ycg, point 2, and host_axioms.json's
// row for the declaration): a Timeout is cancelled, and anything else is a no-op that doesn't throw,
// natively by the Timeout's shape. Node unenrolls a value with a truthy _onTimeout whatever made it,
// writing its fields, which a no-op wouldn't, so an object whose type has one is NotYet here, and one
// whose type hides it stops at run time on both backends (Adamic's ruling on #995spev, Nov 7;
// timers_impl.h). Node's clearTimeout returns undefined, so the call is a statement.
func (lowering *lowering) nodeClearTimeout(node *ast.Node, written []*ast.Node) (ir.Expression, error) {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent == nil || outer.Parent.Kind != ast.KindExpressionStatement {
		return nil, lowering.notYet(node, nodeClearTimeoutName+" used as a value; call it as a statement")
	}
	if len(written) != 1 {
		return nil, lowering.notYet(node, nodeClearTimeoutName+" outside clearTimeout(timeout)")
	}
	proven := lowering.checker.GetTypeAtLocation(written[0])
	members := []*checker.Type{proven}
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		members = proven.Types()
	}
	opaque := false
	for _, member := range members {
		timeout := nodeLibraryName(member.Symbol()) == nodeTimeoutName
		if member.Flags()&checker.TypeFlagsObject != 0 &&
			!timeout &&
			lowering.checker.GetPropertyOfType(member, "_onTimeout") != nil {
			return nil, lowering.notYet(
				written[0],
				nodeClearTimeoutName+" of an object with an _onTimeout property, which Node unenrolls",
			)
		}
		opaque = opaque || !timeout &&
			member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsNonPrimitive|checker.TypeFlagsUnknown|
				checker.TypeFlagsTypeParameter|checker.TypeFlagsIntersection) != 0
	}
	// The run-time check reads an object's own fields and a record's keys by name. A method or an
	// accessor named _onTimeout is neither, natively, though Node reads it (calling a getter), so where
	// the program declares one and the value might be an object, it's NotYet here instead.
	if opaque && lowering.declaresTimeoutMember() {
		return nil, lowering.notYet(written[0], nodeClearTimeoutName+
			" of a value that may be an object with an _onTimeout method or accessor, which Node reads")
	}
	value, expressionError := lowering.expression(written[0])
	if expressionError != nil {
		return nil, expressionError
	}
	return ir.NodeFsFile{Operation: "clear_timeout", Arguments: []ir.Expression{value}, Of: ir.Number}, nil
}

// declaresTimeoutMember says whether the program declares a method, getter or setter named _onTimeout,
// on a class or an object literal.
func (lowering *lowering) declaresTimeoutMember() bool {
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindMethodDeclaration, ast.KindGetAccessor, ast.KindSetAccessor:
			if name := node.Name(); name != nil && name.Kind == ast.KindIdentifier && name.Text() == "_onTimeout" {
				found = true
			}
		}
		return found || node.ForEachChild(visit)
	}
	for _, file := range lowering.program.Files() {
		if file.AsNode().ForEachChild(visit) {
			return true
		}
	}
	return found
}

// The one view each timer's value is admitted in (Adamic's ruling (c) on #995spev, Nov 13): System's
// timer slots as the adapted sys.ts declares them, concrete, so the value's closure has one calling
// convention. setTimeout's view takes the one label tsc hands its callbacks (sys.ts:377), which the
// closure forwards as Node's variadic setTimeout does; a program that widens the value to hand it more
// stops at run time (nodeTimerClosure).
const (
	nodeSetTimeoutView   = "(callback: (label?: unknown) => void, ms: number, label?: unknown) => unknown"
	nodeClearTimeoutView = "(timeoutId: unknown) => void"
)

// nodeSetTimeoutForwards is how many arguments setTimeout's value forwards: the callback, the delay
// and the label.
const nodeSetTimeoutForwards = 3

// nodeTimerValueName is the timer a node reads as a value, by its library declaration: an identifier
// that isn't a call's callee, a property's name, a value typeof's operand, a qualified namespace
// member's receiver or part of a type, or a shorthand property's name whose value is the global
// ({ setTimeout }). It's empty for anything else; a direct call is nodeTimer's. A type query's name
// (Parameters<typeof clearTimeout>) never reaches it: nodeLibraryRefusal's gate skips it (#7yz6rtp).
func (lowering *lowering) nodeTimerValueName(node *ast.Node) string {
	var symbol *ast.Symbol
	if node.Parent != nil && node.Parent.Kind == ast.KindShorthandPropertyAssignment && node.Parent.Name() == node {
		symbol = lowering.checker.GetShorthandAssignmentValueSymbol(node.Parent)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = lowering.checker.GetAliasedSymbol(symbol)
		}
	} else {
		if node.Kind != ast.KindIdentifier ||
			!ast.IsExpressionNode(node) ||
			ast.IsPartOfTypeNode(node) ||
			called(node) {
			return ""
		}
		if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
			return ""
		}
		use := node
		for use.Parent != nil && use.Parent.Kind == ast.KindParenthesizedExpression {
			use = use.Parent
		}
		if use.Parent == nil ||
			use.Parent.Kind == ast.KindTypeOfExpression ||
			use.Parent.Kind == ast.KindPropertyAccessExpression &&
				use.Parent.Expression() == use &&
				lowering.namespaceMember(use.Parent) {
			return ""
		}
		symbol = lowering.symbol(node)
	}
	switch name := nodeLibraryName(symbol); name {
	case nodeSetTimeoutName, nodeClearTimeoutName:
		return name
	}
	return ""
}

// nodeTimerValueRefusal judges a timer read as a value: compared by identity, which its one closure
// keeps, or written where the slot sees it exactly as its view, an optional method's undefined aside.
// Any other slot is NotYet, and so is none, naming what the read is seen as. clearTimeout's value is
// NotYet where its direct call would be for any object (nodeClearTimeout): the program declares an
// _onTimeout method or accessor, which Node reads and the run-time check doesn't.
func (lowering *lowering) nodeTimerValueRefusal(node *ast.Node, name string) error {
	view := nodeSetTimeoutView
	if name == nodeClearTimeoutName {
		view = nodeClearTimeoutView
	}
	use := node
	for use.Parent != nil && use.Parent.Kind == ast.KindParenthesizedExpression {
		use = use.Parent
	}
	if use.Parent != nil && use.Parent.Kind == ast.KindBinaryExpression {
		operator := use.Parent.AsBinaryExpression().OperatorToken.Kind
		if operator == ast.KindEqualsEqualsEqualsToken || operator == ast.KindExclamationEqualsEqualsToken {
			return nil
		}
	}
	expected := lowering.slotType(node)
	if expected == nil {
		return lowering.notYet(node, name+
			" value needs exactly "+
			view+
			", not "+
			lowering.checker.TypeToString(lowering.checker.GetTypeAtLocation(node))+
			" with no slot")
	}
	if !lowering.nodeTimerView(expected, name) {
		return lowering.notYet(node, name+" value needs exactly "+view+", not "+lowering.checker.TypeToString(expected))
	}
	if name == nodeClearTimeoutName && lowering.declaresTimeoutMember() {
		return lowering.notYet(
			node,
			nodeClearTimeoutName+" value where the program declares an _onTimeout method or accessor, which Node reads",
		)
	}
	return nil
}

// nodeTimerView says whether a slot sees a timer exactly as its view: setTimeout's callback a
// function of one optional unknown parameter returning void, its delay a number, both required, its
// label an optional unknown and its result unknown; clearTimeout's one required parameter unknown and
// its result void.
func (lowering *lowering) nodeTimerView(slot *checker.Type, name string) bool {
	signature, plain := lowering.nodeTimerSignature(lowering.concrete(lowering.checker.GetNonNullableType(slot)))
	if !plain {
		return false
	}
	parameters := signature.Parameters()
	returned := lowering.concrete(lowering.checker.GetReturnTypeOfSignature(signature)).Flags()
	if name == nodeClearTimeoutName {
		return len(parameters) == 1 &&
			signature.MinArgumentCount() == 1 &&
			lowering.concrete(lowering.checker.GetTypeOfSymbol(parameters[0])).Flags() == checker.TypeFlagsUnknown &&
			returned == checker.TypeFlagsVoid
	}
	if len(parameters) != nodeSetTimeoutForwards ||
		signature.MinArgumentCount() != 2 ||
		lowering.concrete(lowering.checker.GetTypeOfSymbol(parameters[1])).Flags() != checker.TypeFlagsNumber ||
		lowering.concrete(lowering.checker.GetTypeOfSymbol(parameters[2])).Flags() != checker.TypeFlagsUnknown ||
		returned != checker.TypeFlagsUnknown {
		return false
	}
	callback, plain := lowering.nodeTimerSignature(lowering.concrete(lowering.checker.GetTypeOfSymbol(parameters[0])))
	if !plain || len(callback.Parameters()) != 1 || callback.MinArgumentCount() != 0 {
		return false
	}
	return lowering.concrete(
		lowering.checker.GetTypeOfSymbol(callback.Parameters()[0]),
	).Flags() == checker.TypeFlagsUnknown &&
		lowering.concrete(lowering.checker.GetReturnTypeOfSignature(callback)).Flags() == checker.TypeFlagsVoid
}

// nodeTimerSignature is a function type's one call signature, when it has exactly one, not generic,
// with no this and no rest parameter, and the type has no construct signature or property beside it.
func (lowering *lowering) nodeTimerSignature(proven *checker.Type) (*checker.Signature, bool) {
	if proven.Flags()&checker.TypeFlagsObject == 0 ||
		len(lowering.checker.GetPropertiesOfType(proven)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
		return nil, false
	}
	signatures := lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)
	if len(signatures) != 1 {
		return nil, false
	}
	signature := signatures[0]
	if len(signature.TypeParameters()) != 0 ||
		signature.ThisParameter() != nil ||
		signature.Flags()&checker.SignatureFlagsHasRestParameter != 0 {
		return nil, false
	}
	return signature, true
}

// nodeTimerUseRefusal is the refusal visitor's view of a timer read as a value, judged as lowering
// judges it, before the callable namespace's stop (namespaces.go) can name it more vaguely.
func (lowering *lowering) nodeTimerUseRefusal(node *ast.Node) (bool, error) {
	name := lowering.nodeTimerValueName(node)
	if name == "" {
		return false, nil
	}
	return true, lowering.nodeTimerValueRefusal(node, name)
}

// nodeTimerValue lowers a timer read as a value to its one closure, wherever nodeTimerValueRefusal
// admits the read.
func (lowering *lowering) nodeTimerValue(node *ast.Node) (ir.Expression, bool, error) {
	name := lowering.nodeTimerValueName(node)
	if name == "" {
		return nil, false, nil
	}
	if nodeTimerValueRefusalError := lowering.nodeTimerValueRefusal(node, name); nodeTimerValueRefusalError != nil {
		return nil, true, nodeTimerValueRefusalError
	}
	return lowering.nodeTimerClosure(node, name), true, nil
}

// nodeTimerClosure is a timer's one closure, made the first time either is read and held by a global
// made before anything runs, as Realpath's value is (nodeRealpathValue), so setTimeout === setTimeout
// holds as on Node. Its body is the timer's direct call on its own parameters, as nodeTimer lowers
// one: clearTimeout's call is the body's one statement, and setTimeout's hands the label over as an
// extra argument when the caller gave one, so the callback sees what Node's would, and gives its
// Timeout back as the view's unknown, a union. No checker type names the callback's view here, since
// one closure serves every slot that holds it, so the thunk's CallbackType is left unresolved, and
// the thunk packs the label for every function value the program makes (ClosureArgumentLayout), as
// for a callback bounded by none.
//
// Past the label, Node would hand the callback what a widened view passes, and this closure can't
// (Adamic's ruling on #995spev, Nov 13 05:48Z): its rest parameter, never read, puts it on the counted
// convention, so it's handed its real argument count however it's called, a view, a bind or a
// forwarder, and it stops at its entry on more than three, before anything is scheduled, reading the
// count and never the tail. The tail is packed as numbers, so a caller's copy of it reads no word as a
// reference whatever the view put there. The record makes it a target of every function type it can
// be seen as, so every such call passes the count.
func (lowering *lowering) nodeTimerClosure(node *ast.Node, name string) ir.Expression {
	role := "host_set_timeout"
	if name == nodeClearTimeoutName {
		role = "host_clear_timeout"
	}
	for index, function := range lowering.result.Functions {
		if function.Source.Role == role {
			return ir.Read{Local: lowering.forwarders[index], Of: ir.Closure}
		}
	}
	index := len(lowering.result.Functions)
	function := ir.Function{Name: role + "_value", Closure: true}
	function.Source.Role = role
	local := func(name string, of ir.Type) int {
		lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: name, Type: of, Function: index})
		return len(lowering.result.Locals) - 1
	}
	parameter := func(name string, of ir.Type) ir.Expression {
		function.Parameters = append(function.Parameters, local(name, of))
		return ir.Read{Local: function.Parameters[len(function.Parameters)-1], Of: of}
	}
	// Node's names for the parameters, and its lengths: setTimeout's is 2 and clearTimeout's 1.
	if name == nodeClearTimeoutName {
		timer := parameter("timer", ir.Union)
		function.SourceLength = 1
		function.Body = []ir.Statement{ir.Evaluate{
			Value: ir.NodeFsFile{Operation: "clear_timeout", Arguments: []ir.Expression{timer}, Of: ir.Number},
		}}
	} else {
		callback := parameter("callback", ir.Closure)
		after := parameter("after", ir.Number)
		label := parameter("label", ir.Union)
		parameter("extras", ir.Array)
		function.RestElement = ir.Number
		function.OptionalParameters = map[int]bool{function.Parameters[2]: true}
		function.ReadsArguments = true
		function.ArgumentsCount = local("argument_count", ir.Number) + 1
		count := ir.Read{Local: function.ArgumentsCount - 1, Of: ir.Number}
		forwards := ir.NumberConstant{Value: nodeSetTimeoutForwards}
		set := func(arguments ...ir.Expression) ir.Statement {
			return ir.Return{
				Value: fit(ir.NodeFsFile{Operation: "set_timeout", Arguments: arguments, Of: ir.Object}, ir.Union),
			}
		}
		function.SourceLength = 2
		function.Returns = ir.Union
		function.Body = []ir.Statement{
			ir.If{
				Condition: ir.Binary{Operator: ir.Greater, Left: count, Right: forwards},
				Then: []ir.Statement{
					ir.Panic{Message: ir.StringConstant{Index: lowering.constant(ir.HostForwardStop)}},
				},
			},
			ir.If{
				Condition: ir.Binary{Operator: ir.Less, Left: count, Right: forwards},
				Then:      []ir.Statement{set(callback, after)},
			},
			set(callback, after, label),
		}
	}
	lowering.result.Functions = append(lowering.result.Functions, function)
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: lowering.concrete(lowering.checker.GetTypeAtLocation(node)), function: index, node: node},
	)
	held := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: role + "_value", Type: ir.Closure, Global: true, Function: -1},
	)
	lowering.forwarderValues = append(
		lowering.forwarderValues,
		ir.Declare{Local: held, Value: ir.MakeClosure{Function: index}},
	)
	if lowering.forwarders == nil {
		lowering.forwarders = map[int]int{}
	}
	lowering.forwarders[index] = held
	return ir.Read{Local: held, Of: ir.Closure}
}

func init() { RegisterNodeLibraryMembers(nodeSetTimeoutName, nodeClearTimeoutName) }
