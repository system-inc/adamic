package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
	"strings"
)

func init() {
	RegisterNodeLibraryMembers(
		"node:os.tmpdir",
		"node:os.platform",
		"node:os.EOL",
		"node:process.process",
		"node:globals.process",
	)
	for _, name := range []string{
		"cwd",
		"chdir",
		"argv",
		"execArgv",
		"env",
		"platform",
		"pid",
		"stdout",
		"stderr",
		"exitCode",
		"exit",
		"memoryUsage",
		"nextTick",
	} {
		RegisterNodeLibraryMembers("node:process.Process."+name, "node:process."+name)
	}
	RegisterNodeLibraryMembers(
		"node:process.MemoryUsage.heapUsed",
		"node:stream.Writable.write",
		"node:net.Socket.write",
	)
	RegisterNodeLibraryMembers("node:perf_hooks.performance", "node:performance.performance")
	for _, name := range []string{"timeOrigin", "now", "mark", "measure", "clearMarks", "clearMeasures"} {
		RegisterNodeLibraryMembers("node:perf_hooks.Performance." + name)
	}
	for _, name := range []string{"name", "entryType", "startTime", "duration"} {
		RegisterNodeLibraryMembers("node:perf_hooks.PerformanceEntry." + name)
	}
	RegisterNodeLibraryMembers(
		"node:perf_hooks.PerformanceMark.entryType",
		"node:perf_hooks.PerformanceMeasure.entryType",
	)
}

// Ambient declarations are recognized by their module and declaration, never by a user's spelling.
func (lowering *lowering) nodeProcessPath(node *ast.Node) string {
	node = ast.SkipParentheses(node)
	if ast.IsIdentifier(node) {
		// A Provided host binding the program declares reads as its model (host_bindings.go). The row is
		// matched by the symbol the name resolves to, so a local of the same name stays the local.
		if row, _ := lowering.hostBindingOf(node); row != nil && lowering.hostBindingRouted(*row) {
			return hostBindingRoute(*row)
		}
		symbol := lowering.symbol(node)
		if node.Parent != nil && node.Parent.Kind == ast.KindShorthandPropertyAssignment {
			symbol = lowering.checker.GetShorthandAssignmentValueSymbol(node.Parent)
		}
		if symbol == nil || len(symbol.Declarations) == 0 {
			return ""
		}
		for _, declaration := range symbol.Declarations {
			if load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) &&
				declaration.Kind == ast.KindModuleDeclaration {
				switch declaration.Name().Text() {
				case "node:perf_hooks":
					return "performanceModule"
				case "node:os":
					return "os"
				case "node:process":
					return "process"
				}
			}
		}
		declaration := symbol.Declarations[0]
		if !load.IsPrelude(ast.GetSourceFileOfNode(declaration)) &&
			!load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
			return ""
		}
		for parent := declaration.Parent; parent != nil; parent = parent.Parent {
			if parent.Kind == ast.KindModuleDeclaration {
				switch parent.Name().Text() {
				case "node:process", "process":
					if symbol.Name == "process" {
						return "process"
					}
					return "process." + symbol.Name
				case "node:os", "os":
					return "os." + symbol.Name
				case "node:perf_hooks", "perf_hooks":
					return symbol.Name
				}
			}
		}
		if symbol.Name == "performance" {
			return "performance"
		}
		return ""
	}
	if node.Kind == ast.KindPropertyAccessExpression {
		access := node.AsPropertyAccessExpression()
		if access.QuestionDotToken == nil {
			if path := lowering.nodeProcessPath(access.Expression); path != "" {
				if path == "performanceModule" && node.Name().Text() == "performance" {
					return "performance"
				}
				return path + "." + node.Name().Text()
			}
		}
	}
	return ""
}

// Mutations share main's declaration recognition, refusal order and key conversion.
func (lowering *lowering) nodeProcessEnvironmentMutation(node *ast.Node) (ir.Expression, bool, error) {
	node = ast.SkipParentheses(node)
	var target, assigned *ast.Node
	operation := "host_env_delete"
	if node.Kind == ast.KindBinaryExpression && node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
		target, assigned, operation = node.AsBinaryExpression().Left, node.AsBinaryExpression().Right, "host_env_set"
	} else if node.Kind == ast.KindDeleteExpression {
		target = node.AsDeleteExpression().Expression
	} else {
		return nil, false, nil
	}
	target = ast.SkipParentheses(target)
	if _, known := lowering.nodeEnvironmentAccess(target); !known {
		return nil, false, nil
	}
	if nodeEnvironmentReadRefusalError := lowering.nodeEnvironmentReadRefusal(
		target,
	); nodeEnvironmentReadRefusalError != nil {
		return nil, true, nodeEnvironmentReadRefusalError
	}
	key, nodeEnvironmentKeyError := lowering.nodeEnvironmentKey(target)
	if nodeEnvironmentKeyError != nil {
		return nil, true, nodeEnvironmentKeyError
	}
	call := ir.NodeFSFile{Operation: operation, Arguments: []ir.Expression{key}, Of: ir.Boolean}
	if assigned != nil {
		value, expressionError := lowering.expression(assigned)
		if expressionError != nil {
			return nil, true, expressionError
		}
		call.Arguments = append(call.Arguments, value)
		call.Of = ir.String
	}
	return call, true, nil
}

// Error.stackTraceLimit is Node's writable frame count on the global Error, 10 by default. Adamic
// refuses .stack, so the count is all a program can observe of it. As with process.platform the
// member isn't registered: a position nodeStackTraceLimitUseRefusal misses falls to the generic NotYet.
const nodeStackTraceLimitMember = "node:globals.ErrorConstructor.stackTraceLimit"

// nodeStackTraceLimitRefusal names every use of Error.stackTraceLimit but a plain read, or a plain =
// write of a number, through the global Error identifier.
func (lowering *lowering) nodeStackTraceLimitRefusal(node *ast.Node) error {
	if node.Kind != ast.KindPropertyAccessExpression {
		return lowering.notYet(
			node,
			nodeStackTraceLimitMember+" outside a property access (fix: read or write Error.stackTraceLimit)",
		)
	}
	if !lowering.isLibraryGlobal(node.AsPropertyAccessExpression().Expression, "Error") {
		return lowering.notYet(node, nodeStackTraceLimitMember+
			" through a receiver other than the global Error (fix: read or write Error.stackTraceLimit)")
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	switch {
	case node.Flags&ast.NodeFlagsOptionalChain != 0:
		return lowering.notYet(
			node,
			nodeStackTraceLimitMember+" read through an optional chain (fix: read Error.stackTraceLimit directly)",
		)
	case outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression:
		return lowering.notYet(node, nodeStackTraceLimitMember+" deleted (fix: assign it a number)")
	case ast.IsAssignmentTarget(outer):
		parent := outer.Parent
		if parent == nil ||
			parent.Kind != ast.KindBinaryExpression ||
			parent.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken ||
			parent.AsBinaryExpression().Left != outer {
			return lowering.notYet(
				node,
				nodeStackTraceLimitMember+" written other than by a plain = (fix: assign the computed number with =)",
			)
		}
		if of, known := lowering.representation(
			lowering.checker.GetTypeAtLocation(parent.AsBinaryExpression().Right),
		); !known || of != ir.Number {
			return lowering.notYet(
				parent.AsBinaryExpression().Right,
				nodeStackTraceLimitMember+" written with a value not typed number",
			)
		}
	}
	return nil
}

// nodeStackTraceLimitUseRefusal is the refusal visitor's view of Error.stackTraceLimit: its property
// name is part of the access, the access is judged by nodeStackTraceLimitRefusal, and the member
// anywhere else is NotYet.
func (lowering *lowering) nodeStackTraceLimitUseRefusal(node *ast.Node) (bool, error) {
	if node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.Name() == node &&
		lowering.nodeLibraryMember(node.Parent) == nodeStackTraceLimitMember {
		return true, lowering.nodeStackTraceLimitRefusal(node.Parent)
	}
	if lowering.nodeLibraryMember(node) != nodeStackTraceLimitMember {
		return false, nil
	}
	return true, lowering.nodeStackTraceLimitRefusal(node)
}

// nodeStackTraceLimit lowers a read of Error.stackTraceLimit to the runtime's stored count, and a
// plain = write of a number to a store that yields the number, as the assignment does in JavaScript.
func (lowering *lowering) nodeStackTraceLimit(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind == ast.KindBinaryExpression && node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
		target := ast.SkipParentheses(node.AsBinaryExpression().Left)
		if target.Kind != ast.KindPropertyAccessExpression ||
			lowering.nodeLibraryMember(target) != nodeStackTraceLimitMember {
			return nil, false, nil
		}
		if nodeStackTraceLimitRefusalError := lowering.nodeStackTraceLimitRefusal(
			target,
		); nodeStackTraceLimitRefusalError != nil {
			return nil, true, nodeStackTraceLimitRefusalError
		}
		value, expressionError := lowering.expression(node.AsBinaryExpression().Right)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if value.Type() != ir.Number {
			return nil, true, lowering.notYet(
				node.AsBinaryExpression().Right,
				nodeStackTraceLimitMember+" written with a value not typed number",
			)
		}
		return ir.ProcessCall{
			Operation: "setStackTraceLimit",
			Arguments: []ir.Expression{value},
			Of:        ir.Number,
		}, true, nil
	}
	if (node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression) ||
		lowering.nodeLibraryMember(node) != nodeStackTraceLimitMember {
		return nil, false, nil
	}
	if nodeStackTraceLimitRefusalError := lowering.nodeStackTraceLimitRefusal(
		node,
	); nodeStackTraceLimitRefusalError != nil {
		return nil, true, nodeStackTraceLimitRefusalError
	}
	return ir.ProcessCall{Operation: "stackTraceLimit", Of: ir.Number}, true, nil
}

func (lowering *lowering) nodeProcessValue(node *ast.Node) (ir.Expression, bool, error) {

	if value, known, nodeProcessEnvironmentMutationError := lowering.nodeProcessEnvironmentMutation(node); known {
		return value, known, nodeProcessEnvironmentMutationError
	}
	if value, known, nodeStackTraceLimitError := lowering.nodeStackTraceLimit(node); known {
		return value, known, nodeStackTraceLimitError
	}
	if value, known, nodeGlobalsValueError := lowering.nodeGlobalsValue(node); known {
		return value, known, nodeGlobalsValueError
	}
	if value, known, nodeCommonJsRequireValueError := lowering.nodeCommonJSRequireValue(node); known {
		return value, known, nodeCommonJsRequireValueError
	}
	if value, known, nodeCommonJsModuleValueError := lowering.nodeCommonJSModuleValue(node); known {
		return value, known, nodeCommonJsModuleValueError
	}
	if node.Kind == ast.KindPrefixUnaryExpression {
		outer := node.AsPrefixUnaryExpression()
		inner := ast.SkipParentheses(outer.Operand)
		if outer.Operator == ast.KindExclamationToken && inner.Kind == ast.KindPrefixUnaryExpression {
			innerPrefix := inner.AsPrefixUnaryExpression()
			if innerPrefix.Operator == ast.KindExclamationToken &&
				lowering.processPath(innerPrefix.Operand) == "process.nextTick" {
				return ir.ProcessCall{Operation: "nextTickFeature", Of: ir.Boolean}, true, nil
			}
		}
	}

	if node.Kind == ast.KindPropertyAccessExpression &&
		hostBindingProcessAbsent(node.Name().Text()) &&
		lowering.processPath(node) == "process."+node.Name().Text() {
		// processPath admits only static host receivers here; a receiver with effects stays stopped.
		// No process object slot is read, on any target: browser (#zqz01vh, Adamic and Lower, Nov 8 2026)
		// and recordreplay (#b7phwab, Adamic on #b5w3ycg, Nov 7 2026).
		of, known := lowering.representation(lowering.checker.GetTypeAtLocation(node))
		if !known {
			return nil, true, lowering.notYet(node, "process."+node.Name().Text()+" with an unrepresented type")
		}
		return fit(ir.Undefined{Of: ir.Object}, of), true, nil
	}
	if node.Kind == ast.KindTypeOfExpression {
		operand := node.AsTypeOfExpression().Expression
		if lowering.nodeProcessHostBinding(operand) {
			return ir.StringConstant{Index: lowering.constant("object")}, true, nil
		}
		path := lowering.processPath(operand)
		if path == "" {
			path = lowering.nodeProcessPath(operand)
		}
		switch path {
		case "process.nextTick", "performance.now", "performance.mark", "performance.measure", "performance.clearMarks", "performance.clearMeasures", "process.cwd", "process.memoryUsage":
			return ir.StringConstant{Index: lowering.constant("function")}, true, nil
		}
	}
	path := lowering.processPath(node)
	if path == "" {
		path = lowering.nodeProcessPath(node)
	}
	call := ir.ProcessCall{}
	if node.Kind == ast.KindCallExpression {
		written := node.AsCallExpression()
		path = lowering.processPath(written.Expression)
		if path == "" {
			path = lowering.nodeProcessPath(written.Expression)
		}
		count, minimum := 0, 0
		switch path {
		case "process.cwd", "os.platform", "os.tmpdir":
			call.Operation, call.Of = "cwd", ir.String
			if path == "os.platform" {
				call.Operation = "platform"
			} else if path == "os.tmpdir" {
				call.Operation = "tmpdir"
			}
		case "process.chdir":
			call.Operation, call.Of, count, minimum = "chdir", ir.Object, 1, 1
		case "process.memoryUsage":
			call.Operation, call.Of = "memoryUsage", ir.Object
		case "process.stdout.write":
			if node.Parent == nil || node.Parent.Kind != ast.KindExpressionStatement {
				return nil, true, lowering.notYet(node, "observing the backpressure return of process.stdout.write")
			}
			call.Operation, call.Of, count, minimum = "stdoutWrite", ir.Object, 1, 1
		case "performance.now":
			call.Operation, call.Of = "now", ir.Number
		case "performance.mark":
			call.Operation, call.Of, count, minimum = "mark", ir.Object, 1, 1
		case "performance.measure":
			call.Operation, call.Of, count, minimum = "measure", ir.Object, 3, 1
		case "performance.clearMarks":
			call.Operation, call.Of, count = "clearMarks", ir.Object, 1
		case "performance.clearMeasures":
			call.Operation, call.Of, count = "clearMeasures", ir.Object, 1
		default:
			if strings.HasPrefix(path, "os.") || strings.HasPrefix(path, "performance.") {
				return nil, true, lowering.notYet(node, path)
			}
			return nil, false, nil
		}
		if len(written.Arguments.Nodes) < minimum || len(written.Arguments.Nodes) > count {
			return nil, true, lowering.notYet(node, path+" with arguments outside the census contract")
		}
		for _, argument := range written.Arguments.Nodes {
			value, expressionError := lowering.expression(argument)
			if expressionError != nil {
				return nil, true, expressionError
			}
			if _, absent := value.(ir.Undefined); !absent && value.Type() != ir.String {
				return nil, true, lowering.notYet(argument, path+" with a non-string argument")
			}
			if _, absent := value.(ir.Undefined); absent {
				value = ir.Undefined{Of: ir.String}
			}
			call.Arguments = append(call.Arguments, value)
		}
		for len(call.Arguments) < count {
			call.Arguments = append(call.Arguments, ir.Undefined{Of: ir.String})
		}
		return call, true, nil
	}
	switch path {
	case "os":
		return nil, true, lowering.notYet(node, "node:os namespace as a first-class value")
	case "performanceModule":
		parent := node.Parent
		if parent == nil ||
			parent.Kind != ast.KindVariableDeclaration ||
			parent.Name().Kind != ast.KindObjectBindingPattern {
			return nil, true, lowering.notYet(
				node,
				"node:perf_hooks namespace as a value outside performance destructuring",
			)
		}
		for _, binding := range parent.Name().AsBindingPattern().Elements.Nodes {
			name := binding.Name().Text()
			if binding.AsBindingElement().PropertyName != nil {
				name = binding.AsBindingElement().PropertyName.Text()
			}
			if name != "performance" {
				return nil, true, lowering.notYet(node, "node:perf_hooks."+name)
			}
		}
		lowering.result.ClosuresMayThrow = true
		return ir.ObjectLiteral{
			Fields: []ir.Field{{Name: "performance", Value: ir.ProcessCall{Operation: "performance", Of: ir.Object}}},
		}, true, nil
	case "performance":
		lowering.result.ClosuresMayThrow = true
		call.Operation, call.Of = "performance", ir.Object
	case "process.platform":
		call.Operation, call.Of = "platform", ir.String
	case "process.pid":
		call.Operation, call.Of = "pid", ir.Number
	case "process.argv":
		call.Operation, call.Of = "argv", ir.Array
	case "process.execArgv":
		call.Operation, call.Of = "execArgv", ir.Array
	case "process.stdout._handle":
		if stop := lowering.stdoutHandleView(node); stop != "" {
			return nil, true, lowering.notYet(node, stop)
		}
		// Its setBlocking throws Illegal invocation called detached, a host closure no function of
		// the program's stands for (#0bxc4jh).
		lowering.result.ClosuresMayThrow = true
		call.Operation, call.Of = "handle", ir.Object
	case "os.EOL":
		call.Operation, call.Of = "eol", ir.String
	case "performance.timeOrigin":
		call.Operation, call.Of = "timeOrigin", ir.Number
	default:
		if strings.HasPrefix(path, "os.") || strings.HasPrefix(path, "performance.") {
			return nil, true, lowering.notYet(node, path)
		}
		return nil, false, nil
	}
	if to, known := lowering.representation(lowering.checker.GetTypeAtLocation(node)); known {
		return fit(call, to), true, nil
	}
	return call, true, nil
}

func (lowering *lowering) nodeProcessMethodObservation(node *ast.Node) bool {
	if lowering.nodeCaptureStackTraceRead(node) {
		return true
	}
	path := lowering.processPath(node)
	if path == "process.nextTick" && node.Parent != nil && node.Parent.Kind == ast.KindPrefixUnaryExpression {
		inner := node.Parent.AsPrefixUnaryExpression()
		outer := node.Parent.Parent
		if inner.Operator == ast.KindExclamationToken &&
			outer != nil &&
			outer.Kind == ast.KindPrefixUnaryExpression &&
			outer.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
			return true
		}
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent == nil || outer.Parent.Kind != ast.KindTypeOfExpression {
		return false
	}
	if node.Kind == ast.KindPropertyAccessExpression && node.Name().Text() == "setBlocking" {
		receiver := ast.SkipParentheses(node.AsPropertyAccessExpression().Expression)
		if ast.IsIdentifier(receiver) {
			symbol := lowering.symbol(receiver)
			if symbol != nil {
				for _, declaration := range symbol.Declarations {
					if declaration.Kind == ast.KindVariableDeclaration &&
						declaration.AsVariableDeclaration().Initializer != nil &&
						lowering.processPath(
							declaration.AsVariableDeclaration().Initializer,
						) == "process.stdout._handle" {
						return true
					}
				}
			}
		}
	}
	path = lowering.nodeProcessPath(node)
	if path == "" {
		path = lowering.processPath(node)
	}
	if name := lowering.nodeLibraryMember(node); strings.HasPrefix(name, "node:perf_hooks.Performance.") {
		path = "performance." + node.Name().Text()
	}
	switch path {
	case "process.nextTick", "process.cwd", "process.memoryUsage", "performance.now", "performance.mark", "performance.measure", "performance.clearMarks", "performance.clearMeasures":
		return true
	}
	return false
}

// Only the external environment has deletable keys; ordinary object shapes remain fixed.
func (lowering *lowering) nodeProcessEnvironmentDelete(node *ast.Node) bool {
	if node.Kind != ast.KindDeleteExpression {
		return false
	}
	_, known := lowering.nodeEnvironmentAccess(node.AsDeleteExpression().Expression)
	return known
}

// A presence descriptor is narrower than a callable method implementation.
// These static host receivers have no evaluation effects; arbitrary typed objects
// still use the compiler's receiver evaluation and runtime method lookup.
func (lowering *lowering) nodeProcessMethodPresence(node *ast.Node) (ir.Expression, bool) {
	if lowering.nodeFSRealpathPresence(node) {
		return ir.BooleanConstant{Value: true}, true
	}
	path := lowering.processPath(node)
	if path == "" {
		path = lowering.nodeProcessPath(node)
	}
	// tsc's probe redeclares the global process with its official NodeJS type.
	// An ambient global of another name, or a user method merely named nextTick,
	// is not evidence of this host's process object.
	if path == "" &&
		node.Kind == ast.KindPropertyAccessExpression &&
		lowering.nodeProcessHostBinding(node.AsPropertyAccessExpression().Expression) {
		switch lowering.nodeLibraryMember(node) {
		case "node:process.Process.nextTick", "node:process.Process.cwd", "node:process.Process.memoryUsage":
			path = "process." + node.Name().Text()
		}
	}
	switch path {
	case "process.nextTick":
		// This is only the Node-like feature observation, not callback scheduling.
		return ir.ProcessCall{Operation: "nextTickFeature", Of: ir.Boolean}, true
	case "process.cwd", "process.memoryUsage", "performance.now", "performance.mark", "performance.measure", "performance.clearMarks", "performance.clearMeasures":
		return ir.BooleanConstant{Value: true}, true
	}
	return nil, false
}

// An ambient declaration of the official process global names the host binding,
// not a null-initialized user object. A different name or user type proves nothing.
func (lowering *lowering) nodeProcessHostBinding(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	if lowering.processPath(node) == "process" {
		return true
	}
	if !ast.IsIdentifier(node) || node.Text() != "process" {
		return false
	}
	binding := lowering.symbol(node)
	if binding == nil {
		return false
	}
	host := lowering.checker.GetTypeAtLocation(node).Symbol()
	if host == nil || host.Name != "Process" {
		return false
	}
	official := false
	for _, declaration := range host.Declarations {
		official = official || load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration))
	}
	if !official {
		return false
	}
	for _, declaration := range binding.Declarations {
		for at := declaration; at != nil && at.Kind != ast.KindSourceFile; at = at.Parent {
			if ast.HasSyntacticModifier(at, ast.ModifierFlagsAmbient) {
				return true
			}
		}
	}
	return false
}

// sys.ts reads the native variant from its static fs module. Never erase an
// arbitrary receiver expression merely because it has realpathSync's type.
func (lowering *lowering) nodeFSRealpathPresence(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	if node.Kind != ast.KindPropertyAccessExpression || node.Name().Text() != "native" {
		return false
	}
	function := ast.SkipParentheses(node.AsPropertyAccessExpression().Expression)
	module, member := lowering.nodeHostMember(function)
	if module != "node:fs" || member != "realpathSync" {
		return false
	}
	if ast.IsIdentifier(function) {
		symbol := lowering.symbol(function)
		return symbol != nil &&
			symbol.Name == "realpathSync" &&
			len(symbol.Declarations) > 0 &&
			load.IsNodeLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0]))
	}
	if function.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	receiver := ast.SkipParentheses(function.AsPropertyAccessExpression().Expression)
	if !ast.IsIdentifier(receiver) {
		return false
	}
	symbol := lowering.symbol(receiver)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations {
		if declaration.Kind == ast.KindModuleDeclaration && load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
			name := declaration.Name().Text()
			if name == "fs" || name == "node:fs" {
				return true
			}
		}
	}
	return false
}

// Const aliases keep the full overloaded Node declaration. Its options overload
// must not reach the string-only native closure ABI through a generic method call.
func (lowering *lowering) nodeProcessSignature(node *ast.Node) error {
	if node.Kind != ast.KindCallExpression {
		return nil
	}
	name := lowering.nodeLibraryMember(node)
	prefix := "node:perf_hooks.Performance."
	if !strings.HasPrefix(name, prefix) {
		return nil
	}
	member := strings.TrimPrefix(name, prefix)
	minimum, maximum := 0, 0
	switch member {
	case "now":
	case "mark":
		minimum, maximum = 1, 1
	case "measure":
		minimum, maximum = 1, 3
	case "clearMarks", "clearMeasures":
		maximum = 1
	default:
		return lowering.notYet(node, "performance."+member)
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) < minimum || len(arguments) > maximum {
		return lowering.notYet(node, "performance."+member+" outside the string host contract")
	}
	var stringArgument func(*checker.Type, bool) bool
	stringArgument = func(proven *checker.Type, optional bool) bool {
		if proven.Flags()&checker.TypeFlagsUnion != 0 {
			for _, part := range proven.Types() {
				if !stringArgument(part, optional) {
					return false
				}
			}
			return true
		}
		return proven.Flags()&checker.TypeFlagsStringLike != 0 ||
			optional && proven.Flags()&checker.TypeFlagsUndefined != 0
	}
	for index, argument := range arguments {
		if argument.Kind == ast.KindSpreadElement ||
			!stringArgument(lowering.checker.GetTypeAtLocation(argument), index >= minimum) {
			return lowering.notYet(argument, "performance."+member+" with an argument outside the string host ABI")
		}
	}
	return nil
}

// Structural interfaces can hide the overloaded declaration. Once a program
// holds performance, unresolved calls and writes to its slot names must retain
// the runtime's string/number ABI; otherwise refuse before C emission.
func (lowering *lowering) nodeProcessStorageABI(modules []*ast.SourceFile) error {
	host := false
	var failure string
	check := func(statements []ir.Statement) {
		walk(statements, func(value any) bool {
			if call, ok := value.(ir.ProcessCall); ok && call.Operation == "performance" {
				host = true
			}
			switch node := value.(type) {
			case ir.SetProperty:
				switch node.Name {
				case "timeOrigin", "now", "mark", "measure", "clearMarks", "clearMeasures":
					failure = "writing performance host slots through a structural view"
				}
			case ir.CallClosure:
				// A narrowed performance.mark(...) is the same host call (ir.MethodCallee).
				property, _, ok := ir.MethodCallee(node.Closure)
				if !ok {
					break
				}
				minimum, maximum, returns := 0, 0, ir.Number
				switch property.Name {
				case "now":
				case "mark":
					minimum, maximum, returns = 1, 1, ir.Object
				case "measure":
					minimum, maximum, returns = 1, 3, ir.Object
				case "clearMarks", "clearMeasures":
					maximum, returns = 1, 0
				default:
					break
				}
				if property.Name != "now" &&
					property.Name != "mark" &&
					property.Name != "measure" &&
					property.Name != "clearMarks" &&
					property.Name != "clearMeasures" {
					break
				}
				valid := len(node.Arguments) >= minimum && len(node.Arguments) <= maximum
				for index, argument := range node.Arguments {
					_, absent := argument.(ir.Undefined)
					valid = valid && argument.Type() == ir.String && (!absent || index >= minimum)
				}
				for _, spread := range node.Spread {
					valid = valid && !spread
				}
				valid = valid && (node.Returns == returns || returns == ir.Object && node.Returns == 0)
				if !valid {
					failure = "indirect performance." + property.Name + " outside the string host ABI"
				}
			}
			return true
		})
	}
	check(lowering.result.Main)
	for _, function := range lowering.result.Functions {
		check(function.Body)
	}
	if host && failure != "" {
		return lowering.notYet(modules[0].AsNode(), failure)
	}
	return nil
}

// The narrow process adapter owns only the optional stdout handle.
// Keep the raw stdout scanner's refusals for all other stream observations.
func (lowering *lowering) nodeProcessGuardedStdoutUse(node *ast.Node) bool {
	outer := node
	if outer.Parent != nil && outer.Parent.Kind == ast.KindPropertyAccessExpression && outer.Parent.Name() == outer {
		outer = outer.Parent
	}
	for outer.Parent != nil {
		parent := outer.Parent
		if parent.Kind == ast.KindParenthesizedExpression ||
			parent.Kind == ast.KindAsExpression ||
			parent.Kind == ast.KindPropertyAccessExpression && parent.AsPropertyAccessExpression().Expression == outer {
			outer = parent
			continue
		}
		break
	}
	return lowering.processPath(outer) == "process.stdout._handle"
}

// stdoutHandleSetBlockingValue is the stop's words for setBlocking read off stdout's handle as a value.
const stdoutHandleSetBlockingValue = "a read of process.stdout._handle's setBlocking as a value (Node's needs the handle as its receiver, and a detached call throws)"

// stdoutHandleOrigin says whether node's value came from process.stdout._handle, judged by where it
// came from and never by the view type a program declares for it. It follows parentheses, as,
// satisfies and a non-null !, and a const whose one declaration names it and whose initializer is
// one of those. A let, a var, a parameter, a field, a destructured binding or a call's result isn't
// followed, so a setBlocking read off one of those stays as it was.
func (lowering *lowering) stdoutHandleOrigin(node *ast.Node, depth int) bool {
	if node == nil || depth > 32 {
		return false
	}
	node = ast.SkipOuterExpressions(node, ast.OEKParentheses|ast.OEKAssertions)
	if ast.IsIdentifier(node) {
		symbol := lowering.symbol(node)
		if symbol != nil && len(symbol.Declarations) == 1 {
			declaration := symbol.Declarations[0]
			if declaration.Kind == ast.KindVariableDeclaration &&
				ast.IsIdentifier(declaration.Name()) &&
				declaration.Parent != nil &&
				declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
				return lowering.stdoutHandleOrigin(declaration.Initializer(), depth+1)
			}
		}
	}
	return lowering.processPath(node) == "process.stdout._handle"
}

// stdoutHandleSetBlockingRefusal stops a read of setBlocking off stdout's handle anywhere but a
// call's callee (a non-null asserted one, handle.setBlocking!(true), among them: it keeps its object,
// assertedCallee), a truthiness test or a typeof (#5abf5v8). Node's handle is a Pipe or a TTY whose
// setBlocking is its prototype's and needs the handle as its receiver, so a detached call throws
// TypeError: Illegal invocation. Both backends' handle now holds a closure that throws the same
// whatever road reaches it (#0bxc4jh), so this is the early, named answer on the roads the origin
// walk follows. A typeof reads the value without calling it, as node_process_terminal.a does. A
// write or a delete isn't a read and stays as it was.
func (lowering *lowering) stdoutHandleSetBlockingRefusal(node *ast.Node) error {
	switch node.Kind {
	case ast.KindPropertyAccessExpression:
		if node.Name().Text() != "setBlocking" ||
			!lowering.stdoutHandleOrigin(node.AsPropertyAccessExpression().Expression, 0) {
			return nil
		}
	case ast.KindElementAccessExpression:
		argument := node.AsElementAccessExpression().ArgumentExpression
		if !ast.IsStringLiteralLike(argument) ||
			argument.Text() != "setBlocking" ||
			!lowering.stdoutHandleOrigin(node.AsElementAccessExpression().Expression, 0) {
			return nil
		}
	case ast.KindBindingElement:
		// const { setBlocking } = handle binds the bare function.
		element := node.AsBindingElement()
		pattern := node.Parent
		if element.DotDotDotToken != nil ||
			pattern == nil ||
			pattern.Kind != ast.KindObjectBindingPattern ||
			pattern.Parent == nil ||
			pattern.Parent.Kind != ast.KindVariableDeclaration {
			return nil
		}
		name := node.PropertyNameOrName()
		if !(ast.IsIdentifier(name) || ast.IsStringLiteralLike(name)) ||
			name.Text() != "setBlocking" ||
			!lowering.stdoutHandleOrigin(pattern.Parent.Initializer(), 0) {
			return nil
		}
		return lowering.notYet(node, stdoutHandleSetBlockingValue)
	default:
		return nil
	}
	outer := realpathParent(node)
	if called(node) ||
		node.Kind == ast.KindPropertyAccessExpression && assertedCallee(node) ||
		truthinessOperand(node) ||
		ast.IsAssignmentTarget(outer) {
		return nil
	}
	if outer.Parent != nil &&
		(outer.Parent.Kind == ast.KindTypeOfExpression || outer.Parent.Kind == ast.KindDeleteExpression) {
		return nil
	}
	return lowering.notYet(node, stdoutHandleSetBlockingValue)
}

// stdoutHandleComputedCall and stdoutHandleBind are stdoutHandleUnheldRefusal's words. The first names
// a computed-key call, so #17pfbkk, which lowers o['m']() as o.m(), finds and lifts it.
const (
	stdoutHandleComputedCall = "a call through a computed key naming setBlocking in a program that reads process.stdout._handle (Node calls the handle's with it as the receiver, and this call would reach it without one)"
	stdoutHandleBind         = "a bind of a field named setBlocking in a program that reads process.stdout._handle (Node's bound call has the handle as its receiver, and this one would reach it without one)"
)

// stdoutHandleUnheldRefusal stops the two call roads on which a call of the handle's setBlocking would
// reach its closure without its object, wherever that object came from, so on roads
// stdoutHandleOrigin doesn't follow too (a parameter, a field, a call's result): a call through a
// computed key whose type is the string literal setBlocking, o['setBlocking']() or o[key](), which
// callClosure keeps on the plain road; and o.setBlocking.bind(...), whose bound call carries no
// receiver to the handle's test. Node calls both with the object as this, and blocks off the handle,
// where this head's closure would throw Illegal invocation (Runtime's must 2 on #0bxc4jh, Lower's
// ruling (b)). Only a program that reads the handle is asked, since only there can the closure be
// the one reached; the name test comes first, so the scan runs only on a call that names it.
func (lowering *lowering) stdoutHandleUnheldRefusal(node *ast.Node) error {
	if node.Kind != ast.KindCallExpression {
		return nil
	}
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if callee.Kind == ast.KindNonNullExpression {
		callee = ast.SkipParentheses(callee.AsNonNullExpression().Expression)
	}
	words := ""
	switch callee.Kind {
	case ast.KindElementAccessExpression:
		if !keyMayNameSetBlocking(
			lowering.checker,
			lowering.checker.GetTypeAtLocation(callee.AsElementAccessExpression().ArgumentExpression),
			0,
		) {
			return nil
		}
		words = stdoutHandleComputedCall
	case ast.KindPropertyAccessExpression:
		if callee.Name().Text() != "bind" ||
			!lowering.namesSetBlocking(callee.AsPropertyAccessExpression().Expression) {
			return nil
		}
		words = stdoutHandleBind
	default:
		return nil
	}
	if !lowering.readsStdoutHandle() {
		return nil
	}
	return lowering.notYet(callee, words)
}

// namesSetBlocking says whether node, through parentheses and assertions, reads a field that may be
// named setBlocking: o.setBlocking, or o[k] with a key keyMayNameSetBlocking admits.
func (lowering *lowering) namesSetBlocking(node *ast.Node) bool {
	node = ast.SkipOuterExpressions(node, ast.OEKParentheses|ast.OEKAssertions)
	switch node.Kind {
	case ast.KindPropertyAccessExpression:
		return node.Name().Text() == "setBlocking"
	case ast.KindElementAccessExpression:
		return keyMayNameSetBlocking(
			lowering.checker,
			lowering.checker.GetTypeAtLocation(node.AsElementAccessExpression().ArgumentExpression),
			0,
		)
	}
	return false
}

// keyMayNameSetBlocking says whether a key of type key may be the name setBlocking: the string
// literal itself, a union with it among its members, which element_access_fields.go lowers as one read
// per name (Runtime's must A on #0bxc4jh), or a type parameter or other generic whose base constraint
// may be. A key it can't read that way isn't setBlocking by type, and lowering reads it by its own rules;
// one nested past eight levels is taken to name it.
func keyMayNameSetBlocking(checks *checker.Checker, key *checker.Type, depth int) bool {
	if key == nil {
		return false
	}
	if depth > 8 {
		// A key this deep may still name it, so it fails closed (Runtime's should on #0bxc4jh).
		return true
	}
	switch {
	case key.Flags()&checker.TypeFlagsStringLiteral != 0:
		name, isText := key.AsLiteralType().Value().(string)
		return isText && name == "setBlocking"
	case key.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range key.Types() {
			if keyMayNameSetBlocking(checks, member, depth+1) {
				return true
			}
		}
		return false
	case key.Flags()&(checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess|checker.TypeFlagsConditional|checker.TypeFlagsIntersection) != 0:
		constraint := checks.GetBaseConstraintOfType(key)
		return constraint != nil && constraint != key && keyMayNameSetBlocking(checks, constraint, depth+1)
	}
	return false
}

// readsStdoutHandle says whether any module the program lowers reads process.stdout._handle: every one
// in moduleOrder's order, the list the refusal walk and namespaceInitialization are handed, never
// load's Files(), which holds only the roots, since tsc reads the handle in sys.ts, which isn't one
// (Lower's must on #0bxc4jh). moduleOrder holds its answer per entry, so asking it here makes no new
// side effect; where it refused, the program never reaches this walk, and the answer fails closed.
func (lowering *lowering) readsStdoutHandle() bool {
	modules, moduleOrderError := lowering.moduleOrder(lowering.entry)
	if moduleOrderError != nil {
		return true
	}
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		// processPath reads process.stdout['_handle'] as the handle too (process.go), and lowering makes it
		// one (Runtime's must B on #0bxc4jh).
		if (node.Kind == ast.KindPropertyAccessExpression && node.Name().Text() == "_handle" ||
			node.Kind == ast.KindElementAccessExpression) && lowering.processPath(node) == "process.stdout._handle" {
			found = true
		}
		return found || node.ForEachChild(visit)
	}
	for _, module := range modules {
		if module.AsNode().ForEachChild(visit) {
			return true
		}
	}
	return found
}

func init() {
	refusalRules.register(850, "stdoutHandleSetBlockingRefusal", (*lowering).stdoutHandleSetBlockingRefusal)
	refusalRules.register(851, "stdoutHandleUnheldRefusal", (*lowering).stdoutHandleUnheldRefusal)
}
