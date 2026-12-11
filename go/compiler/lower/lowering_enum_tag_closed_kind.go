package lower

import (
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A union member S whose tag field is a whole open numeric enum, as tsc's Expression is with kind:
// SyntaxKind, makes every refinement of the union a hazard (enumTagHazardOf): an S value could carry
// another member's kind with S's layout. S is closed for that field, and its kind domain K(S) proves
// the walk's narrowing where the enum couldn't, when every way a value reaches S without a hatch gives
// it a literal kind (#x2cjvy9, Adamic's ruling of Nov 17). The premise has two halves:
//
//  1. A value that reaches S with no hatch was built at a type with a literal kind in K(S), so its kind
//     names its layout.
//  2. A value that reaches S through a hatch, a cast or a predicate, is a checked view in .ts, and stays
//     one through locals, parameters, fields, returns and containers (Adamic.md#casts.untagged-interface-view), the
//     kind narrowing included. In .a such a carry is refused unproven.
//
// With the hazard lifted, every road a lie took stopped at its read with exit 70 on both backends (job
// J-4hrkxyf). K(S) is read off the program's own files: the prelude, the library and declaration files
// build nothing that reaches S without a hatch.
//
//   - Declared types: every interface, type alias and class the program declares that the checker calls
//     assignable to S, brands and all, adds its kind's literals. One whose kind is open, the enum, a type
//     parameter or anything else that isn't literals, is abstract and adds nothing.
//   - Build sites: every object literal, spread included, new, class and Object.assign the program writes,
//     and every write of the field, whose built type is assignable to S. A literal kind adds to K(S); one
//     that isn't leaves S open, and the reason names the site. So `{ kind: K.B, ...brands }` typed S puts
//     B in K(S), and `new N(kindOf())` of a class N assignable to S keeps S open. A build whose type holds a
//     type parameter reaches S when it does at some instantiation, its permissive one judged (closedKindReaches),
//     and a decodeJson<T> call builds a T whose kind its text chooses.
//
// Two builds are hatches, and add nothing (Adamic's ruling on #8eewz2n, Nov 18): a function constructor's
// new is born as a checked view, as a cast's value is in .ts (Adamic.md#casts.untagged-interface-view), so every read
// through it stays checked, kind included. tsc builds every node this way (utilities.ts's Node, Token and Identifier,
// each `function Node(this: Mutable<Node>, kind, ...)`, newed by baseNodeFactory.ts through the allocator).
//
//   - A write through the this of a function declaration whose this is a declared parameter, when every use
//     of that function is a new callee or the operand of a cast to any (closedKindNewOnlyFunctions). Lowering
//     refuses every cast to any but one road, so no compiled program reaches the function by another; a call,
//     .call, .apply, .bind, storage, return or argument could write a run-time kind onto an object built
//     elsewhere at a literal one, so any of them keeps the write a build. The one road is the allocator escape
//     proof Adamic's ruling on #837zjkt admits (function_constructor.go): an allocator getter's `F as any`,
//     whose value goes only to a new's callee, through a cache and the || that fills it, proven by the
//     allocator's seal and the new's reach once lowering is done. Its new is the synthesized class's, born as
//     a checked view. Every other new of a function constructor stops at the cast that reaches it
//     (TestClosedKindFunctionConstructorNewStops holds it).
//   - A new whose callee isn't a class (closedKindNewOfClass), seen through a construct signature: such a
//     value is a class, whose declaration is a build counted here, a function constructor, the case above,
//     or a declared value with no body, which doesn't lower. So a class installed by setObjectAllocator, as
//     services' NodeObject is, keeps S open by its own declaration when its kind is open.
//
// The walk alone reads K(S) (enumTagWalkHazardOf, enumTagClosedTag). R-T80's provers ask
// enumTagHazardOf and keep the hazard.

// closedKindKey is a type, by its id, and the field closedKinds was asked about it.
type closedKindKey struct {
	id    int
	field string
}

// closedKindAnswer is closedKinds' answer: K(S) as a union of literal types, never when it's empty,
// whether S is closed, and why not when it isn't.
type closedKindAnswer struct {
	kinds  *checker.Type
	closed bool
	reason string
}

// closedKindSite is a declared type or a build site and the type it declares or builds. A build's type is
// its regular type, widened, so a fresh literal's excess properties never hide it from S; a write's is
// the type of the object it writes the field of.
type closedKindSite struct {
	node *ast.Node
	of   *checker.Type
}

// closedKindShape is how a kind's type is judged against the enum S's field holds.
type closedKindShape int

const (
	// closedKindOpen is the whole enum, a type parameter, or anything else that isn't only literals.
	closedKindOpen closedKindShape = iota
	// closedKindLiteral is one member of S's enum, or a union of them.
	closedKindLiteral
	// closedKindForeign is a literal that isn't a member of S's enum, a plain number among them: K(S)
	// holds the members the walk compares with, which never equal a plain number to the checker, so
	// one would fail open. S is open there.
	closedKindForeign
)

// closedKinds is K(of) for field, whether of is closed for it, and why not when it isn't. It's held for
// the lowering, by of's id and field.
func (lowering *lowering) closedKinds(of *checker.Type, field string) (*checker.Type, bool, string) {
	key := closedKindKey{id: int(of.Id()), field: field}
	if answer, held := lowering.closedKindAnswers[key]; held {
		return answer.kinds, answer.closed, answer.reason
	}
	answer := lowering.closedKindsOf(of, field)
	if lowering.closedKindAnswers == nil {
		lowering.closedKindAnswers = map[closedKindKey]closedKindAnswer{}
	}
	lowering.closedKindAnswers[key] = answer
	return answer.kinds, answer.closed, answer.reason
}

func (lowering *lowering) closedKindsOf(of *checker.Type, field string) closedKindAnswer {
	property := lowering.checker.GetPropertyOfType(of, field)
	if property == nil {
		return closedKindAnswer{reason: lowering.checker.TypeToString(of) + " has no field " + field}
	}
	tag := lowering.checker.GetTypeOfSymbol(property)
	if !lowering.openNumericEnumType(tag) {
		return closedKindAnswer{reason: lowering.checker.TypeToString(of) +
			"'s " +
			field +
			" isn't an open numeric enum, so it has no kind domain"}
	}
	kinds := []*checker.Type{}
	for _, declared := range lowering.closedKindDeclaredTypes() {
		if !lowering.checker.IsTypeAssignableTo(declared.of, of) {
			continue
		}
		kind := lowering.closedKindFieldType(declared.of, field)
		literals, shape := lowering.closedKindLiterals(kind, tag)
		switch shape {
		case closedKindLiteral:
			kinds = append(kinds, literals...)
		case closedKindForeign:
			return closedKindAnswer{reason: lowering.closedKindReason(
				of,
				field,
				"the declared type "+lowering.checker.TypeToString(declared.of),
				declared.node,
				kind,
			)}
		}
	}
	for _, build := range lowering.closedKindBuildSites() {
		kind, construct, builds := lowering.closedKindBuildKind(build, field)
		if !builds || !lowering.closedKindReaches(build.of, of) {
			continue
		}
		if kind == nil {
			return closedKindAnswer{reason: lowering.closedKindReason(of, field, construct, build.node, nil)}
		}
		literals, shape := lowering.closedKindLiterals(kind, tag)
		if shape != closedKindLiteral {
			return closedKindAnswer{reason: lowering.closedKindReason(of, field, construct, build.node, kind)}
		}
		kinds = append(kinds, literals...)
	}
	return closedKindAnswer{kinds: lowering.checker.GetUnionType(kinds), closed: true}
}

// closedKindReason says why of is open for field: what gives a value that reaches it which kind, where.
// A nil kind is a write that isn't one value's, a compound one, an update or a destructuring.
func (lowering *lowering) closedKindReason(
	of *checker.Type,
	field, construct string,
	site *ast.Node,
	kind *checker.Type,
) string {
	given := "a " + field + " that isn't one value's"
	if kind != nil {
		given = "the " + field + " " + lowering.checker.TypeToString(kind)
	}
	return lowering.checker.TypeToString(of) +
		" is open: " +
		construct +
		" at " +
		lowering.program.Where(site) +
		" gives a value that reaches it " +
		given
}

// closedKindReaches is whether a value built at built reaches of with no hatch: built is assignable to of,
// or, as the object a write's target reads off can be, is a union with a member that is.
//
// A site whose type is any reaches nothing here: a value is any only through a cast to any or a binding
// typed any, and lowering refuses both in .ts and .a (no-unchecked-cast, and "a value of type any"), so a
// program that holds such a write never compiles and no value it makes is ever read (job J-q7nwd21: the
// dot form, a string key, tsc's clone loop `(clone as any)[key] = (node as any)[key]`, a binding and a
// parameter, each refused). Without this, that one write in nodeFactory.ts kept every supertype open.
func (lowering *lowering) closedKindReaches(built, of *checker.Type) bool {
	if built.Flags()&checker.TypeFlagsAny != 0 {
		return false
	}
	// A type holding a type parameter, `{ kind: T; text: string }` in a generic factory, reaches S at every
	// instantiation its permissive one, each type parameter as any, is assignable to; the factory instantiated
	// at a kind outside K(S) would hand S a lie (Language's k01 on #x2cjvy9). An any made of the mapper is no
	// value typed any, so it reaches.
	permissiveBuilt := built
	if permissive := closedKindPermissive(lowering.checker, built); permissive != built {
		if permissive.Flags()&checker.TypeFlagsAny != 0 {
			return true
		}
		permissiveBuilt = permissive
	}
	if lowering.checker.IsTypeAssignableTo(permissiveBuilt, of) {
		return true
	}
	if permissiveBuilt.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range permissiveBuilt.Types() {
			if lowering.checker.IsTypeAssignableTo(member, of) {
				return true
			}
		}
	}
	return false
}

// The checker's permissive instantiation: every type parameter as any, the type itself when it holds none.
//
// Unsafe: this declaration is getPermissiveInstantiation's own signature in the checker go.work pins, its
// receiver first, and the checker answers from the instantiation it caches on the type.
//
//go:linkname closedKindPermissive github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getPermissiveInstantiation
func closedKindPermissive(receiver *checker.Checker, of *checker.Type) *checker.Type

// closedKindFieldType is the type owner's field has, or nil when it has none.
func (lowering *lowering) closedKindFieldType(owner *checker.Type, field string) *checker.Type {
	property := lowering.checker.GetPropertyOfType(owner, field)
	if property == nil {
		return nil
	}
	return lowering.checker.GetTypeOfSymbol(property)
}

// closedKindLiterals judges a kind's type, less null and undefined, against tag, the open enum S's field
// holds, and gives its literals when it's one of tag's members or a union of them. A type holding some
// enum's whole type is open (tagHoldsAnyNumber), a one-member enum's member included: it's that enum's whole
// type, so its kind names no layout by its value alone (Adamic's row on #x2cjvy9, Nov 17).
func (lowering *lowering) closedKindLiterals(kind, tag *checker.Type) ([]*checker.Type, closedKindShape) {
	if kind == nil {
		return nil, closedKindOpen
	}
	proven := lowering.checker.GetNonNullableType(kind)
	members := []*checker.Type{proven}
	switch {
	case lowering.tagHoldsAnyNumber(proven):
		return nil, closedKindOpen
	case proven.Flags()&checker.TypeFlagsUnion == 0 && proven.Flags()&checker.TypeFlagsLiteral != 0:
	case proven.Flags()&checker.TypeFlagsUnion != 0:
		members = proven.Types()
		for _, member := range members {
			if member.Flags()&checker.TypeFlagsLiteral == 0 {
				return nil, closedKindOpen
			}
		}
	default:
		return nil, closedKindOpen
	}
	identity := lowering.enumIdentity(lowering.checker.GetNonNullableType(tag))
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsEnumLiteral == 0 ||
			member.Flags()&checker.TypeFlagsNumberLiteral == 0 ||
			identity == nil ||
			lowering.enumIdentity(member) != identity {
			return nil, closedKindForeign
		}
	}
	return members, closedKindLiteral
}

// closedKindDeclaredTypes is every interface, type alias and class the program's own files declare,
// anywhere, a namespace's and a function's included, by its symbol, found once.
func (lowering *lowering) closedKindDeclaredTypes() []closedKindSite {
	if lowering.closedKindDeclared != nil {
		return lowering.closedKindDeclared
	}
	lowering.closedKindDeclared = []closedKindSite{}
	seen := map[*ast.Symbol]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindClassDeclaration,
			ast.KindClassExpression:
			if symbol := lowering.checker.GetSymbolOfDeclaration(node); symbol != nil && !seen[symbol] {
				seen[symbol] = true
				if declared := lowering.checker.GetDeclaredTypeOfSymbol(symbol); declared != nil {
					lowering.closedKindDeclared = append(
						lowering.closedKindDeclared,
						closedKindSite{node: node, of: declared},
					)
				}
			}
		}
		node.ForEachChild(visit)
		return false
	}
	// neverRestProgramFile is the probe's ksetOrigin of "Program": Node's types are declaration files.
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if neverRestProgramFile(file) {
			file.AsNode().ForEachChild(visit)
		}
	}
	return lowering.closedKindDeclared
}

// closedKindBuildSites is every place the program's own files build a value or write a field of one,
// found once: an object literal that isn't a destructuring pattern, a new, a class declaration or
// expression, a call of the library's Object.assign, and a property or element access that is an
// assignment's target, a compound one's, an update's or a destructuring's included.
func (lowering *lowering) closedKindBuildSites() []closedKindSite {
	if lowering.closedKindBuilt != nil {
		return lowering.closedKindBuilt
	}
	lowering.closedKindBuilt = []closedKindSite{}
	built := func(node *ast.Node, of *checker.Type) {
		if of != nil {
			lowering.closedKindBuilt = append(lowering.closedKindBuilt, closedKindSite{
				node: node,
				of:   lowering.checker.GetWidenedType(regularTypeOfObjectLiteral(lowering.checker, of)),
			})
		}
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindObjectLiteralExpression:
			if !ast.IsAssignmentTarget(node) {
				built(node, lowering.checker.GetTypeAtLocation(node))
			}
		case ast.KindNewExpression:
			built(node, lowering.checker.GetTypeAtLocation(node))
		case ast.KindClassDeclaration, ast.KindClassExpression:
			if symbol := lowering.checker.GetSymbolOfDeclaration(node); symbol != nil {
				built(node, lowering.checker.GetDeclaredTypeOfSymbol(symbol))
			}
		case ast.KindCallExpression:
			callee := ast.SkipParentheses(node.AsCallExpression().Expression)
			if callee.Kind == ast.KindPropertyAccessExpression &&
				callee.Name().Text() == "assign" &&
				lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "Object") {
				built(node, lowering.checker.GetTypeAtLocation(node))
			}
			// decodeJson<T> builds a T from its text, its kind whatever the text holds (Language, #x2cjvy9).
			if call := node.AsCallExpression(); lowering.isPreludeFunction(call.Expression, "decodeJson") &&
				call.TypeArguments != nil &&
				len(call.TypeArguments.Nodes) == 1 {
				built(node, lowering.checker.GetTypeFromTypeNode(call.TypeArguments.Nodes[0]))
			}
		case ast.KindPropertyAccessExpression:
			if ast.IsAssignmentTarget(node) {
				built(node, lowering.checker.GetTypeAtLocation(node.AsPropertyAccessExpression().Expression))
			}
		case ast.KindElementAccessExpression:
			if ast.IsAssignmentTarget(node) {
				built(node, lowering.checker.GetTypeAtLocation(node.AsElementAccessExpression().Expression))
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if neverRestProgramFile(file) {
			file.AsNode().ForEachChild(visit)
		}
	}
	return lowering.closedKindBuilt
}

// closedKindBuildKind is the type a build site gives field, what the site is, for a reason, and whether it
// gives field at all: a site whose built type has no such field, or a write of another field, doesn't.
// The type is nil for a write that isn't one value's.
func (lowering *lowering) closedKindBuildKind(site closedKindSite, field string) (*checker.Type, string, bool) {
	switch site.node.Kind {
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		if !lowering.closedKindWritesField(site.node, field) {
			return nil, "", false
		}
		if lowering.closedKindNewOnlyThis(site.node) {
			// A hatch: a function constructor's object is born as a checked view.
			return nil, "", false
		}
		construct := "a write of " + field
		// Only a plain `=` with the target its whole left side writes one value, the right's.
		assignment := ast.GetAssignmentTarget(site.node)
		if assignment == nil || assignment.Kind != ast.KindBinaryExpression {
			return nil, construct, true
		}
		binary := assignment.AsBinaryExpression()
		if binary.OperatorToken.Kind != ast.KindEqualsToken || ast.SkipParentheses(binary.Left) != site.node {
			return nil, construct, true
		}
		return lowering.checker.GetTypeAtLocation(binary.Right), construct, true
	}
	if lowering.checker.GetPropertyOfType(site.of, field) == nil {
		return nil, "", false
	}
	switch site.node.Kind {
	case ast.KindObjectLiteralExpression:
		return lowering.closedKindObjectLiteral(site, field), "an object literal", true
	case ast.KindNewExpression:
		// A Proxy's get trap answers any kind for the target's type, so its build is open whatever that type
		// says (Language's should on #x2cjvy9); today `new Proxy` doesn't lower, and this holds it when it does.
		if callee := ast.SkipParentheses(
			site.node.AsNewExpression().Expression,
		); callee.Kind == ast.KindIdentifier && lowering.isLibraryGlobal(callee, "Proxy") {
			return nil, "a new Proxy", true
		}
		if !lowering.closedKindNewOfClass(site.node) {
			// A hatch: what it builds is a class's, counted at the class, or a function constructor's, born as a
			// checked view.
			return nil, "", false
		}
		return lowering.closedKindFieldType(site.of, field), "a new", true
	case ast.KindCallExpression:
		if lowering.isPreludeFunction(site.node.AsCallExpression().Expression, "decodeJson") {
			return nil, "decodeJson", true
		}
		return lowering.closedKindFieldType(site.of, field), "Object.assign", true
	}
	return lowering.closedKindFieldType(site.of, field), "the class " + lowering.checker.TypeToString(site.of), true
}

// closedKindWritesField is whether a property or element access names field: by its name, or by a key
// whose type holds field's name. A key whose type is a string but no one name can be field too.
func (lowering *lowering) closedKindWritesField(target *ast.Node, field string) bool {
	if target.Kind == ast.KindPropertyAccessExpression {
		return target.AsPropertyAccessExpression().Name().Text() == field
	}
	key := lowering.checker.GetTypeAtLocation(target.AsElementAccessExpression().ArgumentExpression)
	members := []*checker.Type{key}
	if key.Flags()&checker.TypeFlagsUnion != 0 {
		members = key.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsStringLiteral != 0 {
			if name, ok := member.AsLiteralType().Value().(string); ok && name == field {
				return true
			}
			continue
		}
		if member.Flags()&(checker.TypeFlagsString|checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
			return true
		}
	}
	return false
}

// closedKindObjectLiteral is the type an object literal gives field: its own last member named field's
// value, read before the literal widens it, unless a spread comes after it; otherwise, a spread's or a
// computed name's, the literal's own type's field. A shorthand member's value is its symbol's declared
// type, as shorthand lowers it (object.go), and an accessor's or a method's is the literal's field.
func (lowering *lowering) closedKindObjectLiteral(site closedKindSite, field string) *checker.Type {
	var own *ast.Node
	for _, property := range site.node.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			own = nil
			continue
		}
		if name := property.Name(); name != nil &&
			(ast.IsIdentifier(name) || name.Kind == ast.KindStringLiteral) &&
			name.Text() == field {
			own = property
		}
	}
	if own == nil {
		return lowering.closedKindFieldType(site.of, field)
	}
	switch own.Kind {
	case ast.KindPropertyAssignment:
		return lowering.checker.GetTypeAtLocation(own.AsPropertyAssignment().Initializer)
	case ast.KindShorthandPropertyAssignment:
		symbol := lowering.checker.GetShorthandAssignmentValueSymbol(own)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = lowering.checker.GetAliasedSymbol(symbol)
		}
		if symbol == nil {
			return lowering.closedKindFieldType(site.of, field)
		}
		return lowering.checker.GetTypeOfSymbol(lowering.checker.GetExportSymbolOfSymbol(symbol))
	}
	return lowering.closedKindFieldType(site.of, field)
}

// closedKindNewOnlyThis is whether a property or element access writes through the this of a function
// declaration whose this is a declared parameter, arrows seen through, and that function is new-only
// (closedKindNewOnlyFunctions): the object it writes is born as a checked view.
func (lowering *lowering) closedKindNewOnlyThis(target *ast.Node) bool {
	var object *ast.Node
	switch target.Kind {
	case ast.KindPropertyAccessExpression:
		object = target.AsPropertyAccessExpression().Expression
	case ast.KindElementAccessExpression:
		object = target.AsElementAccessExpression().Expression
	}
	if object == nil || ast.SkipParentheses(object).Kind != ast.KindThisKeyword {
		return false
	}
	container := ast.GetThisContainer(target, false, false)
	if container == nil || container.Kind != ast.KindFunctionDeclaration || !closedKindDeclaresThis(container) {
		return false
	}
	symbol := lowering.closedKindFunctionSymbol(container)
	return symbol != nil && lowering.closedKindNewOnlyFunctions()[symbol]
}

// closedKindFunctionSymbol is a function declaration's symbol as valueSymbol gives a reference to it, its
// export symbol, so a declaration and every use of it meet under one key.
func (lowering *lowering) closedKindFunctionSymbol(function *ast.Node) *ast.Symbol {
	symbol := lowering.checker.GetSymbolOfDeclaration(function)
	if symbol == nil {
		return nil
	}
	return lowering.checker.GetExportSymbolOfSymbol(symbol)
}

// closedKindDeclaresThis is whether a function's first parameter is this.
func closedKindDeclaresThis(function *ast.Node) bool {
	parameters := function.Parameters()
	return len(parameters) > 0 &&
		parameters[0].Name() != nil &&
		parameters[0].Name().Kind == ast.KindIdentifier &&
		parameters[0].Name().Text() == "this"
}

// closedKindNewOnlyFunctions is, for each function declaration in the program's own files whose this is a
// declared parameter, whether every use of it is a new callee or the operand of a cast to any, found once.
// A use is a value reference whose symbol is the function's, as valueSymbol resolves every identifier in
// the program, aliases and shorthands included, never filtered by the function's own name first: a renamed
// import, a default import, a re-export under another name and a namespace read are each judged where they
// are used, and a shorthand { F } is storage (Language's two shoulds on #8eewz2n). A name in a type, an import
// or an export specifier isn't a use. Any other use, a call, .call, .apply, .bind, storage, return or
// argument, makes it not new-only. Two other checks also stand between such a use and a lie today: handing
// .call an object S holds at a literal kind is a readonly-to-writable widening invariance refuses at the
// argument, and new of a function constructor is NotYet. The proof doesn't lean on either.
func (lowering *lowering) closedKindNewOnlyFunctions() map[*ast.Symbol]bool {
	if lowering.closedKindNewOnly != nil {
		return lowering.closedKindNewOnly
	}
	lowering.closedKindNewOnly = map[*ast.Symbol]bool{}
	files := []*ast.SourceFile{}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if neverRestProgramFile(file) {
			files = append(files, file)
		}
	}
	var declarations ast.Visitor
	declarations = func(visited *ast.Node) bool {
		if visited.Kind == ast.KindFunctionDeclaration && visited.Name() != nil && closedKindDeclaresThis(visited) {
			if symbol := lowering.closedKindFunctionSymbol(visited); symbol != nil {
				lowering.closedKindNewOnly[symbol] = true
			}
		}
		visited.ForEachChild(declarations)
		return false
	}
	for _, file := range files {
		file.AsNode().ForEachChild(declarations)
	}
	if len(lowering.closedKindNewOnly) == 0 {
		return lowering.closedKindNewOnly
	}
	var uses ast.Visitor
	uses = func(visited *ast.Node) bool {
		if visited.Kind == ast.KindIdentifier {
			lowering.closedKindJudgeUse(visited)
		}
		visited.ForEachChild(uses)
		return false
	}
	for _, file := range files {
		file.AsNode().ForEachChild(uses)
	}
	return lowering.closedKindNewOnly
}

// closedKindJudgeUse marks a candidate function not new-only when name is a value use of it that isn't a
// new callee, the operand of a cast to any, or the operand of an allocator getter's intersection cast.
func (lowering *lowering) closedKindJudgeUse(name *ast.Node) {
	parent := name.Parent
	if parent == nil || ast.IsPartOfTypeNode(name) {
		return
	}
	switch parent.Kind {
	case ast.KindImportSpecifier, ast.KindExportSpecifier, ast.KindImportClause, ast.KindNamespaceImport,
		ast.KindImportEqualsDeclaration:
		return
	case ast.KindTypeQuery:
		// `typeof F` reads F's type and hands no value on, though tsc counts its name as an expression rather than
		// part of a type node (adaptation 41's `F as typeof F & ReturnType<...>`). The value-position spelling,
		// `typeof F === "function"`, is a TypeOfExpression, not a TypeQuery, so it's still a value use here.
		return
	case ast.KindFunctionDeclaration:
		if parent.Name() == name {
			return
		}
	}
	symbol := lowering.valueSymbol(name)
	if symbol == nil {
		return
	}
	if _, candidate := lowering.closedKindNewOnly[symbol]; !candidate {
		return
	}
	// The reference is the name, or the property access it names, as in a namespace's ts.Node.
	reference := name
	if parent.Kind == ast.KindPropertyAccessExpression && parent.AsPropertyAccessExpression().Name() == name {
		reference = parent
	}
	for reference.Parent != nil && reference.Parent.Kind == ast.KindParenthesizedExpression {
		reference = reference.Parent
	}
	user := reference.Parent
	switch {
	case user != nil && user.Kind == ast.KindNewExpression && user.AsNewExpression().Expression == reference:
		return
	case user != nil &&
		user.Kind == ast.KindAsExpression &&
		user.AsAsExpression().Expression == reference &&
		user.AsAsExpression().Type.Kind == ast.KindAnyKeyword:
		return
	case user != nil &&
		user.Kind == ast.KindTypeAssertionExpression &&
		user.AsTypeAssertion().Expression == reference &&
		user.AsTypeAssertion().Type.Kind == ast.KindAnyKeyword:
		return
	case user != nil &&
		user.Kind == ast.KindAsExpression &&
		user.AsAsExpression().Expression == reference &&
		user.AsAsExpression().Type.Kind == ast.KindIntersectionType &&
		lowering.allocatorGetterShape(user) != nil:
		// Adaptation 41's `typeof F & ReturnType<...>` in an allocator getter, the any road's other form
		// (allocatorIntersectionCast). Only that exact shape: another intersection, such as `typeof F & Function`,
		// can be a proven upcast that hands F on as a value.
		return
	}
	lowering.closedKindNewOnly[symbol] = false
}

// closedKindNewOfClass is whether a new's callee is a class: its type's symbol is a class symbol, as a
// class's own name and typeof it are. A value typed only by a construct signature, as tsc's allocator
// constructors are (`new (kind: SyntaxKind, pos: number, end: number) => Node`), isn't.
func (lowering *lowering) closedKindNewOfClass(created *ast.Node) bool {
	callee := ast.SkipParentheses(created.AsNewExpression().Expression)
	symbol := lowering.checker.GetTypeAtLocation(callee).Symbol()
	return symbol != nil && symbol.Flags()&ast.SymbolFlagsClass != 0
}

// closedKindFitKey is a closed S, its field, a kind k in K(S), and the predicate's type, the key of
// closedKindSourcesFit's answer.
type closedKindFitKey struct {
	of, kind, target int
	field            string
}

// closedKindSourcesFit is whether every source through which kind entered K(of) for field relates to target,
// a kind predicate's type, by Adamic's relation (castAssignable, never the checker's): each declared type
// assignable to of whose kind's literals hold kind, and each build site reaching of whose kind's literals
// hold it (Adamic's ruling on #x2cjvy9 cause A, Nov 19, with Compiler's four conditions). When every one
// does, a value of of carrying kind was built at a type the predicate names, so narrowing of by the predicate
// is the checker's narrowing, not of kept whole. A source that doesn't relate fails it closed: an anonymous
// literal typed of at kind (of's own layout), a class implementing of at kind, an intersection, a generic
// or mapped source. Declared types are read from every file the program holds, its declaration files and
// type-only imports included (closedKindDeclaredEverywhere), so a declaration only a type names is still a
// source. Builds are the program's own, as K(of) counts them. A kind with no source fails closed too.
//
// It proves what a value holds, never how it's stored (Adamic's condition 5, Lower's Nov 17 rule): every read
// after the narrowing goes through the value's own storage, which TestClosedKindSourcesReadEachSourceStorage
// holds natively for a subtype source with a field ahead of the one read.
func (lowering *lowering) closedKindSourcesFit(of *checker.Type, field string, kind, target *checker.Type) bool {
	key := closedKindFitKey{of: int(of.Id()), kind: int(kind.Id()), target: int(target.Id()), field: field}
	if fit, held := lowering.closedKindFits[key]; held {
		return fit
	}
	fit := lowering.closedKindSourcesFitOf(of, field, kind, target)
	if lowering.closedKindFits == nil {
		lowering.closedKindFits = map[closedKindFitKey]bool{}
	}
	lowering.closedKindFits[key] = fit
	return fit
}

func (lowering *lowering) closedKindSourcesFitOf(of *checker.Type, field string, kind, target *checker.Type) bool {
	tag := lowering.closedKindFieldType(of, field)
	if tag == nil {
		return false
	}
	holds := func(given *checker.Type) bool {
		literals, shape := lowering.closedKindLiterals(given, tag)
		if shape != closedKindLiteral {
			return false
		}
		for _, literal := range literals {
			if checker.CheckerIsTypeIdenticalTo(lowering.checker, literal, kind) {
				return true
			}
		}
		return false
	}
	sources := 0
	for _, declared := range lowering.closedKindDeclaredEverywhere() {
		// A declared union builds nothing of its own: a value of it is one of its members, so each member is
		// the source, judged as itself (tsc's ForEachChildNodes, ArrayAssignmentElement, MemberName and the
		// other unions of nodes, which hold every kind their members do and cast to none of them whole). An
		// anonymous member is judged here like any other, so a lie written inside a union still fails closed.
		members := []*checker.Type{declared.of}
		if declared.of.Flags()&checker.TypeFlagsUnion != 0 {
			members = declared.of.Types()
		}
		for _, member := range members {
			if !lowering.checker.IsTypeAssignableTo(member, of) || !holds(lowering.closedKindFieldType(member, field)) {
				continue
			}
			sources++
			if !lowering.castAssignable(member, target) {
				return false
			}
		}
	}
	for _, build := range lowering.closedKindBuildSites() {
		given, _, builds := lowering.closedKindBuildKind(build, field)
		if !builds || !lowering.closedKindReaches(build.of, of) {
			continue
		}
		if given == nil {
			// A build K(of) can't name a kind for keeps of open, so of isn't closed; fail closed all the same.
			return false
		}
		if !holds(given) {
			continue
		}
		sources++
		if !lowering.castAssignable(build.of, target) {
			return false
		}
	}
	return sources > 0
}

// closedKindDeclaredEverywhere is every interface, type alias and class declared in any file the program
// holds but the library and the prelude, declaration files included, found once: closedKindSourcesFit's
// declared sources. K(S) itself reads the program's own files (closedKindDeclaredTypes), since a declaration
// file builds nothing; a source list must not miss a declaration that names a kind (Compiler's condition 3).
func (lowering *lowering) closedKindDeclaredEverywhere() []closedKindSite {
	if lowering.closedKindEverywhere != nil {
		return lowering.closedKindEverywhere
	}
	lowering.closedKindEverywhere = []closedKindSite{}
	seen := map[*ast.Symbol]bool{}
	var visit ast.Visitor
	visit = func(visited *ast.Node) bool {
		switch visited.Kind {
		case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindClassDeclaration,
			ast.KindClassExpression:
			if symbol := lowering.checker.GetSymbolOfDeclaration(visited); symbol != nil && !seen[symbol] {
				seen[symbol] = true
				if declared := lowering.checker.GetDeclaredTypeOfSymbol(symbol); declared != nil {
					lowering.closedKindEverywhere = append(
						lowering.closedKindEverywhere,
						closedKindSite{node: visited, of: declared},
					)
				}
			}
		}
		visited.ForEachChild(visit)
		return false
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if file != nil && !load.IsLibrary(file) && !load.IsPrelude(file) {
			file.AsNode().ForEachChild(visit)
		}
	}
	return lowering.closedKindEverywhere
}
