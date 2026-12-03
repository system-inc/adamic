package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// This host slice recognizes library declarations, including import aliases.
// It borrows only strings and does not expose a mutable process object.
func (l *lowering) nodeHost(node *ast.Node) (ir.Expression, bool, error) {
	if value, found, nodeWatchFileError := l.nodeWatchFile(node); found {
		return value, true, nodeWatchFileError
	}
	if value, found, nodeWatchError := l.nodeWatch(node); found {
		return value, true, nodeWatchError
	}
	if value, found, nodeTimerError := l.nodeTimer(node); found {
		return value, true, nodeTimerError
	}
	if value, found, nodeRealpathCallError := l.nodeRealpathCall(node); found {
		return value, true, nodeRealpathCallError
	}
	if value, found, nodeStdoutWriteError := l.nodeStdoutWrite(node); found {
		return value, true, nodeStdoutWriteError
	}
	name := l.nodeLibraryMember(node)
	operation, of := "", ir.String
	switch name {
	case "node:path.join":
		operation = "host_join"
	case "node:os.tmpdir":
		operation = "host_tmpdir"
	case "node:process.Process.cwd", "node:process.cwd":
		operation = "host_cwd"
	case "node:process.Process.chdir", "node:process.chdir":
		operation, of = "host_chdir", ir.Number
	default:
		return nil, false, nil
	}
	call := node.AsCallExpression()
	if operation != "host_join" &&
		len(call.Arguments.Nodes) != map[string]int{"host_tmpdir": 0, "host_cwd": 0, "host_chdir": 1}[operation] {
		return nil, true, l.notYet(node, name+" outside the implemented host signature")
	}
	if operation == "host_chdir" {
		outer := node
		for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
			outer = outer.Parent
		}
		discarded := outer.Parent != nil && outer.Parent.Kind == ast.KindExpressionStatement
		returned := outer.Parent != nil &&
			outer.Parent.Kind == ast.KindReturnStatement &&
			l.function != nil &&
			l.function.Returns == 0
		if !discarded && !returned {
			return nil, true, l.notYet(node, name+" used as a value")
		}
	}
	args := []ir.Expression{}
	for _, argument := range call.Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, l.notYet(argument, name+" with spread arguments")
		}
		value, expressionError := l.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if value.Type() != ir.String {
			return nil, true, l.notYet(argument, name+" with non-string arguments")
		}
		args = append(args, value)
	}
	return ir.NodeFSFile{Operation: operation, Arguments: args, Of: of}, true, nil
}

func init() {
	RegisterNodeLibraryMembers(
		"node:path.join",
		"node:os.tmpdir",
		"node:process.Process.cwd",
		"node:process.Process.chdir",
		"node:process.cwd",
		"node:process.chdir",
		"node:process.process",
		"node:globals.process",
	)
}

// nodePlatformRead lowers process.platform, recognized by its library member, never its spelling,
// to a host read (#t90fcv5): the binary answers the platform it runs on, as Node does, and the answer
// is never folded into a constant at compile time. Only a plain read is admitted.
func (l *lowering) nodePlatformRead(node *ast.Node) (ir.Expression, bool, error) {
	if l.nodeLibraryMember(node) != "node:process.Process.platform" ||
		(node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression) {
		return nil, false, nil
	}
	if nodePlatformReadRefusalError := l.nodePlatformReadRefusal(node); nodePlatformReadRefusalError != nil {
		return nil, true, nodePlatformReadRefusalError
	}
	return ir.NodeFSFile{Operation: "host_platform", Of: ir.String}, true, nil
}

// nodePlatformReadRefusal names every use of process.platform but a plain read: a write, a delete,
// an optional or element read, and the member anywhere else, such as a destructured binding.
func (l *lowering) nodePlatformReadRefusal(node *ast.Node) error {
	const member = "node:process.Process.platform"
	if node.Kind != ast.KindPropertyAccessExpression {
		return l.notYet(node, member+" used as a value")
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	switch {
	case outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression:
		return l.notYet(node, member+" deleted")
	case ast.IsAssignmentTarget(outer):
		return l.notYet(node, member+" written")
	case node.Flags&ast.NodeFlagsOptionalChain != 0:
		return l.notYet(node, member+" read through an optional chain")
	}
	return nil
}

// nodePlatformUseRefusal is the refusal visitor's view of process.platform: its property name is
// part of the admitted read, the read itself is judged by nodePlatformReadRefusal, and the member
// anywhere else is NotYet. It answers for every position of the member, so, as with process.env,
// the member isn't registered: unregistered, a position this misses falls to the generic NotYet.
func (l *lowering) nodePlatformUseRefusal(node *ast.Node) (bool, error) {
	if node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.Name() == node &&
		l.nodeLibraryMember(node.Parent) == "node:process.Process.platform" {
		return true, l.nodePlatformReadRefusal(node.Parent)
	}
	if l.nodeLibraryMember(node) != "node:process.Process.platform" {
		return false, nil
	}
	return true, l.nodePlatformReadRefusal(node)
}

// nodeEnvironmentAccess recognizes the library declaration, never a receiver's spelling.
func (l *lowering) nodeEnvironmentAccess(node *ast.Node) (*ast.Node, bool) {
	node = ast.SkipParentheses(node)
	var receiver *ast.Node
	switch node.Kind {
	case ast.KindPropertyAccessExpression:
		receiver = node.AsPropertyAccessExpression().Expression
	case ast.KindElementAccessExpression:
		receiver = node.AsElementAccessExpression().Expression
	default:
		return nil, false
	}
	return receiver, l.nodeLibraryMember(receiver) == "node:process.Process.env"
}

// String unions remain strings; an undefined or non-string arm is not admitted.
func nodeEnvironmentString(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, part := range proven.Types() {
			if !nodeEnvironmentString(part) {
				return false
			}
		}
		return true
	}
	if proven.Flags()&checker.TypeFlagsIntersection != 0 {
		for _, part := range proven.Types() {
			if nodeEnvironmentString(part) {
				return true
			}
		}
		return false
	}
	return proven.Flags()&checker.TypeFlagsStringLike != 0
}

func (l *lowering) nodeEnvironmentReadRefusal(node *ast.Node) error {
	const member = "node:process.Process.env"
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	var assigned *ast.Node
	deleting := outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression
	if ast.IsAssignmentTarget(outer) && !deleting {
		if outer.Parent == nil ||
			outer.Parent.Kind != ast.KindBinaryExpression ||
			outer.Parent.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken {
			return l.notYet(node, member+" written with compound assignment or update")
		}
		assigned = outer.Parent.AsBinaryExpression().Right
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return l.notYet(node, member+" used as a value (optional chain)")
	}
	if node.Kind == ast.KindPropertyAccessExpression {
		if ir.IsNodeEnvironmentPrototypeKey(node.Name().Text()) {
			return l.notYet(node, member+
				" literal prototype key "+
				node.Name().Text()+
				" (fix: use process.env['NAME'] for a real variable, or a plain object for the method)")
		}
	} else {
		key := node.AsElementAccessExpression().ArgumentExpression
		if of, known := l.representation(l.checker.GetTypeAtLocation(key)); !known || of != ir.String {
			return l.notYet(node, member+" read with a non-string key")
		}
	}
	if assigned != nil || deleting {
		if node.Kind == ast.KindElementAccessExpression {
			key := node.AsElementAccessExpression().ArgumentExpression
			if !nodeEnvironmentString(l.checker.GetTypeAtLocation(key)) {
				return l.notYet(key, member+" mutation with a non-string key")
			}
			if key.Kind == ast.KindStringLiteral && ir.IsNodeEnvironmentPrototypeKey(key.Text()) {
				return l.notYet(key, member+" mutation with literal prototype key "+key.Text())
			}
		}
		if assigned != nil && !nodeEnvironmentString(l.checker.GetTypeAtLocation(assigned)) {
			return l.notYet(assigned, member+" written with a non-string value")
		}
	}
	return nil
}

func (l *lowering) nodeEnvironmentRead(node *ast.Node) (ir.Expression, bool, error) {
	if _, found := l.nodeEnvironmentAccess(node); !found {
		return nil, false, nil
	}
	if nodeEnvironmentReadRefusalError := l.nodeEnvironmentReadRefusal(node); nodeEnvironmentReadRefusalError != nil {
		return nil, true, nodeEnvironmentReadRefusalError
	}
	name, nodeEnvironmentKeyError := l.nodeEnvironmentKey(node)
	if nodeEnvironmentKeyError != nil {
		return nil, true, nodeEnvironmentKeyError
	}
	return ir.NodeFSFile{Operation: "host_env", Arguments: []ir.Expression{name}, Of: ir.String}, true, nil
}

// One key conversion for reads, string assignments and deletes.
func (l *lowering) nodeEnvironmentKey(node *ast.Node) (ir.Expression, error) {
	var name ir.Expression
	if node.Kind == ast.KindPropertyAccessExpression {
		name = ir.StringConstant{Index: l.constant(node.Name().Text())}
	} else {
		var expressionError error
		name, expressionError = l.expression(node.AsElementAccessExpression().ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if name.Type() != ir.String {
			return nil, l.notYet(node, "node:process.Process.env read with a non-string key")
		}
	}
	return name, nil
}

// The refusal visitor sees both process.env and its env name. Exempt them only
// as the receiver of an admitted outer read; the host object itself stays opaque.
func (l *lowering) nodeEnvironmentUseRefusal(node *ast.Node) (bool, error) {
	// Property-name tokens otherwise resolve to Node's generic Dict index signature.
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		if _, found := l.nodeEnvironmentAccess(node.Parent); found {
			return true, l.nodeEnvironmentReadRefusal(node.Parent)
		}
	}
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		if binary.OperatorToken.Kind == ast.KindInKeyword &&
			l.nodeLibraryMember(binary.Right) == "node:process.Process.env" {
			return true, l.notYet(binary.Right, "node:process.Process.env used as a value")
		}
	}
	if node.Kind == ast.KindDeleteExpression {
		target := ast.SkipParentheses(node.AsDeleteExpression().Expression)
		if _, found := l.nodeEnvironmentAccess(target); found {
			return true, l.nodeEnvironmentReadRefusal(target)
		}
		if l.nodeLibraryMember(target) == "node:process.Process.env" {
			return true, l.notYet(node, "node:process.Process.env deleted")
		}
	}
	if _, found := l.nodeEnvironmentAccess(node); found {
		return true, l.nodeEnvironmentReadRefusal(node)
	}
	if l.nodeLibraryMember(node) != "node:process.Process.env" {
		return false, nil
	}
	access := node
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		access = node.Parent
	}
	outer := access
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil {
		if receiver, found := l.nodeEnvironmentAccess(outer.Parent); found && ast.SkipParentheses(receiver) == access {
			return true, l.nodeEnvironmentReadRefusal(outer.Parent)
		}
		if outer.Parent.Kind == ast.KindDeleteExpression {
			return true, l.notYet(access, "node:process.Process.env deleted")
		}
	}
	if ast.IsAssignmentTarget(outer) {
		return true, l.notYet(access, "node:process.Process.env written")
	}
	return true, l.notYet(access, "node:process.Process.env used as a value")
}

// The namespace's native declaration is identified by the Node library symbol;
// the receiver disambiguates it from any other namespace's native member.
func (l *lowering) nodeRealpathNative(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	return node.Kind == ast.KindPropertyAccessExpression &&
		l.nodeLibraryMember(node) == "node:fs.native" &&
		l.nodeLibraryMember(node.AsPropertyAccessExpression().Expression) == "node:fs.realpathSync"
}

func (l *lowering) nodeRealpathUseRefusal(node *ast.Node) (bool, error) {
	if node.Kind == ast.KindCallExpression {
		node = ast.SkipParentheses(node.AsCallExpression().Expression)
	}
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		node = node.Parent
	}
	if l.nodeRealpathNative(node) {
		if node.Flags&ast.NodeFlagsOptionalChain != 0 || ast.IsAssignmentTarget(node) {
			return true, l.notYet(node, "node:fs.realpathSync.native outside a read or call")
		}
		return true, l.nodeRealpathReferenceRefusal(node)
	}
	if l.nodeLibraryMember(node) == "node:fs.realpathSync" {
		if node.Parent != nil && l.nodeRealpathNative(node.Parent) {
			return true, nil
		}
		return true, l.nodeRealpathReferenceRefusal(node)
	}
	return false, nil
}

func (l *lowering) nodeRealpathCall(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind != ast.KindCallExpression || !l.nodeRealpathNative(node.AsCallExpression().Expression) {
		return nil, false, nil
	}
	call := node.AsCallExpression()
	if len(call.Arguments.Nodes) != 1 {
		return nil, true, l.notYet(
			node,
			"node:fs.realpathSync.native with encoding, options, or callback arguments; need exactly one string path",
		)
	}
	argument := call.Arguments.Nodes[0]
	if argument.Kind == ast.KindSpreadElement {
		return nil, true, l.notYet(argument, "node:fs.realpathSync.native with spread arguments")
	}
	if l.checker.GetTypeAtLocation(argument).Flags()&checker.TypeFlagsStringLike == 0 {
		return nil, true, l.notYet(
			argument,
			"node:fs.realpathSync.native with a non-string path (Buffer and URL paths aren't bound yet)",
		)
	}
	value, expressionError := l.expression(argument)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value.Type() != ir.String {
		return nil, true, l.notYet(
			argument,
			"node:fs.realpathSync.native with a non-string path (Buffer and URL paths aren't bound yet)",
		)
	}
	return ir.NodeFSFile{Operation: "host_realpath", Arguments: []ir.Expression{value}, Of: ir.String}, true, nil
}

// Use the ordinary global forwarder initialization: one owned closure per program,
// with a real throwing IR body rather than an opaque intrinsic alias token.
func (l *lowering) nodeRealpathValue(node *ast.Node) (ir.Expression, bool, error) {
	plain := node.Kind != ast.KindCallExpression && l.nodeLibraryMember(node) == "node:fs.realpathSync"
	if !l.nodeRealpathNative(node) && !plain {
		return nil, false, nil
	}
	role := "host_realpath"
	if plain {
		role = "host_realpath_walk"
	}
	if expected := l.slotType(node); expected != nil {
		signatures := l.checker.GetSignaturesOfType(expected, checker.SignatureKindCall)
		valid := len(signatures) == 1
		if valid {
			signature := signatures[0]
			parameters := signature.Parameters()
			valid = signature.ThisParameter() == nil &&
				len(parameters) == 1 &&
				signature.MinArgumentCount() == 1 &&
				signature.Flags()&checker.SignatureFlagsHasRestParameter == 0 &&
				len(signature.TypeParameters()) == 0
			if valid {
				valid = l.concrete(l.checker.GetTypeOfSymbol(parameters[0])).Flags() == checker.TypeFlagsString &&
					l.concrete(l.checker.GetReturnTypeOfSignature(signature)).Flags() == checker.TypeFlagsString
			}
		}
		if !valid {
			return nil, true, l.notYet(
				node,
				"node:fs.realpathSync.native value needs exactly (path: string) => string, not "+
					l.checker.TypeToString(expected),
			)
		}
	}
	for index, function := range l.result.Functions {
		if function.Source.Role == role {
			return ir.Read{Local: l.forwarders[index], Of: ir.Closure}, true, nil
		}
	}
	index, parameter := len(l.result.Functions), len(l.result.Locals)
	l.result.Locals = append(l.result.Locals, ir.Local{Name: "path", Type: ir.String, Function: index})
	result := ir.Expression(ir.NodeFSFile{
		Operation: "host_realpath",
		Arguments: []ir.Expression{ir.Read{Local: parameter, Of: ir.String}},
		Of:        ir.String,
	})
	if plain {
		result = ir.NodeHostCall{
			Module:    "node:fs",
			Member:    "realpathSync",
			Arguments: []ir.Expression{ir.Read{Local: parameter, Of: ir.String}},
			Returns:   ir.String,
			Throws:    true,
		}
	}
	function := ir.Function{
		Name:         role + "_value",
		SourceLength: 1,
		Closure:      true,
		Parameters:   []int{parameter},
		Returns:      ir.String,
		Body:         []ir.Statement{ir.Return{Value: result}},
	}
	function.Source.Role = role
	l.result.Functions = append(l.result.Functions, function)
	held := len(l.result.Locals)
	l.result.Locals = append(
		l.result.Locals,
		ir.Local{Name: role + "_value", Type: ir.Closure, Global: true, Function: -1},
	)
	l.forwarderValues = append(l.forwarderValues, ir.Declare{Local: held, Value: ir.MakeClosure{Function: index}})
	if l.forwarders == nil {
		l.forwarders = map[int]int{}
	}
	l.forwarders[index] = held
	return ir.Read{Local: held, Of: ir.Closure}, true, nil
}

// Only a discarded one-argument write is bound, of a string or of a Uint8Array's bytes: Node's boolean
// is backpressure, while the native primitive reports blocking success. Never expose that value.
func (l *lowering) nodeStdoutWriteMember(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	return node.Kind == ast.KindPropertyAccessExpression &&
		l.nodeLibraryMember(node) == "node:net.Socket.write" &&
		l.nodeStdoutReceiver(node.AsPropertyAccessExpression().Expression)
}

// nodeStdoutReceiver reports whether node is stdout as a receiver: the library's process.stdout, or a
// const alias of it (nodeStdoutAlias).
func (l *lowering) nodeStdoutReceiver(node *ast.Node) bool {
	return l.nodeLibraryMember(node) == "node:process.Process.stdout" || l.nodeStdoutAliasOf(node) != nil
}

// nodeStdoutAlias reports whether declaration is exactly const <name> = process.stdout: a const, an
// identifier name, and an initializer that is the library's process.stdout through a plain property
// access (#1trc7d3). Such a binding is stdout itself. It's lowered to nothing, each use of it is admitted
// only as the receiver of write, isTTY or columns, as process.stdout's own are, and any other use stops by
// name (nodeStdoutUseRefusal). A let, a destructuring, a parameter or a field isn't one, and keeps the stop
// process.stdout read as a value has.
func (l *lowering) nodeStdoutAlias(declaration *ast.Node) bool {
	if declaration == nil ||
		declaration.Kind != ast.KindVariableDeclaration ||
		!ast.IsIdentifier(declaration.Name()) ||
		declaration.Parent == nil ||
		declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
		return false
	}
	initializer := declaration.Initializer()
	if initializer == nil {
		return false
	}
	initializer = ast.SkipParentheses(initializer)
	return initializer.Kind == ast.KindPropertyAccessExpression &&
		initializer.Flags&ast.NodeFlagsOptionalChain == 0 &&
		l.nodeLibraryMember(initializer) == "node:process.Process.stdout"
}

// nodeStdoutAliasOf is the alias declaration (nodeStdoutAlias) an identifier names, or nil.
func (l *lowering) nodeStdoutAliasOf(node *ast.Node) *ast.Node {
	node = ast.SkipParentheses(node)
	if !ast.IsIdentifier(node) {
		return nil
	}
	symbol := l.symbol(node)
	if symbol == nil || len(symbol.Declarations) != 1 || !l.nodeStdoutAlias(symbol.Declarations[0]) {
		return nil
	}
	return symbol.Declarations[0]
}

func (l *lowering) nodeStdoutWriteRefusal(node *ast.Node) error {
	const name = "node:process.Process.stdout.write"
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent == nil || outer.Parent.Kind != ast.KindExpressionStatement {
		return l.notYet(
			node,
			name+" used as a value: its boolean is backpressure in Node and blocking success natively",
		)
	}
	call := node.AsCallExpression()
	if node.Flags&ast.NodeFlagsOptionalChain != 0 || call.Expression.Flags&ast.NodeFlagsOptionalChain != 0 {
		return l.notYet(node, name+" through an optional chain")
	}
	if len(call.Arguments.Nodes) != 1 {
		return l.notYet(node, name+" requires exactly one string argument, without encoding or callback")
	}
	argument := call.Arguments.Nodes[0]
	if argument.Kind == ast.KindSpreadElement {
		return l.notYet(argument, name+" with spread arguments")
	}
	// A Uint8Array is written as its bytes, as Node writes it (#vndytkn): a string can't carry a byte above
	// 127 unchanged, since it's written as UTF-8. A Buffer and the other typed arrays aren't bound yet.
	if of, known := l.representation(
		l.checker.GetTypeAtLocation(argument),
	); !known || of != ir.String && of != ir.Uint8Array {
		return l.notYet(argument, name+
			" with a non-string argument other than a Uint8Array (Buffer and the other typed arrays are not bound)")
	}
	return nil
}

func (l *lowering) nodeStdoutWrite(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind != ast.KindCallExpression || !l.nodeStdoutWriteMember(node.AsCallExpression().Expression) {
		return nil, false, nil
	}
	if nodeStdoutWriteRefusalError := l.nodeStdoutWriteRefusal(node); nodeStdoutWriteRefusalError != nil {
		return nil, true, nodeStdoutWriteRefusalError
	}
	value, expressionError := l.expression(node.AsCallExpression().Arguments.Nodes[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value.Type() != ir.String && value.Type() != ir.Uint8Array {
		return nil, true, l.notYet(
			node,
			"node:process.Process.stdout.write with a non-string argument other than a Uint8Array",
		)
	}
	return ir.NodeFSFile{Operation: "host_stdout_write", Arguments: []ir.Expression{value}, Of: ir.Number}, true, nil
}

// Only stdout's library member is bound. Streams remain opaque values.
func (l *lowering) nodeStdoutIsTTYMember(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	return node.Kind == ast.KindPropertyAccessExpression &&
		l.nodeLibraryMember(node) == "node:tty.WriteStream.isTTY" &&
		l.nodeStdoutReceiver(node.AsPropertyAccessExpression().Expression)
}

func (l *lowering) nodeStdoutColumnsMember(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	return node.Kind == ast.KindPropertyAccessExpression &&
		l.nodeLibraryMember(node) == "node:tty.WriteStream.columns" &&
		l.nodeStdoutReceiver(node.AsPropertyAccessExpression().Expression)
}

func (l *lowering) nodeStdoutTTYMember(node *ast.Node) bool {
	return l.nodeStdoutIsTTYMember(node) || l.nodeStdoutColumnsMember(node)
}

func (l *lowering) nodeStdoutIsTTYRefusal(node *ast.Node) error {
	member := "isTTY"
	if l.nodeStdoutColumnsMember(node) {
		member = "columns"
	}
	name := "node:process.Process.stdout." + member
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression {
		return l.notYet(node, name+" deleted (fix: read process.stdout."+member+"; terminal status is read-only)")
	}
	if ast.IsAssignmentTarget(outer) {
		return l.notYet(node, name+" written (fix: read process.stdout."+member+"; terminal status is read-only)")
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return l.notYet(node, name+" read through an optional chain (fix: read process.stdout."+member+" directly)")
	}
	return nil
}

func (l *lowering) nodeStdoutIsTTYRead(node *ast.Node) (ir.Expression, bool, error) {
	if !l.nodeStdoutTTYMember(node) {
		return nil, false, nil
	}
	if nodeStdoutIsTtyRefusalError := l.nodeStdoutIsTTYRefusal(node); nodeStdoutIsTtyRefusalError != nil {
		return nil, true, nodeStdoutIsTtyRefusalError
	}
	if l.nodeStdoutColumnsMember(node) {
		return ir.NodeFSFile{Operation: "host_stdout_columns", Of: ir.MaybeNumber}, true, nil
	}
	return ir.NodeFSFile{Operation: "host_stdout_is_tty", Of: ir.MaybeBoolean}, true, nil
}

// The scanner sees the receiver, each property name and the call separately.
// Admit those nodes only inside this exact call, without registering stdout.
func (l *lowering) nodeStdoutUseRefusal(node *ast.Node) (bool, error) {
	if l.nodeProcessGuardedStdoutUse(node) {
		return false, nil
	}
	if node.Kind == ast.KindDeleteExpression {
		target := ast.SkipParentheses(node.AsDeleteExpression().Expression)
		if l.nodeStdoutTTYMember(target) {
			return true, l.nodeStdoutIsTTYRefusal(target)
		}
	}

	access := ast.SkipParentheses(node)
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		access = node.Parent
	}
	receiver := access
	for receiver.Parent != nil && receiver.Parent.Kind == ast.KindParenthesizedExpression {
		receiver = receiver.Parent
	}
	if receiver.Parent != nil &&
		l.nodeStdoutTTYMember(receiver.Parent) &&
		ast.SkipParentheses(receiver.Parent.AsPropertyAccessExpression().Expression) == access {
		return true, l.nodeStdoutIsTTYRefusal(receiver.Parent)
	}
	// A const alias of process.stdout is stdout itself (nodeStdoutAlias). As the receiver of write it's
	// judged by the write's own rule when the access is visited; anywhere else it stops by name, so
	// stdout stays a receiver and never a value (#yjh36rw's ruling).
	if alias := l.nodeStdoutAliasOf(access); alias != nil && access != alias.Name() {
		if receiver.Parent != nil &&
			l.nodeStdoutWriteMember(receiver.Parent) &&
			ast.SkipParentheses(receiver.Parent.AsPropertyAccessExpression().Expression) == access {
			return false, nil
		}
		return true, l.notYet(access, "node:process.Process.stdout, bound to "+
			access.Text()+
			", used other than as the receiver of write, isTTY or columns")
	}
	name := l.nodeLibraryMember(access)
	switch name {
	case "node:tty.WriteStream.isTTY", "node:tty.ReadStream.isTTY":
		if l.nodeStdoutIsTTYMember(access) {
			return true, l.nodeStdoutIsTTYRefusal(access)
		}
		receiver := "node:tty stream"
		if access.Kind == ast.KindPropertyAccessExpression {
			receiver = l.nodeLibraryMember(access.AsPropertyAccessExpression().Expression)
		}
		return true, l.notYet(access, receiver+".isTTY is not bound (fix: read process.stdout.isTTY)")
	case "node:tty.WriteStream.columns":
		if l.nodeStdoutColumnsMember(access) {
			return true, l.nodeStdoutIsTTYRefusal(access)
		}
		return true, l.notYet(
			access,
			"node:tty.WriteStream.columns on another stream (fix: read process.stdout.columns)",
		)
	case "node:tty.WriteStream.rows":
		return true, l.notYet(
			access,
			"node:tty.WriteStream.rows is not bound (fix: use process.stdout.columns for terminal width)",
		)
	}
	if name == "node:process.Process.stdout" {
		outer := access
		for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
			outer = outer.Parent
		}
		if outer.Parent != nil && l.nodeStdoutTTYMember(outer.Parent) {
			return true, l.nodeStdoutIsTTYRefusal(outer.Parent)
		}
		if outer.Parent != nil &&
			l.nodeStdoutAlias(outer.Parent) &&
			ast.SkipParentheses(outer.Parent.Initializer()) == access {
			return true, nil // const stdout = process.stdout: each use of the name is judged where it stands
		}
		if outer.Parent == nil || !l.nodeStdoutWriteMember(outer.Parent) {
			return true, l.notYet(access, "node:process.Process.stdout used as a value")
		}
		access = outer.Parent
	} else if !l.nodeStdoutWriteMember(access) {
		if access.Kind == ast.KindCallExpression && l.nodeStdoutWriteMember(access.AsCallExpression().Expression) {
			return true, l.nodeStdoutWriteRefusal(access)
		}
		return false, nil
	}
	outer := access
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil &&
		outer.Parent.Kind == ast.KindCallExpression &&
		ast.SkipParentheses(outer.Parent.AsCallExpression().Expression) == access {
		return true, l.nodeStdoutWriteRefusal(outer.Parent)
	}
	return true, l.notYet(
		access,
		"node:process.Process.stdout.write used as a value: its boolean is backpressure in Node and blocking success natively",
	)
}

// nodeWatchFile binds only the stat-polling forms used by sys.ts. The returned
// StatWatcher is not exposed: cancellation uses the original listener identity.
// An explicitly undefined interval throws ERR_INVALID_ARG_TYPE as Node does.
func (l *lowering) nodeWatchFile(node *ast.Node) (ir.Expression, bool, error) {
	name := l.nodeLibraryMember(node)
	if name != "node:fs.watchFile" && name != "node:fs.unwatchFile" {
		return nil, false, nil
	}
	call := node.AsCallExpression()
	refuse := func(why string) (ir.Expression, bool, error) { return nil, true, l.notYet(node, name+" "+why) }
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	discarded := outer.Parent != nil && outer.Parent.Kind == ast.KindExpressionStatement
	if name == "node:fs.unwatchFile" && l.function != nil && l.function.Returns == 0 && outer.Parent != nil {
		discarded = discarded ||
			outer.Parent.Kind == ast.KindReturnStatement ||
			outer.Parent.Kind == ast.KindArrowFunction && outer.Parent.Body() == outer
	}
	if !discarded {
		return refuse("used as a value; discard the result and use unwatchFile")
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return refuse("through an optional call; use a direct call")
	}
	written := call.Arguments.Nodes
	for _, argument := range written {
		if argument.Kind == ast.KindSpreadElement {
			return refuse("with spread arguments; write the arguments explicitly")
		}
	}
	if name == "node:fs.watchFile" && len(written) != 3 ||
		name == "node:fs.unwatchFile" && len(written) != 1 && len(written) != 2 {
		return refuse("outside the stat-polling signature")
	}
	path, expressionError := l.expression(written[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if path.Type() != ir.String {
		return refuse("with a non-string path; use a string")
	}
	arguments := []ir.Expression{path}
	if name == "node:fs.watchFile" {
		options := ast.SkipParentheses(written[1])
		if options.Kind != ast.KindObjectLiteralExpression {
			return refuse("with non-literal options; use {persistent, interval}")
		}
		fields := options.AsObjectLiteralExpression().Properties.Nodes
		if len(fields) != 2 {
			return refuse("outside {persistent, interval} options")
		}
		for index, key := range []string{"persistent", "interval"} {
			field := fields[index]
			if field.Kind != ast.KindPropertyAssignment || field.Name() == nil || field.Name().Text() != key {
				return refuse("outside {persistent, interval} options in that order")
			}
			value, expressionError := l.expression(field.AsPropertyAssignment().Initializer)
			if expressionError != nil {
				return nil, true, expressionError
			}
			expected := ir.Boolean
			if index == 1 {
				expected = ir.Number
			}
			if index == 1 && l.checker.GetTypeAtLocation(
				field.AsPropertyAssignment().Initializer,
			).Flags()&checker.TypeFlagsUndefined != 0 && value.Type() != ir.MaybeNumber {
				// Preserve evaluation of an undefined-only expression, with optional numeric storage.
				value = ir.Void{Value: value, Of: ir.MaybeNumber}
			}
			if value.Type() != expected && !(index == 1 && value.Type() == ir.MaybeNumber) {
				return refuse("with a non-" + typeName(expected) + " " + key)
			}
			arguments = append(arguments, value)
		}
	}
	if len(written) > 1 {
		listener := written[len(written)-1]
		if !l.nodeWatchListener(listener, map[*ast.Symbol]bool{}) {
			return refuse("with a listener outside a known (curr: Stats, prev: Stats) => void function")
		}
		signatures := l.checker.GetSignaturesOfType(l.checker.GetTypeAtLocation(listener), checker.SignatureKindCall)
		if len(signatures) != 1 ||
			len(signatures[0].Parameters()) != 2 ||
			l.checker.GetReturnTypeOfSignature(signatures[0]).Flags()&checker.TypeFlagsVoid == 0 {
			return refuse("with a listener outside (curr: Stats, prev: Stats) => void")
		}
		for _, parameter := range signatures[0].Parameters() {
			if nodeLibraryName(l.checker.GetTypeOfSymbol(parameter).Symbol()) != "node:fs.Stats" {
				return refuse("with a listener outside (curr: Stats, prev: Stats) => void")
			}
		}
		callback, expressionError := l.expression(listener)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if callback.Type() != ir.Closure {
			return refuse("with a non-closure listener")
		}
		arguments = append(arguments, callback)
	}
	operation := "host_watch_file"
	if name == "node:fs.unwatchFile" {
		operation = "host_unwatch_file"
	}
	return ir.NodeFSFile{Operation: operation, Arguments: arguments, Of: ir.Number}, true, nil
}
func init() { RegisterNodeLibraryMembers("node:fs.watchFile", "node:fs.unwatchFile") }

// Resolve const aliases to the actual function, rather than trusting a void
// callback view which can hide an owned return value or extra optional slots.
func (l *lowering) nodeWatchListener(node *ast.Node, seen map[*ast.Symbol]bool) bool {
	node = ast.SkipParentheses(node)
	if ast.IsIdentifier(node) {
		symbol := l.symbol(node)
		if symbol == nil || seen[symbol] || len(symbol.Declarations) != 1 {
			return false
		}
		seen[symbol] = true
		declaration := symbol.Declarations[0]
		if declaration.Kind == ast.KindVariableDeclaration &&
			declaration.Parent != nil &&
			declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
			value := declaration.AsVariableDeclaration().Initializer
			return value != nil && l.nodeWatchListener(value, seen)
		}
		node = declaration
	}
	if node.Kind != ast.KindFunctionDeclaration || len(node.TypeParameters()) != 0 {
		return false
	}
	if len(node.Parameters()) != 2 || node.Body() == nil {
		return false
	}
	signature := l.checker.GetSignatureFromDeclaration(node)
	if signature == nil || l.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsVoid == 0 {
		return false
	}
	for _, parameter := range node.Parameters() {
		if parameter.AsParameterDeclaration().DotDotDotToken != nil {
			return false
		}
	}
	for _, parameter := range signature.Parameters() {
		if nodeLibraryName(l.checker.GetTypeOfSymbol(parameter).Symbol()) != "node:fs.Stats" {
			return false
		}
	}
	return true
}
