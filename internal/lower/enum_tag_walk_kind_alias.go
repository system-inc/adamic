package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// switchField is the field a switch statement's expression reads off the reference: directField's,
// or a const alias's (kindAliasField).
func (walk *enumTagWalk) switchField(statement *ast.Node) string {
	if field := walk.directField(statement.AsSwitchStatement().Expression); field != "" {
		return field
	}
	return walk.kindAliasField(statement)
}

// kindAliasField is f when statement switches on a name that is a const alias of the reference's
// ref.f, and "" otherwise. Every condition must hold:
//   - the name resolves to one const declaration (not let, var or using), unannotated and naming one
//     identifier, as the checker asks, whose initializer is a field read directly off the reference
//     that fieldRead accepts, so no optional chain, element access or accessor;
//   - its statement runs first, in the same function (kindAliasRunsFirst);
//   - the reference is a plain name its function never writes from the alias's end to the switch's
//     start (kindAliasRewritten).
//
// kindAliasRewritten guards the reference's binding, never the saved field: a write to the tag through
// another name between the alias and the switch would leave the alias stale where a direct switch rereads
// it. The road stands on a refusal elsewhere: each member's tag is one literal, so a write that changes it
// needs a writable view whose tag is wider: over a readonly tag that's a readonly field made writable,
// refused at the call (family 4), and over a mutable one a wider view that can write, family 3's. If
// either rule is ever narrowed, this road opens, and
// TestKindAliasTagWriteThroughWiderViewIsRefused is where it shows first.
func (walk *enumTagWalk) kindAliasField(statement *ast.Node) string {
	name := ast.SkipParentheses(statement.AsSwitchStatement().Expression)
	if name.Kind != ast.KindIdentifier || walk.reference.Kind != ast.KindIdentifier {
		return ""
	}
	symbol := walk.lowering.symbol(name)
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return ""
	}
	declaration := symbol.Declarations()[0]
	list := declaration.Parent
	if declaration.Kind != ast.KindVariableDeclaration ||
		list == nil ||
		list.Flags&ast.NodeFlagsBlockScoped != ast.NodeFlagsConst {
		return ""
	}
	variable := declaration.AsVariableDeclaration()
	if variable.Name().Kind != ast.KindIdentifier ||
		variable.Type != nil ||
		variable.Initializer == nil ||
		ast.SkipParentheses(variable.Initializer).Kind != ast.KindPropertyAccessExpression {
		return ""
	}
	if list.Parent == nil ||
		list.Parent.Kind != ast.KindVariableStatement ||
		!kindAliasRunsFirst(list.Parent, statement) {
		return ""
	}
	if walk.kindAliasRewritten(list.Parent.Parent, declaration.End(), statement.Pos()) {
		return ""
	}
	return walk.fieldRead(variable.Initializer)
}

// kindAliasRewritten is whether the reference's binding may be written in container from from to to.
// Each name there that is the binding must be a plain read: never an assignment's target (plain,
// compound or destructuring), a ++ or --, or a declaration. A nested function there counts too, and
// arguments or eval, which can write a parameter in sloppy code, fail closed.
func (walk *enumTagWalk) kindAliasRewritten(container *ast.Node, from, to int) bool {
	binding := walk.lowering.valueSymbol(walk.reference)
	if container == nil || binding == nil {
		return true
	}
	written := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if written || node.End() <= from || node.Pos() >= to {
			return written
		}
		if node.Kind == ast.KindIdentifier {
			if node.Text() == "arguments" || node.Text() == "eval" {
				written = true
				return true
			}
			shorthand := node.Parent != nil && node.Parent.Kind == ast.KindShorthandPropertyAssignment
			if walk.lowering.valueSymbol(node) == binding &&
				(ast.IsAssignmentTarget(node) || (ast.IsDeclarationName(node) && !shorthand)) {
				written = true
				return true
			}
		}
		node.ForEachChild(visit)
		return written
	}
	container.ForEachChild(visit)
	return written
}
