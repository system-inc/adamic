package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// This host slice recognizes library declarations, including import aliases.
// It borrows only strings and does not expose a mutable process object.
func (lowering *lowering) nodeHost(node *ast.Node) (ir.Expression, bool, error) {
	if value, found, nodeWatchFileError := lowering.nodeWatchFile(node); found {
		return value, true, nodeWatchFileError
	}
	if value, found, nodeWatchError := lowering.nodeWatch(node); found {
		return value, true, nodeWatchError
	}
	if value, found, nodeTimerError := lowering.nodeTimer(node); found {
		return value, true, nodeTimerError
	}
	if value, found, nodeRealpathCallError := lowering.nodeRealpathCall(node); found {
		return value, true, nodeRealpathCallError
	}
	if value, found, nodeStdoutWriteError := lowering.nodeStdoutWrite(node); found {
		return value, true, nodeStdoutWriteError
	}
	name := lowering.nodeLibraryMember(node)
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
		return nil, true, lowering.notYet(node, name+" outside the implemented host signature")
	}
	if operation == "host_chdir" {
		outer := node
		for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
			outer = outer.Parent
		}
		discarded := outer.Parent != nil && outer.Parent.Kind == ast.KindExpressionStatement
		returned := outer.Parent != nil &&
			outer.Parent.Kind == ast.KindReturnStatement &&
			lowering.function != nil &&
			lowering.function.Returns == 0
		if !discarded && !returned {
			return nil, true, lowering.notYet(node, name+" used as a value")
		}
	}
	arguments := []ir.Expression{}
	for _, argument := range call.Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, lowering.notYet(argument, name+" with spread arguments")
		}
		value, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if value.Type() != ir.String {
			return nil, true, lowering.notYet(argument, name+" with non-string arguments")
		}
		arguments = append(arguments, value)
	}
	return ir.NodeFsFile{Operation: operation, Arguments: arguments, Of: of}, true, nil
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
func (lowering *lowering) nodePlatformRead(node *ast.Node) (ir.Expression, bool, error) {
	if lowering.nodeLibraryMember(node) != "node:process.Process.platform" ||
		(node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression) {
		return nil, false, nil
	}
	if nodePlatformReadRefusalError := lowering.nodePlatformReadRefusal(node); nodePlatformReadRefusalError != nil {
		return nil, true, nodePlatformReadRefusalError
	}
	return ir.NodeFsFile{Operation: "host_platform", Of: ir.String}, true, nil
}

// nodePlatformReadRefusal names every use of process.platform but a plain read: a write, a delete,
// an optional or element read, and the member anywhere else, such as a destructured binding.
func (lowering *lowering) nodePlatformReadRefusal(node *ast.Node) error {
	const member = "node:process.Process.platform"
	if node.Kind != ast.KindPropertyAccessExpression {
		return lowering.notYet(node, member+" used as a value")
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	switch {
	case outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression:
		return lowering.notYet(node, member+" deleted")
	case ast.IsAssignmentTarget(outer):
		return lowering.notYet(node, member+" written")
	case node.Flags&ast.NodeFlagsOptionalChain != 0:
		return lowering.notYet(node, member+" read through an optional chain")
	}
	return nil
}

// nodePlatformUseRefusal is the refusal visitor's view of process.platform: its property name is
// part of the admitted read, the read itself is judged by nodePlatformReadRefusal, and the member
// anywhere else is NotYet. It answers for every position of the member, so, as with process.env,
// the member isn't registered: unregistered, a position this misses falls to the generic NotYet.
func (lowering *lowering) nodePlatformUseRefusal(node *ast.Node) (bool, error) {
	if node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.Name() == node &&
		lowering.nodeLibraryMember(node.Parent) == "node:process.Process.platform" {
		return true, lowering.nodePlatformReadRefusal(node.Parent)
	}
	if lowering.nodeLibraryMember(node) != "node:process.Process.platform" {
		return false, nil
	}
	return true, lowering.nodePlatformReadRefusal(node)
}

// nodeEnvironmentAccess recognizes the library declaration, never a receiver's spelling.
func (lowering *lowering) nodeEnvironmentAccess(node *ast.Node) (*ast.Node, bool) {
	access := ast.SkipParentheses(node)
	var receiver *ast.Node
	switch access.Kind {
	case ast.KindPropertyAccessExpression:
		receiver = access.AsPropertyAccessExpression().Expression
	case ast.KindElementAccessExpression:
		receiver = access.AsElementAccessExpression().Expression
	default:
		return nil, false
	}
	return receiver, lowering.nodeLibraryMember(receiver) == "node:process.Process.env"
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

func (lowering *lowering) nodeEnvironmentReadRefusal(node *ast.Node) error {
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
			return lowering.notYet(node, member+" written with compound assignment or update")
		}
		assigned = outer.Parent.AsBinaryExpression().Right
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return lowering.notYet(node, member+" used as a value (optional chain)")
	}
	if node.Kind == ast.KindPropertyAccessExpression {
		if ir.IsNodeEnvironmentPrototypeKey(node.Name().Text()) {
			return lowering.notYet(node, member+
				" literal prototype key "+
				node.Name().Text()+
				" (fix: use process.env['NAME'] for a real variable, or a plain object for the method)")
		}
	} else {
		key := node.AsElementAccessExpression().ArgumentExpression
		if of, known := lowering.representation(lowering.checker.GetTypeAtLocation(key)); !known || of != ir.String {
			return lowering.notYet(node, member+" read with a non-string key")
		}
	}
	if assigned != nil || deleting {
		if node.Kind == ast.KindElementAccessExpression {
			key := node.AsElementAccessExpression().ArgumentExpression
			if !nodeEnvironmentString(lowering.checker.GetTypeAtLocation(key)) {
				return lowering.notYet(key, member+" mutation with a non-string key")
			}
			if key.Kind == ast.KindStringLiteral && ir.IsNodeEnvironmentPrototypeKey(key.Text()) {
				return lowering.notYet(key, member+" mutation with literal prototype key "+key.Text())
			}
		}
		if assigned != nil && !nodeEnvironmentString(lowering.checker.GetTypeAtLocation(assigned)) {
			return lowering.notYet(assigned, member+" written with a non-string value")
		}
	}
	return nil
}

func (lowering *lowering) nodeEnvironmentRead(node *ast.Node) (ir.Expression, bool, error) {
	if _, found := lowering.nodeEnvironmentAccess(node); !found {
		return nil, false, nil
	}
	if nodeEnvironmentReadRefusalError := lowering.nodeEnvironmentReadRefusal(
		node,
	); nodeEnvironmentReadRefusalError != nil {
		return nil, true, nodeEnvironmentReadRefusalError
	}
	name, nodeEnvironmentKeyError := lowering.nodeEnvironmentKey(node)
	if nodeEnvironmentKeyError != nil {
		return nil, true, nodeEnvironmentKeyError
	}
	return ir.NodeFsFile{Operation: "host_env", Arguments: []ir.Expression{name}, Of: ir.String}, true, nil
}

// One key conversion for reads, string assignments and deletes.
func (lowering *lowering) nodeEnvironmentKey(node *ast.Node) (ir.Expression, error) {
	var name ir.Expression
	if node.Kind == ast.KindPropertyAccessExpression {
		name = ir.StringConstant{Index: lowering.constant(node.Name().Text())}
	} else {
		var expressionError error
		name, expressionError = lowering.expression(node.AsElementAccessExpression().ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if name.Type() != ir.String {
			return nil, lowering.notYet(node, "node:process.Process.env read with a non-string key")
		}
	}
	return name, nil
}

// The refusal visitor sees both process.env and its env name. Exempt them only
// as the receiver of an admitted outer read; the host object itself stays opaque.
func (lowering *lowering) nodeEnvironmentUseRefusal(node *ast.Node) (bool, error) {
	// Property-name tokens otherwise resolve to Node's generic Dict index signature.
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		if _, found := lowering.nodeEnvironmentAccess(node.Parent); found {
			return true, lowering.nodeEnvironmentReadRefusal(node.Parent)
		}
	}
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		if binary.OperatorToken.Kind == ast.KindInKeyword &&
			lowering.nodeLibraryMember(binary.Right) == "node:process.Process.env" {
			return true, lowering.notYet(binary.Right, "node:process.Process.env used as a value")
		}
	}
	if node.Kind == ast.KindDeleteExpression {
		target := ast.SkipParentheses(node.AsDeleteExpression().Expression)
		if _, found := lowering.nodeEnvironmentAccess(target); found {
			return true, lowering.nodeEnvironmentReadRefusal(target)
		}
		if lowering.nodeLibraryMember(target) == "node:process.Process.env" {
			return true, lowering.notYet(node, "node:process.Process.env deleted")
		}
	}
	if _, found := lowering.nodeEnvironmentAccess(node); found {
		return true, lowering.nodeEnvironmentReadRefusal(node)
	}
	if lowering.nodeLibraryMember(node) != "node:process.Process.env" {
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
		if receiver, found := lowering.nodeEnvironmentAccess(
			outer.Parent,
		); found && ast.SkipParentheses(receiver) == access {
			return true, lowering.nodeEnvironmentReadRefusal(outer.Parent)
		}
		if outer.Parent.Kind == ast.KindDeleteExpression {
			return true, lowering.notYet(access, "node:process.Process.env deleted")
		}
	}
	if ast.IsAssignmentTarget(outer) {
		return true, lowering.notYet(access, "node:process.Process.env written")
	}
	return true, lowering.notYet(access, "node:process.Process.env used as a value")
}

// The namespace's native declaration is identified by the Node library symbol;
// the receiver disambiguates it from any other namespace's native member.
func (lowering *lowering) nodeRealpathNative(node *ast.Node) bool {
	member := ast.SkipParentheses(node)
	return member.Kind == ast.KindPropertyAccessExpression &&
		lowering.nodeLibraryMember(member) == "node:fs.native" &&
		lowering.nodeLibraryMember(member.AsPropertyAccessExpression().Expression) == "node:fs.realpathSync"
}

func (lowering *lowering) nodeRealpathUseRefusal(node *ast.Node) (bool, error) {
	member := node
	if member.Kind == ast.KindCallExpression {
		member = ast.SkipParentheses(member.AsCallExpression().Expression)
	}
	if member.Parent != nil &&
		member.Parent.Kind == ast.KindPropertyAccessExpression &&
		member.Parent.Name() == member {
		member = member.Parent
	}
	if lowering.nodeRealpathNative(member) {
		if member.Flags&ast.NodeFlagsOptionalChain != 0 || ast.IsAssignmentTarget(member) {
			return true, lowering.notYet(member, "node:fs.realpathSync.native outside a read or call")
		}
		return true, lowering.nodeRealpathReferenceRefusal(member)
	}
	if lowering.nodeLibraryMember(member) == "node:fs.realpathSync" {
		if member.Parent != nil && lowering.nodeRealpathNative(member.Parent) {
			return true, nil
		}
		return true, lowering.nodeRealpathReferenceRefusal(member)
	}
	return false, nil
}

func (lowering *lowering) nodeRealpathCall(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind != ast.KindCallExpression || !lowering.nodeRealpathNative(node.AsCallExpression().Expression) {
		return nil, false, nil
	}
	call := node.AsCallExpression()
	if len(call.Arguments.Nodes) != 1 {
		return nil, true, lowering.notYet(
			node,
			"node:fs.realpathSync.native with encoding, options, or callback arguments; need exactly one string path",
		)
	}
	argument := call.Arguments.Nodes[0]
	if argument.Kind == ast.KindSpreadElement {
		return nil, true, lowering.notYet(argument, "node:fs.realpathSync.native with spread arguments")
	}
	if lowering.checker.GetTypeAtLocation(argument).Flags()&checker.TypeFlagsStringLike == 0 {
		return nil, true, lowering.notYet(
			argument,
			"node:fs.realpathSync.native with a non-string path (Buffer and URL paths aren't bound yet)",
		)
	}
	value, expressionError := lowering.expression(argument)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value.Type() != ir.String {
		return nil, true, lowering.notYet(
			argument,
			"node:fs.realpathSync.native with a non-string path (Buffer and URL paths aren't bound yet)",
		)
	}
	return ir.NodeFsFile{Operation: "host_realpath", Arguments: []ir.Expression{value}, Of: ir.String}, true, nil
}

// Use the ordinary global forwarder initialization: one owned closure per program,
// with a real throwing IR body rather than an opaque intrinsic alias token.
func (lowering *lowering) nodeRealpathValue(node *ast.Node) (ir.Expression, bool, error) {
	plain := node.Kind != ast.KindCallExpression && lowering.nodeLibraryMember(node) == "node:fs.realpathSync"
	if !lowering.nodeRealpathNative(node) && !plain {
		return nil, false, nil
	}
	role := "host_realpath"
	if plain {
		role = "host_realpath_walk"
	}
	if expected := lowering.slotType(node); expected != nil {
		signatures := lowering.checker.GetSignaturesOfType(expected, checker.SignatureKindCall)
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
				valid = lowering.concrete(
					lowering.checker.GetTypeOfSymbol(parameters[0]),
				).Flags() == checker.TypeFlagsString &&
					lowering.concrete(
						lowering.checker.GetReturnTypeOfSignature(signature),
					).Flags() == checker.TypeFlagsString
			}
		}
		if !valid {
			return nil, true, lowering.notYet(
				node,
				"node:fs.realpathSync.native value needs exactly (path: string) => string, not "+
					lowering.checker.TypeToString(expected),
			)
		}
	}
	for index, function := range lowering.result.Functions {
		if function.Source.Role == role {
			return ir.Read{Local: lowering.forwarders[index], Of: ir.Closure}, true, nil
		}
	}
	index, parameter := len(lowering.result.Functions), len(lowering.result.Locals)
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: "path", Type: ir.String, Function: index})
	result := ir.Expression(ir.NodeFsFile{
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
	lowering.result.Functions = append(lowering.result.Functions, function)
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
	return ir.Read{Local: held, Of: ir.Closure}, true, nil
}

// Only a discarded one-argument write is bound, of a string or of a Uint8Array's bytes: Node's boolean
// is backpressure, while the native primitive reports blocking success. Never expose that value.
func (lowering *lowering) nodeStdoutWriteMember(node *ast.Node) bool {
	member := ast.SkipParentheses(node)
	return member.Kind == ast.KindPropertyAccessExpression &&
		lowering.nodeLibraryMember(member) == "node:net.Socket.write" &&
		lowering.nodeStdoutReceiver(member.AsPropertyAccessExpression().Expression)
}

// nodeStdoutReceiver reports whether node is stdout as a receiver: the library's process.stdout, or a
// const alias of it (nodeStdoutAlias).
func (lowering *lowering) nodeStdoutReceiver(node *ast.Node) bool {
	return lowering.nodeLibraryMember(node) == "node:process.Process.stdout" || lowering.nodeStdoutAliasOf(node) != nil
}

// nodeStdoutAlias reports whether declaration is exactly const <name> = process.stdout: a const, an
// identifier name, and an initializer that is the library's process.stdout through a plain property
// access (#1trc7d3). Such a binding is stdout itself. It's lowered to nothing, each use of it is admitted
// only as the receiver of write, isTTY or columns, as process.stdout's own are, and any other use stops by
// name (nodeStdoutUseRefusal). A let, a destructuring, a parameter or a field isn't one, and keeps the stop
// process.stdout read as a value has.
func (lowering *lowering) nodeStdoutAlias(declaration *ast.Node) bool {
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
		lowering.nodeLibraryMember(initializer) == "node:process.Process.stdout"
}

// nodeStdoutAliasOf is the alias declaration (nodeStdoutAlias) an identifier names, or nil.
func (lowering *lowering) nodeStdoutAliasOf(node *ast.Node) *ast.Node {
	unwrapped := ast.SkipParentheses(node)
	if !ast.IsIdentifier(unwrapped) {
		return nil
	}
	symbol := lowering.symbol(unwrapped)
	if symbol == nil || len(symbol.Declarations()) != 1 || !lowering.nodeStdoutAlias(symbol.Declarations()[0]) {
		return nil
	}
	return symbol.Declarations()[0]
}

func (lowering *lowering) nodeStdoutWriteRefusal(node *ast.Node) error {
	const name = "node:process.Process.stdout.write"
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent == nil || outer.Parent.Kind != ast.KindExpressionStatement {
		return lowering.notYet(
			node,
			name+" used as a value: its boolean is backpressure in Node and blocking success natively",
		)
	}
	call := node.AsCallExpression()
	if node.Flags&ast.NodeFlagsOptionalChain != 0 || call.Expression.Flags&ast.NodeFlagsOptionalChain != 0 {
		return lowering.notYet(node, name+" through an optional chain")
	}
	if len(call.Arguments.Nodes) != 1 {
		return lowering.notYet(node, name+" requires exactly one string argument, without encoding or callback")
	}
	argument := call.Arguments.Nodes[0]
	if argument.Kind == ast.KindSpreadElement {
		return lowering.notYet(argument, name+" with spread arguments")
	}
	// A Uint8Array is written as its bytes, as Node writes it (#vndytkn): a string can't carry a byte above
	// 127 unchanged, since it's written as UTF-8. A Buffer and the other typed arrays aren't bound yet.
	if of, known := lowering.representation(
		lowering.checker.GetTypeAtLocation(argument),
	); !known || of != ir.String && of != ir.Uint8Array {
		return lowering.notYet(argument, name+
			" with a non-string argument other than a Uint8Array (Buffer and the other typed arrays are not bound)")
	}
	return nil
}

func (lowering *lowering) nodeStdoutWrite(node *ast.Node) (ir.Expression, bool, error) {
	if node.Kind != ast.KindCallExpression || !lowering.nodeStdoutWriteMember(node.AsCallExpression().Expression) {
		return nil, false, nil
	}
	if nodeStdoutWriteRefusalError := lowering.nodeStdoutWriteRefusal(node); nodeStdoutWriteRefusalError != nil {
		return nil, true, nodeStdoutWriteRefusalError
	}
	value, expressionError := lowering.expression(node.AsCallExpression().Arguments.Nodes[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value.Type() != ir.String && value.Type() != ir.Uint8Array {
		return nil, true, lowering.notYet(
			node,
			"node:process.Process.stdout.write with a non-string argument other than a Uint8Array",
		)
	}
	return ir.NodeFsFile{Operation: "host_stdout_write", Arguments: []ir.Expression{value}, Of: ir.Number}, true, nil
}

// Only stdout's library member is bound. Streams remain opaque values.
func (lowering *lowering) nodeStdoutIsTtyMember(node *ast.Node) bool {
	member := ast.SkipParentheses(node)
	return member.Kind == ast.KindPropertyAccessExpression &&
		lowering.nodeLibraryMember(member) == "node:tty.WriteStream.isTTY" &&
		lowering.nodeStdoutReceiver(member.AsPropertyAccessExpression().Expression)
}

func (lowering *lowering) nodeStdoutColumnsMember(node *ast.Node) bool {
	member := ast.SkipParentheses(node)
	return member.Kind == ast.KindPropertyAccessExpression &&
		lowering.nodeLibraryMember(member) == "node:tty.WriteStream.columns" &&
		lowering.nodeStdoutReceiver(member.AsPropertyAccessExpression().Expression)
}

func (lowering *lowering) nodeStdoutTtyMember(node *ast.Node) bool {
	return lowering.nodeStdoutIsTtyMember(node) || lowering.nodeStdoutColumnsMember(node)
}

func (lowering *lowering) nodeStdoutIsTtyRefusal(node *ast.Node) error {
	member := "isTTY"
	if lowering.nodeStdoutColumnsMember(node) {
		member = "columns"
	}
	name := "node:process.Process.stdout." + member
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil && outer.Parent.Kind == ast.KindDeleteExpression {
		return lowering.notYet(
			node,
			name+" deleted (fix: read process.stdout."+member+"; terminal status is read-only)",
		)
	}
	if ast.IsAssignmentTarget(outer) {
		return lowering.notYet(
			node,
			name+" written (fix: read process.stdout."+member+"; terminal status is read-only)",
		)
	}
	if node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return lowering.notYet(
			node,
			name+" read through an optional chain (fix: read process.stdout."+member+" directly)",
		)
	}
	return nil
}

func (lowering *lowering) nodeStdoutIsTtyRead(node *ast.Node) (ir.Expression, bool, error) {
	if !lowering.nodeStdoutTtyMember(node) {
		return nil, false, nil
	}
	if nodeStdoutIsTtyRefusalError := lowering.nodeStdoutIsTtyRefusal(node); nodeStdoutIsTtyRefusalError != nil {
		return nil, true, nodeStdoutIsTtyRefusalError
	}
	if lowering.nodeStdoutColumnsMember(node) {
		return ir.NodeFsFile{Operation: "host_stdout_columns", Of: ir.MaybeNumber}, true, nil
	}
	return ir.NodeFsFile{Operation: "host_stdout_is_tty", Of: ir.MaybeBoolean}, true, nil
}

// The scanner sees the receiver, each property name and the call separately.
// Admit those nodes only inside this exact call, without registering stdout.
func (lowering *lowering) nodeStdoutUseRefusal(node *ast.Node) (bool, error) {
	if lowering.nodeProcessGuardedStdoutUse(node) {
		return false, nil
	}
	if node.Kind == ast.KindDeleteExpression {
		target := ast.SkipParentheses(node.AsDeleteExpression().Expression)
		if lowering.nodeStdoutTtyMember(target) {
			return true, lowering.nodeStdoutIsTtyRefusal(target)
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
		lowering.nodeStdoutTtyMember(receiver.Parent) &&
		ast.SkipParentheses(receiver.Parent.AsPropertyAccessExpression().Expression) == access {
		return true, lowering.nodeStdoutIsTtyRefusal(receiver.Parent)
	}
	// A const alias of process.stdout is stdout itself (nodeStdoutAlias). As the receiver of write it's
	// judged by the write's own rule when the access is visited; anywhere else it stops by name, so
	// stdout stays a receiver and never a value (#yjh36rw's ruling).
	if alias := lowering.nodeStdoutAliasOf(access); alias != nil && access != alias.Name() {
		if receiver.Parent != nil &&
			lowering.nodeStdoutWriteMember(receiver.Parent) &&
			ast.SkipParentheses(receiver.Parent.AsPropertyAccessExpression().Expression) == access {
			return false, nil
		}
		return true, lowering.notYet(access, "node:process.Process.stdout, bound to "+
			access.Text()+
			", used other than as the receiver of write, isTTY or columns")
	}
	name := lowering.nodeLibraryMember(access)
	switch name {
	case "node:tty.WriteStream.isTTY", "node:tty.ReadStream.isTTY":
		if lowering.nodeStdoutIsTtyMember(access) {
			return true, lowering.nodeStdoutIsTtyRefusal(access)
		}
		receiver := "node:tty stream"
		if access.Kind == ast.KindPropertyAccessExpression {
			receiver = lowering.nodeLibraryMember(access.AsPropertyAccessExpression().Expression)
		}
		return true, lowering.notYet(access, receiver+".isTTY is not bound (fix: read process.stdout.isTTY)")
	case "node:tty.WriteStream.columns":
		if lowering.nodeStdoutColumnsMember(access) {
			return true, lowering.nodeStdoutIsTtyRefusal(access)
		}
		return true, lowering.notYet(
			access,
			"node:tty.WriteStream.columns on another stream (fix: read process.stdout.columns)",
		)
	case "node:tty.WriteStream.rows":
		return true, lowering.notYet(
			access,
			"node:tty.WriteStream.rows is not bound (fix: use process.stdout.columns for terminal width)",
		)
	}
	if name == "node:process.Process.stdout" {
		outer := access
		for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
			outer = outer.Parent
		}
		if outer.Parent != nil && lowering.nodeStdoutTtyMember(outer.Parent) {
			return true, lowering.nodeStdoutIsTtyRefusal(outer.Parent)
		}
		if outer.Parent != nil &&
			lowering.nodeStdoutAlias(outer.Parent) &&
			ast.SkipParentheses(outer.Parent.Initializer()) == access {
			return true, nil // const stdout = process.stdout: each use of the name is judged where it stands
		}
		if outer.Parent == nil || !lowering.nodeStdoutWriteMember(outer.Parent) {
			return true, lowering.notYet(access, "node:process.Process.stdout used as a value")
		}
		access = outer.Parent
	} else if !lowering.nodeStdoutWriteMember(access) {
		if access.Kind == ast.KindCallExpression &&
			lowering.nodeStdoutWriteMember(access.AsCallExpression().Expression) {
			return true, lowering.nodeStdoutWriteRefusal(access)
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
		return true, lowering.nodeStdoutWriteRefusal(outer.Parent)
	}
	return true, lowering.notYet(
		access,
		"node:process.Process.stdout.write used as a value: its boolean is backpressure in Node and blocking success natively",
	)
}

// nodeWatchFile binds only the stat-polling forms used by sys.ts. The returned
// StatWatcher is not exposed: cancellation uses the original listener identity.
// An explicitly undefined interval throws ERR_INVALID_ARG_TYPE as Node does.
func (lowering *lowering) nodeWatchFile(node *ast.Node) (ir.Expression, bool, error) {
	name := lowering.nodeLibraryMember(node)
	if name != "node:fs.watchFile" && name != "node:fs.unwatchFile" {
		return nil, false, nil
	}
	call := node.AsCallExpression()
	refuse := func(why string) (ir.Expression, bool, error) { return nil, true, lowering.notYet(node, name+" "+why) }
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	discarded := outer.Parent != nil && outer.Parent.Kind == ast.KindExpressionStatement
	if name == "node:fs.unwatchFile" &&
		lowering.function != nil &&
		lowering.function.Returns == 0 &&
		outer.Parent != nil {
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
	path, expressionError := lowering.expression(written[0])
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
			value, expressionError := lowering.expression(field.AsPropertyAssignment().Initializer)
			if expressionError != nil {
				return nil, true, expressionError
			}
			expected := ir.Boolean
			if index == 1 {
				expected = ir.Number
			}
			if index == 1 && lowering.checker.GetTypeAtLocation(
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
		if !lowering.nodeWatchListener(listener, map[*ast.Symbol]bool{}) {
			return refuse("with a listener outside a known (curr: Stats, prev: Stats) => void function")
		}
		signatures := lowering.checker.GetSignaturesOfType(
			lowering.checker.GetTypeAtLocation(listener),
			checker.SignatureKindCall,
		)
		if len(signatures) != 1 ||
			len(signatures[0].Parameters()) != 2 ||
			lowering.checker.GetReturnTypeOfSignature(signatures[0]).Flags()&checker.TypeFlagsVoid == 0 {
			return refuse("with a listener outside (curr: Stats, prev: Stats) => void")
		}
		for _, parameter := range signatures[0].Parameters() {
			if nodeLibraryName(lowering.checker.GetTypeOfSymbol(parameter).Symbol()) != "node:fs.Stats" {
				return refuse("with a listener outside (curr: Stats, prev: Stats) => void")
			}
		}
		callback, expressionError := lowering.expression(listener)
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
	return ir.NodeFsFile{Operation: operation, Arguments: arguments, Of: ir.Number}, true, nil
}
func init() { RegisterNodeLibraryMembers("node:fs.watchFile", "node:fs.unwatchFile") }

// Resolve const aliases to the actual function, rather than trusting a void
// callback view which can hide an owned return value or extra optional slots.
// Mutates: seen is the walk's record of the aliases it has followed, shared down the aliases so one that leads
// back to itself ends the walk.
func (lowering *lowering) nodeWatchListener(node *ast.Node, seen map[*ast.Symbol]bool) bool {
	listener := ast.SkipParentheses(node)
	if ast.IsIdentifier(listener) {
		symbol := lowering.symbol(listener)
		if symbol == nil || seen[symbol] || len(symbol.Declarations()) != 1 {
			return false
		}
		seen[symbol] = true
		declaration := symbol.Declarations()[0]
		if declaration.Kind == ast.KindVariableDeclaration &&
			declaration.Parent != nil &&
			declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
			value := declaration.AsVariableDeclaration().Initializer
			return value != nil && lowering.nodeWatchListener(value, seen)
		}
		listener = declaration
	}
	if listener.Kind != ast.KindFunctionDeclaration || len(listener.TypeParameters()) != 0 {
		return false
	}
	if len(listener.Parameters()) != 2 || listener.Body() == nil {
		return false
	}
	signature := lowering.checker.GetSignatureFromDeclaration(listener)
	if signature == nil || lowering.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsVoid == 0 {
		return false
	}
	for _, parameter := range listener.Parameters() {
		if parameter.AsParameterDeclaration().DotDotDotToken != nil {
			return false
		}
	}
	for _, parameter := range signature.Parameters() {
		if nodeLibraryName(lowering.checker.GetTypeOfSymbol(parameter).Symbol()) != "node:fs.Stats" {
			return false
		}
	}
	return true
}
