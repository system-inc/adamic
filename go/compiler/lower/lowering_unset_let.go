package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// A let declared with a type and no value holds undefined until it's assigned, though its type says it can't. tsc
// refuses a read it can see comes first, and it doesn't look inside a function: a closure that reads the let and runs
// before the assignment reads undefined, with a type that says otherwise (#2fpp499).
//
// So where a read isn't proven assigned, the let is stored as its type or undefined, as let x: T | undefined is, and
// its unset holds honestly (Adamic.md#nullability.placeholder-honest-unset): a test of it sees undefined, as Node
// does, and a use as a T stops loudly, naming the variable. In .a, where the promise is that no such read exists, the
// declaration is refused. The check follows the assignment and never the value: a generic's instance whose T admits
// undefined holds an assigned undefined as any other value, so its let is stored and read as it always was.
//
// The proof is the checker's own: its flow analysis from the read back to the function that declares the let, on
// through the point where each arrow, function expression or object method around the read is made. A function
// declaration is hoisted, so nothing is assigned where it's made, and a read in one is never proven here.

// unsetLetDeclaration is whether node declares one name by let, with a written type and no value.
func unsetLetDeclaration(node *ast.Node) bool {
	if node == nil || node.Kind != ast.KindVariableDeclaration || !ast.IsIdentifier(node.Name()) {
		return false
	}
	declaration := node.AsVariableDeclaration()
	list := node.Parent
	return declaration.Initializer == nil &&
		declaration.ExclamationToken == nil &&
		declaration.Type != nil &&
		list != nil &&
		list.Kind == ast.KindVariableDeclarationList &&
		list.Flags&ast.NodeFlagsLet != 0 &&
		node.Flags&ast.NodeFlagsAmbient == 0 &&
		!namespaceVariable(list) &&
		list.Parent.Kind != ast.KindForOfStatement &&
		list.Parent.Kind != ast.KindForInStatement
}

// unprovenLetRead is the first read of the let node declares that isn't proven to come after an assignment, or nil
// when every read is, or when node declares no such let. A let another module imports is read from there too, where no
// flow reaches back to this module's assignment.
func (lowering *lowering) unprovenLetRead(node *ast.Node) *ast.Node {
	if !unsetLetDeclaration(node) {
		return nil
	}
	symbol := lowering.symbol(node.Name())
	if symbol == nil {
		return node.Name() // Nothing finds its reads, so none is proven.
	}
	file := ast.GetSourceFileOfNode(node)
	reads, walked := lowering.unprovenLetReads[file]
	if !walked {
		reads = map[*ast.Symbol]*ast.Node{}
		lowering.noteUnprovenLetReads(file, unsetLetNames(file), reads)
		if lowering.unprovenLetReads == nil {
			lowering.unprovenLetReads = map[*ast.SourceFile]map[*ast.Symbol]*ast.Node{}
		}
		lowering.unprovenLetReads[file] = reads
	}
	if read := reads[symbol]; read != nil {
		return read
	}
	statement := node.Parent.Parent
	if statement.Parent == nil ||
		statement.Parent.Kind != ast.KindSourceFile ||
		!ast.HasSyntacticModifier(statement, ast.ModifierFlagsExport) &&
			!exportedNames(file.Statements.Nodes)[node.Name().Text()] {
		return nil
	}
	if lowering.importedLetReads == nil {
		lowering.importedLetReads = map[*ast.Symbol]*ast.Node{}
		for _, reader := range lowering.program.CompilerProgram().GetSourceFiles() {
			if !reader.IsDeclarationFile {
				lowering.noteImportedLetReads(reader, lowering.importedLetReads)
			}
		}
	}
	return lowering.importedLetReads[symbol]
}

// noteImportedLetReads walks file for reads of the lets with no value that it imports, by a name it gives them or
// through a module's namespace, state.count, and keeps each let's first. None is proven, since no flow reaches from
// here back to the assignment, and that holds for a module that imports itself.
//
// Mutates: reads is the answer being gathered, which gains an entry for each such let file reads.
func (lowering *lowering) noteImportedLetReads(file *ast.SourceFile, reads map[*ast.Symbol]*ast.Node) {
	names := importedNames(file)
	if len(names) == 0 {
		return
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsPartOfTypeNode(node) ||
			node.Kind == ast.KindExportDeclaration ||
			node.Kind == ast.KindImportDeclaration {
			return false
		}
		imported := ast.IsIdentifier(node) && names[node.Text()] ||
			node.Kind == ast.KindPropertyAccessExpression && lowering.moduleNamespace(node.Expression())
		if imported && lowering.variableReadPosition(node) {
			if symbol := lowering.valueSymbol(node); symbol != nil &&
				reads[symbol] == nil &&
				unsetLetDeclaration(symbol.ValueDeclaration()) {
				reads[symbol] = node
			}
		}
		node.ForEachChild(visit)
		return false
	}
	file.AsNode().ForEachChild(visit)
}

// importedNames is every name file's imports bind, a namespace's among them.
func importedNames(file *ast.SourceFile) map[string]bool {
	names := map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindImportClause,
			ast.KindImportSpecifier,
			ast.KindNamespaceImport,
			ast.KindImportEqualsDeclaration:
			if name := node.Name(); name != nil {
				names[name.Text()] = true
			}
		default:
			// Every other node binds no import.
		}
		node.ForEachChild(visit)
		return false
	}
	for _, statement := range file.Statements.Nodes {
		if statement.Kind == ast.KindImportDeclaration ||
			statement.Kind == ast.KindImportEqualsDeclaration ||
			statement.Kind == ast.KindModuleDeclaration {
			visit(statement)
		}
	}
	return names
}

// unsetLetNames is the text of every name file declares by a let with a type and no value.
func unsetLetNames(file *ast.SourceFile) map[string]bool {
	names := map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if unsetLetDeclaration(node) {
			names[node.Name().Text()] = true
		}
		node.ForEachChild(visit)
		return false
	}
	file.AsNode().ForEachChild(visit)
	return names
}

// noteUnprovenLetReads walks file for reads of the lets it declares with a type and no value, and keeps each let's
// first read that isn't proven assigned. Only an identifier spelled as one of names, those lets' own, is resolved.
//
// Mutates: reads is the answer being gathered, which gains an entry for each let with an unproven read in file.
func (lowering *lowering) noteUnprovenLetReads(
	file *ast.SourceFile,
	names map[string]bool,
	reads map[*ast.Symbol]*ast.Node,
) {
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsPartOfTypeNode(node) ||
			node.Kind == ast.KindExportDeclaration ||
			node.Kind == ast.KindImportDeclaration {
			return false
		}
		if ast.IsIdentifier(node) && names[node.Text()] && lowering.variableReadPosition(node) {
			if symbol := lowering.valueSymbol(node); symbol != nil &&
				reads[symbol] == nil &&
				unsetLetDeclaration(symbol.ValueDeclaration()) &&
				!lowering.provenAssigned(node, symbol) {
				reads[symbol] = node
			}
		}
		node.ForEachChild(visit)
		return false
	}
	file.AsNode().ForEachChild(visit)
}

// variableReadPosition is whether identifier, or a qualified state.count, reads what it names: not a declaration's name
// but a shorthand's, not the name after a dot, and not a plain write's target. x += 1 and x++ read before they write.
func (lowering *lowering) variableReadPosition(identifier *ast.Node) bool {
	parent := identifier.Parent
	if parent == nil || ast.IsRightSideOfPropertyAccess(identifier) {
		return false
	}
	if ast.IsDeclarationName(identifier) && parent.Kind != ast.KindShorthandPropertyAssignment {
		return false
	}
	return !ast.IsAssignmentTarget(identifier) ||
		predicateCompoundAssignment(identifier) ||
		parent.Kind == ast.KindPrefixUnaryExpression ||
		parent.Kind == ast.KindPostfixUnaryExpression
}

// provenAssigned is whether every path to read, a read of the let symbol names, assigns it first. The checker walks
// read's flow back to the function that declares the let, with the let undefined where that function starts, and says
// what the let may hold. A flow it can't follow proves nothing.
func (lowering *lowering) provenAssigned(read *ast.Node, symbol *ast.Symbol) bool {
	data := read.FlowNodeData()
	if data == nil || data.FlowNode == nil {
		return false
	}
	declared := lowering.checker.GetTypeOfSymbol(symbol)
	held := predicateFlowType(
		lowering.checker,
		read,
		declared,
		lowering.checker.GetUnionType([]*checker.Type{declared, lowering.checker.GetUndefinedType()}),
		callBoundary(symbol.ValueDeclaration()),
		data.FlowNode,
	)
	members := []*checker.Type{held}
	if held.Flags()&checker.TypeFlagsUnion != 0 {
		members = held.Types()
	}
	for _, member := range members {
		// any is what the checker answers where it gives up on a flow.
		if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsAny) != 0 {
			return false
		}
	}
	return true
}

// unsetLet is whether the let name declares may be read unset, and so is stored as its type or undefined. A type that
// admits undefined, as this instance makes it, already holds one: any, unknown and void do too.
func (lowering *lowering) unsetLet(name *ast.Node) bool {
	if !unsetLetDeclaration(name.Parent) || lowering.placeholderOrigin(name) != "" {
		return false
	}
	declared := lowering.concrete(lowering.checker.GetTypeOfSymbol(lowering.symbol(name)))
	holdsUndefined := checker.TypeFlagsAny | checker.TypeFlagsUnknown | checker.TypeFlagsVoid | checker.TypeFlagsNever
	return declared.Flags()&holdsUndefined == 0 &&
		!lowering.includesUndefined(declared) &&
		lowering.unprovenLetRead(name.Parent) != nil
}

// unsetLetType is the type an unset let is stored as: its own, or undefined.
func (lowering *lowering) unsetLetType(name *ast.Node) *checker.Type {
	declared := lowering.concrete(lowering.checker.GetTypeOfSymbol(lowering.symbol(name)))
	return lowering.checker.GetUnionType([]*checker.Type{declared, lowering.checker.GetUndefinedType()})
}

// unsetLetStorage is how an unset let is held: as its type or undefined is. A type that holds null as a bare pointer
// is boxed here, so its null and its unset are told apart.
func (lowering *lowering) unsetLetStorage(name *ast.Node) (ir.Type, error) {
	held, known := lowering.representation(lowering.unsetLetType(name))
	if !known || held == ir.Weak {
		return 0, lowering.notYet(
			name,
			"a let of type "+lowering.checker.TypeToString(lowering.checker.GetTypeOfSymbol(lowering.symbol(name)))+
				" that may be read before it's assigned",
		)
	}
	return held, nil
}

// unsetLetRead is read, the read of an unset let at node, as node uses it: raw where node tests it, so it sees
// undefined, and checked where node uses it as its type. whole is false when what it gives is a checked union the
// caller still narrows as it does any other.
func (lowering *lowering) unsetLetRead(node *ast.Node, read ir.Read) (value ir.Expression, whole bool) {
	if read.Of.IsMaybe() {
		if lowering.truthTested(node) {
			// Only its truth is seen, and the zero of its type is as false as undefined is.
			return ir.Coalesce{Value: read, Fallback: zeroValue(read.Of.Present()), Of: read.Of.Present()}, true
		}
		if lowering.acceptsUndefined(node) && !templateSpan(node) {
			return read, true
		}
		return lowering.unsetLetUse(node, read), true
	}
	if read.Of == ir.Union && lowering.placeholderChainObject(node) {
		return lowering.optionalNullableObject(read), true
	}
	if lowering.unsetAllowed(node, lowering.includesUndefined) || read.Of != ir.Union && optionalReceiver(node) {
		return read, true
	}
	checked := lowering.unsetLetUse(node, read)
	return checked, checked.Type() != ir.Union
}

// unsetLetUse is read where an unset let is used as its type: the program stops there when it's still unset. It gives
// back what a let of that type holds, so a null kept apart in the box is the bare null pointer again.
func (lowering *lowering) unsetLetUse(node *ast.Node, read ir.Read) ir.Expression {
	message := lowering.unsetLetMessage(node)
	if read.Of.IsMaybe() {
		return ir.Coalesce{
			Value: read,
			Panic: ir.StringConstant{Index: lowering.constant(message)},
			Of:    read.Of.Present(),
		}
	}
	return lowering.unsetLetUnboxed(node, ir.Defined{Value: read, Message: message})
}

// unsetLetMessage is the stop's words where node, a bare name or one qualified by its module's namespace, reads a let
// that's still unset.
func (lowering *lowering) unsetLetMessage(node *ast.Node) string {
	name := lowering.valueSymbol(node).ValueDeclaration().Name().Text()
	return "read before assignment: variable '" + name + "' in " + sourceExpression(node)
}

// unsetLetNamed is unsetLetMessage where node, through parentheses, reads a let stored as its type or undefined, and
// empty where it reads anything else.
func (lowering *lowering) unsetLetNamed(node *ast.Node) string {
	read := ast.SkipParentheses(node)
	if !ast.IsIdentifier(read) && read.Kind != ast.KindPropertyAccessExpression {
		return ""
	}
	if local, isLocal := lowering.locals[lowering.valueSymbol(read)]; !isLocal || !lowering.unsetLets[local] {
		return ""
	}
	return lowering.unsetLetMessage(read)
}

// unsetLetUnboxed is value, an unset let's once it's known to be set, as its own type holds it. A type held as a union
// stays one, for its reader to narrow.
func (lowering *lowering) unsetLetUnboxed(node *ast.Node, value ir.Expression) ir.Expression {
	declared := lowering.valueSymbol(node).ValueDeclaration().Name()
	own, _ := lowering.representation(lowering.checker.GetTypeOfSymbol(lowering.symbol(declared)))
	if value.Type() != ir.Union || own == ir.Union {
		return value
	}
	if lowering.nullableObjectUnion(lowering.unsetLetType(declared)) {
		return lowering.checkedNullableObject(node, value)
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{value})
	held := builder.read(builder.parameters[0])
	present := ir.Expression(ir.Narrow{Value: held, To: own})
	if lowering.includesNull(lowering.checker.GetTypeAtLocation(node)) {
		present = ir.Conditional{
			Condition: ir.IsNull{Value: held},
			WhenTrue:  ir.Null{Of: own},
			WhenNot:   present,
			Of:        own,
		}
	} else {
		message := "null where the checker narrowed it away: a call since the narrowing put it back"
		builder.body = append(builder.body, ir.If{
			Condition: ir.IsNull{Value: held},
			Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}},
		})
	}
	return builder.finish("unset_let_value", present)
}

// templateSpan is whether node is what a template writes, through parentheses: a use of it as its type, though Node
// writes undefined there.
func templateSpan(node *ast.Node) bool {
	at := node.Parent
	for at != nil && at.Kind == ast.KindParenthesizedExpression {
		at = at.Parent
	}
	return at != nil && at.Kind == ast.KindTemplateSpan
}

// truthTested is whether node is seen only for being true or false: under !, as a condition, on the left of ||, or as
// an operand of && or || that is itself only tested.
func (lowering *lowering) truthTested(node *ast.Node) bool {
	at := node
	for at.Parent != nil && at.Parent.Kind == ast.KindParenthesizedExpression {
		at = at.Parent
	}
	parent := at.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindIfStatement, ast.KindWhileStatement, ast.KindDoStatement:
		return parent.Expression() == at
	case ast.KindForStatement:
		return parent.AsForStatement().Condition == at
	case ast.KindConditionalExpression:
		return parent.AsConditionalExpression().Condition == at
	case ast.KindPrefixUnaryExpression:
		return parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindBarBarToken:
			return binary.Left == at || lowering.truthTested(parent)
		case ast.KindAmpersandAmpersandToken:
			return lowering.truthTested(parent)
		}
	}
	return false
}

// unsetLetRefusal refuses, in .a, a let a read may reach before it's assigned.
func (lowering *lowering) unsetLetRefusal(node *ast.Node) error {
	if node.Kind != ast.KindVariableDeclaration ||
		!unsetLetDeclaration(node) ||
		!strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") ||
		!lowering.unsetLet(node.Name()) {
		return nil
	}
	read := lowering.unprovenLetRead(node)
	name := node.Name().Text()
	declared := lowering.checker.GetTypeOfSymbol(lowering.symbol(node.Name()))
	fix := "give " + name + " a value where it's declared, or declare it `" + name + ": T | undefined` and handle " +
		"undefined where it's read"
	if instantiableMember(declared) {
		held := lowering.checker.TypeToString(declared)
		fix = "hold it in an object, `let " +
			name +
			": { value: " +
			held +
			" } | undefined`, and handle undefined where " +
			"it's read: `" +
			held +
			"` may itself admit undefined, so " +
			held +
			" | undefined can't tell unset from set"
	}
	return &Refused{
		Where: lowering.program.Where(read),
		What:  "a read of " + name + ", a let with no value, where nothing proves it was assigned first",
		Fix:   fix,
	}
}

func init() { refusalRules.register(2060, "unsetLetRefusal", (*lowering).unsetLetRefusal) }
