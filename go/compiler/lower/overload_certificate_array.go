package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// Certificate A (Adamic's ruling on #5fws6q8): an overload whose result is narrower than its
// implementation's is served when the implementation returns a fresh array it built only by pushing,
// in one for-of over an iterable parameter, each element or the element mapped by an optional mapper
// parameter the bare `map ?` test selects. tsc's core.ts arrayFrom is the shape:
//
//	const result: (T | U)[] = [];
//	for (const value of iterator) {
//	    result.push(map ? map(value) : value);
//	}
//	return result;
//
// Under an overload with no mapper the array holds only elements, and under one whose mapper is required
// only mapped values. That reading takes the overload's arguments as exactly what the caller passed,
// which holds only at a direct call the checker resolved to that overload. So the certificate erases the
// result's check per call, never per declaration: overloadCertificateCall stops every other entry, and an
// array result can't be checked at a call, so each one is NotYet there. The certificate is a fact about
// values, never about how they're held: a direct call is erased only where the implementation's instance
// at that call stores its result as the call reads it (overloadCertificateStorage), since arrayFrom's
// instance at T = string, U = number builds a (string | number)[] of boxed unions the call would read as
// number[] (Lower's probe J-h37mw8d on #5fws6q8). Certificate B (lowering_overload_certificate_map.go) reads its own
// shape and shares this file's frame, confinement and gate.

// overloadArrayShape is what certificate A reads from an implementation's body.
type overloadArrayShape struct {
	// local is the fresh array the body returns, and element the for-of's const binding.
	local, element *ast.Symbol
	// iterable is the index of the parameter the loop reads, and mapper of the parameter the bare test
	// selects, or -1 when no push maps.
	iterable, mapper int
	// bare is whether some push is the element itself, and mapped whether some push is
	// map ? map(element) : element.
	bare, mapped bool
}

// overloadCertificateFunction is whether implementation is a function declaration with a body whose call
// runs that body to its result: not async, whose result is a promise, and not a generator, whose result is
// an iterator.
func overloadCertificateFunction(implementation *ast.Node) bool {
	return implementation != nil &&
		implementation.Kind == ast.KindFunctionDeclaration &&
		implementation.Body() != nil &&
		!ast.HasSyntacticModifier(implementation, ast.ModifierFlagsAsync) &&
		!generatorDeclaration(implementation)
}

// overloadConstDeclaration is statement's one declaration when statement is a const declaring one name,
// or nil.
func overloadConstDeclaration(statement *ast.Node) *ast.Node {
	if statement.Kind != ast.KindVariableStatement {
		return nil
	}
	list := statement.AsVariableStatement().DeclarationList
	declarations := list.AsVariableDeclarationList().Declarations.Nodes
	if list.Flags&ast.NodeFlagsBlockScoped != ast.NodeFlagsConst ||
		len(declarations) != 1 ||
		!ast.IsIdentifier(declarations[0].Name()) {
		return nil
	}
	return declarations[0]
}

// overloadOnlyLoop is the one statement of kind among a frame's statements between its first and last, or
// nil when there are none or several.
func overloadOnlyLoop(statements []*ast.Node, kind ast.Kind) *ast.Node {
	var loop *ast.Node
	for _, statement := range statements[1 : len(statements)-1] {
		if statement.Kind != kind {
			continue
		}
		if loop != nil {
			return nil
		}
		loop = statement
	}
	return loop
}

// overloadArrayWritten is whether reference, an identifier, is written itself or is the receiver of an
// access that's written.
func overloadArrayWritten(reference *ast.Node) bool {
	if ast.IsAssignmentTarget(reference) {
		return true
	}
	child, parent := reference, reference.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		child, parent = parent, parent.Parent
	}
	if parent == nil ||
		parent.Kind != ast.KindPropertyAccessExpression && parent.Kind != ast.KindElementAccessExpression ||
		parent.Expression() != child {
		return false
	}
	return ast.IsAssignmentTarget(parent)
}

// overloadCertificateSpread is whether call, a call expression, passes a spread argument.
func overloadCertificateSpread(call *ast.Node) bool {
	for _, argument := range call.AsCallExpression().Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return true
		}
	}
	return false
}
