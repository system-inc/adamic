package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// fs.watch binds only the forms tsc's sys.ts uses (#j71fn59): fsWatchWorker's
// _fs.watch(path, supported ? {persistent: true, recursive: !!recursive} : {persistent: true}, callback)
// at :1779, presentWatcher.on("error", ...) at :1270, and close() through its FileWatcher. The
// result is an FSWatcher host object whose close and on are closures the runtime makes
// (node_fs_watch_impl.h). Every other form is a named NotYet.
const (
	nodeWatchName      = "node:fs.watch"
	nodeWatchCloseName = "node:fs.FSWatcher.close"
	nodeWatchOnName    = "node:fs.FSWatcher.on"
)

func (lowering *lowering) nodeWatch(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind != ast.KindCallExpression {
		return nil, false, nil
	}
	if lowering.nodeLibraryMember(node) == nodeWatchName {
		value, nodeWatchCallError := lowering.nodeWatchCall(node)
		return value, true, nodeWatchCallError
	}
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if callee.Kind == ast.KindPropertyAccessExpression &&
		callee.Name().Text() == "on" &&
		lowering.nodeHostOwnedMember(callee) == nodeWatchOnName {
		value, nodeWatchOnError := lowering.nodeWatchOn(node)
		return value, true, nodeWatchOnError
	}
	return nil, false, nil
}

func (lowering *lowering) nodeWatchCall(node *ast.Node) (ir.Expression, error) {
	call := node.AsCallExpression()
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, lowering.notYet(node, nodeWatchName+" through an optional call; use a direct call")
	}
	written := call.Arguments.Nodes
	for _, argument := range written {
		if argument.Kind == ast.KindSpreadElement {
			return nil, lowering.notYet(
				argument,
				nodeWatchName+" with spread arguments; write the arguments explicitly",
			)
		}
	}
	if len(written) != 3 {
		return nil, lowering.notYet(node, nodeWatchName+" outside fs.watch(path, options, listener)")
	}
	path, expressionError := lowering.expression(written[0])
	if expressionError != nil {
		return nil, expressionError
	}
	if path.Type() != ir.String {
		return nil, lowering.notYet(
			written[0],
			nodeWatchName+" with a non-string path (Buffer and URL paths aren't bound yet)",
		)
	}
	persistent, recursive, nodeWatchOptionsError := lowering.nodeWatchOptions(written[1])
	if nodeWatchOptionsError != nil {
		return nil, nodeWatchOptionsError
	}
	listener, nodeWatchCallbackError := lowering.nodeWatchCallback(written[2], nodeWatchName, 2)
	if nodeWatchCallbackError != nil {
		return nil, nodeWatchCallbackError
	}
	return ir.NodeFsFile{
		Operation: "host_watch",
		Arguments: []ir.Expression{path, persistent, recursive, listener},
		Of:        ir.Object,
	}, nil
}

// nodeWatchOptions lowers tsc's options: a conditional of two literals chosen at run time from
// process.platform, or either literal alone. persistent is a boolean literal, the same in both arms,
// and recursive any boolean, false where an arm leaves it out. Only the chosen arm's recursive is
// evaluated, as JavaScript builds only the chosen literal.
func (lowering *lowering) nodeWatchOptions(node *ast.Node) (ir.Expression, ir.Expression, error) {
	options := ast.SkipParentheses(node)
	if options.Kind != ast.KindConditionalExpression {
		persistent, recursive, nodeWatchLiteralError := lowering.nodeWatchLiteral(options)
		return ir.BooleanConstant{Value: persistent}, recursive, nodeWatchLiteralError
	}
	conditional := options.AsConditionalExpression()
	condition, conditionError := lowering.condition(conditional.Condition)
	if conditionError != nil {
		return nil, nil, conditionError
	}
	persistent, whenTrue, nodeWatchLiteralError := lowering.nodeWatchLiteral(conditional.WhenTrue)
	if nodeWatchLiteralError != nil {
		return nil, nil, nodeWatchLiteralError
	}
	otherwise, whenNot, nodeWatchLiteralError := lowering.nodeWatchLiteral(conditional.WhenFalse)
	if nodeWatchLiteralError != nil {
		return nil, nil, nodeWatchLiteralError
	}
	if persistent != otherwise {
		return nil, nil, lowering.notYet(options, nodeWatchName+" with options arms whose persistent differs")
	}
	return ir.BooleanConstant{
		Value: persistent,
	}, ir.Conditional{Condition: condition, WhenTrue: whenTrue, WhenNot: whenNot}, nil
}

func (lowering *lowering) nodeWatchLiteral(node *ast.Node) (bool, ir.Expression, error) {
	literal := ast.SkipParentheses(node)
	if literal.Kind != ast.KindObjectLiteralExpression {
		return false, nil, lowering.notYet(literal, nodeWatchName+
			" with options other than a {persistent} or {persistent, recursive} literal, or a conditional of two")
	}
	var persistent *bool
	var recursive ir.Expression
	for _, field := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if field.Kind != ast.KindPropertyAssignment || field.Name() == nil || field.Name().Kind != ast.KindIdentifier {
			return false, nil, lowering.notYet(
				field,
				nodeWatchName+" with options other than plain persistent and recursive fields",
			)
		}
		value := field.AsPropertyAssignment().Initializer
		switch name := field.Name().Text(); {
		case name == "persistent" && persistent == nil:
			given := ast.SkipParentheses(value)
			if given.Kind != ast.KindTrueKeyword && given.Kind != ast.KindFalseKeyword {
				return false, nil, lowering.notYet(value, nodeWatchName+" with a persistent other than true or false")
			}
			held := given.Kind == ast.KindTrueKeyword
			persistent = &held
		case name == "recursive" && recursive == nil:
			lowered, expressionError := lowering.expression(value)
			if expressionError != nil {
				return false, nil, expressionError
			}
			if lowered.Type() != ir.Boolean {
				return false, nil, lowering.notYet(value, nodeWatchName+" with a non-boolean recursive")
			}
			recursive = lowered
		default:
			return false, nil, lowering.notYet(
				field,
				nodeWatchName+" with the option "+name+" (only persistent and recursive are bound)",
			)
		}
	}
	if persistent == nil {
		return false, nil, lowering.notYet(literal, nodeWatchName+" without a literal persistent")
	}
	if recursive == nil {
		recursive = ir.BooleanConstant{Value: false}
	}
	return *persistent, recursive, nil
}

// nodeWatchCallback admits any function value Node can call as a watcher's listener: a parameter,
// an arrow or a declaration. The runtime hands it Node's own arguments, handed of them (the event
// and the file name for a change, the Error for 'error'), and undefined past them, so each
// parameter must hold what it's handed as a reference: a string or union where a string goes, an
// object or union where the Error goes, and undefined as `NULL` past Node's count.
func (lowering *lowering) nodeWatchCallback(node *ast.Node, member string, handed int) (ir.Expression, error) {
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeAtLocation(node),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 {
		return nil, lowering.notYet(node, member+" with a listener that isn't one plain function")
	}
	signature := signatures[0]
	if len(signature.TypeParameters()) != 0 || signature.ThisParameter() != nil || signature.HasRestParameter() {
		return nil, lowering.notYet(node, member+" with a generic, this-typed or rest-parameter listener")
	}
	parameters := signature.Parameters()
	if len(parameters) > 3 {
		return nil, lowering.notYet(node, member+" with a listener of more than three parameters")
	}
	for index, parameter := range parameters {
		of, known := lowering.representation(lowering.checker.GetTypeOfSymbol(parameter))
		admitted := known && of.IsReference() && of != ir.Weak && of != ir.Record
		switch {
		case index >= handed:
		case handed == 2:
			admitted = admitted && (of == ir.String || of == ir.Union)
		default:
			admitted = admitted && (of == ir.Object || of == ir.Union)
		}
		if !admitted {
			return nil, lowering.notYet(
				node,
				member+" with a listener whose parameter "+parameter.Name()+" can't hold what Node hands it",
			)
		}
	}
	listener, expressionError := lowering.expression(node)
	if expressionError != nil {
		return nil, expressionError
	}
	if listener.Type() != ir.Closure {
		return nil, lowering.notYet(node, member+" with a non-closure listener")
	}
	return listener, nil
}

// nodeWatchOn lowers watcher.on("error", listener) on an FSWatcher, its receiver's own type, which is
// how it's told from the same inherited declaration on every other host type (Library's must on
// #j71fn59). Node returns the watcher, so the call gives its receiver back.
func (lowering *lowering) nodeWatchOn(node *ast.Node) (ir.Expression, error) {
	call := node.AsCallExpression()
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, lowering.notYet(node, nodeWatchOnName+" through an optional chain; call it directly")
	}
	written := call.Arguments.Nodes
	for _, argument := range written {
		if argument.Kind == ast.KindSpreadElement {
			return nil, lowering.notYet(
				argument,
				nodeWatchOnName+" with spread arguments; write the arguments explicitly",
			)
		}
	}
	if len(written) != 2 {
		return nil, lowering.notYet(node, nodeWatchOnName+" outside on(event, listener)")
	}
	event := ast.SkipParentheses(written[0])
	if event.Kind != ast.KindStringLiteral && event.Kind != ast.KindNoSubstitutionTemplateLiteral ||
		event.Text() != "error" {
		return nil, lowering.notYet(written[0], nodeWatchOnName+` with an event other than the literal "error"`)
	}
	receiver, expressionError := lowering.expression(
		ast.SkipParentheses(call.Expression).AsPropertyAccessExpression().Expression,
	)
	if expressionError != nil {
		return nil, expressionError
	}
	if receiver.Type() != ir.Object {
		return nil, lowering.notYet(node, nodeWatchOnName+" on a receiver that isn't held as an object")
	}
	listener, nodeWatchCallbackError := lowering.nodeWatchCallback(written[1], nodeWatchOnName, 1)
	if nodeWatchCallbackError != nil {
		return nil, nodeWatchCallbackError
	}
	return ir.NodeFsFile{Operation: "host_watch_on", Arguments: []ir.Expression{receiver, listener}, Of: ir.Object}, nil
}

// nodeWatchUseRefusal is the refusal visitor's view of an FSWatcher's close and on: called through
// the watcher, the call, its property access and the property's name are admitted, and anywhere
// else they're NotYet. Node's are prototype methods, so a detached one runs without its watcher.
func (lowering *lowering) nodeWatchUseRefusal(node *ast.Node) (bool, error) {
	access := ast.SkipParentheses(node)
	if access.Kind == ast.KindCallExpression {
		access = ast.SkipParentheses(access.AsCallExpression().Expression)
	}
	if access.Parent != nil &&
		access.Parent.Kind == ast.KindPropertyAccessExpression &&
		access.Parent.Name() == access {
		access = access.Parent
	}
	// Most nodes are no read of a close or an on; only those ask the checker for a receiver's type.
	if access.Kind != ast.KindPropertyAccessExpression ||
		access.Name().Text() != "close" && access.Name().Text() != "on" {
		return false, nil
	}
	member := lowering.nodeHostOwnedMember(access)
	if member != nodeWatchCloseName && member != nodeWatchOnName {
		return false, nil
	}
	if node.Kind == ast.KindCallExpression {
		return true, nil
	}
	outer := access
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil &&
		outer.Parent.Kind == ast.KindCallExpression &&
		ast.SkipParentheses(outer.Parent.AsCallExpression().Expression) == access {
		return true, nil
	}
	return true, lowering.notYet(access, member+" used other than called on its watcher")
}

func init() { RegisterNodeLibraryMembers(nodeWatchName, nodeWatchCloseName, nodeWatchOnName) }
