package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// optionalWidening names the relation whose optional field could be hidden by a structural view.
// This is independent of mutable invariance: even a readonly optional field can lie on a read.
type optionalWidening struct {
	property       string
	source, target *checker.Type
	// handle is an assignment handle's failed relation, which can be a conflicting
	// declared field rather than an absent optional field.
	handle error
	// unstored names the library interface when source declares property only as a lib-declared member
	// the runtime shape lacks (libraryUnstoredMember): a view naming it reads it absent natively where Node
	// reads its value. That's a gap in what the runtime builds, so it's NotYet, not the hiding rule's
	// refusal. It's "" otherwise.
	unstored string
	// constrained says the walk reached property through a type parameter's or another instantiable
	// type's constraint, where the value may hold it under a key the checker never names, so no
	// relation view admits it (recordRelationView).
	constrained bool
}

// libraryStoredMembers names, for each library interface whose values the runtime makes, the members
// its runtime shape holds a slot for. Error's shape (exceptions.c) holds name and message; lib also
// declares stack, an own property of every Error on Node, and cause, which it holds when given one.
// Error is the live case (#sn788gx: a view { readonly stack?: string } over a real Error read none
// natively where Node printed the stack). #sn788gx's census of every runtime shape fills in the rest.
var libraryStoredMembers = map[string]map[string]bool{
	"Error": {"name": true, "message": true},
}

// libraryServedMethods names, for each library interface, the methods a program view reads correctly on
// the runtime's value though they live on its prototype: each one measured, never assumed. A RegExp's
// test, called or tested for presence through a program view, agrees with Node in the review
// lane (go/tests/oracle/testdata/review/agree/fxspptb_8e67677_structural_method.a and
// _structural_optional.a). Any other lib method a program view names is NotYet.
var libraryServedMethods = map[string]map[string]bool{
	"RegExp": {"test": true},
}

// libraryUnstoredMember names the library interface when member is a lib-declared member the runtime
// shape lacks: one a library interface in libraryStoredMembers declares, whose runtime shape holds no
// slot for it, or a method any library interface declares, which lives on the prototype and never in a
// runtime shape (#sn788gx's census: a Date seen as { readonly getTime?: () => number } read getTime
// absent natively where Node read it present, and one called through { getTime(): number } stopped at
// run time as a compiler bug). Read through that interface's own type, such a member is the inherited
// library member refusal's (a lib declaration is never an own field); read through any other view,
// nothing else stops it. It's "" for any other member.
func libraryUnstoredMember(member *ast.Symbol) string {
	owner, _ := libraryUnstoredMemberOf(member)
	return owner
}

// libraryUnstoredMemberOf is libraryUnstoredMember, and says whether the member is unstored because it's
// a method (which only a view the program declares reads as an own field: the library's own types, such
// as String.prototype.replace's searchValue or a Set's ReadonlySetLike, are lowering's library dispatch).
func libraryUnstoredMemberOf(member *ast.Symbol) (string, bool) {
	if member == nil {
		return "", false
	}
	for _, declaration := range member.Declarations() {
		owner := declaration.Parent
		if owner == nil ||
			owner.Kind != ast.KindInterfaceDeclaration ||
			!load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			continue
		}
		if stored, known := libraryStoredMembers[owner.Name().Text()]; known && !stored[member.Name()] {
			return owner.Name().Text(), false
		}
		if declaration.Kind == ast.KindMethodSignature && !libraryServedMethods[owner.Name().Text()][member.Name()] {
			return owner.Name().Text(), true
		}
	}
	return "", false
}

// programDeclared reports whether a view's member is declared by the program: some declaration of it sits
// outside TypeScript's library, Adamic's prelude (which redeclares lib's ReadonlySetLike, its has a
// property) and Node's.
func programDeclared(member *ast.Symbol) bool {
	for _, declaration := range member.Declarations() {
		file := ast.GetSourceFileOfNode(declaration)
		if !load.IsLibrary(file) && !load.IsPrelude(file) && !load.IsNodeLibrary(file) {
			return true
		}
	}
	return false
}

// relationSite is the top-level relation optionalAtSite judged, when it's one value entering one slot:
// the node whose lowered value enters it, and the slot's type there. A relation view keys its entry by
// that node and views the value as that type (lowering_relation_views.go). skip is the fields a spread's later
// properties write over, which the walk judged the spread without, and nil for any other site.
// operand is set when the checked value is a cast but the relation starts at its operand.
type relationSite struct {
	value   *ast.Node
	operand *ast.Node
	target  *checker.Type
	skip    map[string]bool
}

// optionalValueItself says whether optionalValue judges node as the value itself, by its own type,
// rather than looking inside it: a conditional's arms, an arrow's body and parameters, or the handles
// of an assignment used as a value. A literal is judged at its own fields' sites. A compound or logical
// assignment used as a value publishes through its target too, so it's no one value either.
func optionalValueItself(node *ast.Node) bool {
	switch skipped := ast.SkipParentheses(node); skipped.Kind {
	case ast.KindObjectLiteralExpression, ast.KindArrayLiteralExpression, ast.KindConditionalExpression,
		ast.KindArrowFunction:
		return false
	case ast.KindBinaryExpression:
		return !ast.IsAssignmentOperator(skipped.AsBinaryExpression().OperatorToken.Kind)
	}
	return true
}

func init() {
	refusalRules.register(3300, "refuseOptionalWidening", (*lowering).refuseOptionalWidening)
}

// reducedNeverIntersection is whether target is an intersection tsc has already reduced to never, one whose
// discriminants conflict, so it holds no value. Only a reduction tsc computed is read: one it hasn't is an
// inhabited intersection, which fails closed for every caller (optionalWidenedEach, and road B's union read,
// overloadGuardedInhabited).
func reducedNeverIntersection(target *checker.Type) bool {
	return target.Flags()&checker.TypeFlagsIntersection != 0 &&
		target.ObjectFlags()&checker.ObjectFlagsIsNeverIntersectionComputed != 0 &&
		target.ObjectFlags()&checker.ObjectFlagsIsNeverIntersection != 0
}
