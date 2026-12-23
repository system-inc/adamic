package lower

import (
	"reflect"
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A generic body is typed by its type parameter's bound, so for T extends { readonly v: string | number } it works
// from.v as a union's box. Where the caller's T is { readonly v: number } that's a bare number, and native followed
// the number's own bits as an address, on every read of it (#gwy340q). A value that goes into a slot is judged there
// (elementsHeldOtherwise), but binding a type argument makes no slot, so each request for an instance has its type
// arguments judged as values seen as their bounds, by the same walk, with both types concrete
// (Adamic.md#classes.type-argument-binding). What a function in one takes and gives isn't the walk's.

// typeArgumentsHeldOtherwise judges an instance request's type arguments, a function's or a class's, hit or miss.
// mapper is what the request binds, and what it leaves open is read by the mapper in force, so a generic that hands
// its own T on is judged by what T is there.
func (lowering *lowering) typeArgumentsHeldOtherwise(site, declaration *ast.Node, mapper *typeMapper) error {
	if mapper == nil {
		return nil
	}
	for _, parameter := range declaration.TypeParameters() {
		declared := lowering.checker.GetTypeAtLocation(parameter.Name())
		constraint := lowering.checker.GetConstraintOfTypeParameter(declared)
		if constraint == nil {
			continue
		}
		given := lowering.concrete(instantiateType(lowering.checker, declared, mapper))
		bound := lowering.concrete(instantiateType(lowering.checker, constraint, mapper))
		if bound.Flags()&checker.TypeFlagsInstantiable != 0 {
			// Another type parameter the request doesn't fix, whose own bound is what the body reads by.
			if opened := lowering.checker.GetBaseConstraintOfType(bound); opened != nil {
				bound = opened
			}
		}
		if given == declared || given == bound {
			continue
		}
		found := lowering.elementFit(elementFitKey{own: given, slot: bound})
		if found == nil || !lowering.standsForValue(parameter, declaration, map[*ast.Node]bool{}) {
			continue
		}
		return lowering.notYet(site, lowering.elementMismatchWords(
			"a "+lowering.checker.TypeToString(given)+
				" bound to "+
				lowering.checker.TypeToString(declared)+
				", whose bound is "+
				lowering.checker.TypeToString(constraint),
			found,
		))
	}
	return nil
}

// requestMapper is what a call binds declaration's type parameters to, by the checker's own mapper: instance, which
// the body is lowered by, leaves out one that can't be read back from the call's parameters, such as the T of a
// Partial<T>, and the body reads that one's fields as its bound holds them all the same. An overload's call binds the
// overload's own type parameters, which stand for the implementation's one for one.
func (lowering *lowering) requestMapper(
	declaration *ast.Node,
	target, resolved *checker.Signature,
	instance *typeMapper,
) *typeMapper {
	field := reflect.ValueOf(resolved).Elem().FieldByName("mapper")
	if !field.IsValid() || field.Kind() != reflect.Pointer || field.IsNil() || resolved.Target() == nil {
		return instance
	}
	// Unsafe: the field is the checker's *TypeMapper, which typeMapper stands for and only hands back to the checker,
	// never reading through it.
	checked := (*typeMapper)(field.UnsafePointer())
	parameters, binders := declaration.TypeParameters(), []*checker.Type{}
	if resolved.Target() == target {
		for _, parameter := range parameters {
			binders = append(binders, lowering.checker.GetTypeAtLocation(parameter.Name()))
		}
	} else {
		binders = resolved.Target().TypeParameters()
	}
	if len(binders) != len(parameters) {
		return instance
	}
	sources, targets := []*checker.Type{}, []*checker.Type{}
	for index, parameter := range parameters {
		source := lowering.checker.GetTypeAtLocation(parameter.Name())
		bound := lowering.concrete(instantiateType(lowering.checker, binders[index], checked))
		if bound == binders[index] && instance != nil {
			// The checker left it open. The instance's own answer comes second, since where nothing was read back
			// it's the mapper in force, which in a recursive call still says what the call around this one bound.
			bound = instantiateType(lowering.checker, source, instance)
		}
		if bound != nil && bound != source && bound != binders[index] {
			sources, targets = append(sources, source), append(targets, bound)
		}
	}
	return newTypeMapper(sources, targets)
}

// standsForValue reports whether anything in a declaration can hold a value of one of its type parameters. One named
// only to look a type up in it, T['native'] or keyof T, or handed to a generic that only does the same, is a name for
// other types: no value of it exists, so nothing reads a field of one.
// Mutates: seen is the walk's set of type parameters already asked, shared with every declaration it goes into, so one
// that names itself is asked once.
func (lowering *lowering) standsForValue(parameter, declaration *ast.Node, seen map[*ast.Node]bool) bool {
	if seen[parameter] {
		return false
	}
	seen[parameter] = true
	symbol := lowering.symbol(parameter.Name())
	stands := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) && node != parameter.Name() && lowering.symbol(node) == symbol {
			stands = stands || !lowering.namesOtherTypes(node.Parent, seen)
		}
		return stands || node.ForEachChild(visit)
	}
	declaration.ForEachChild(visit)
	return stands
}

// namesOtherTypes reports whether a mention of a type parameter only looks a type up in it.
// Mutates: seen is standsForValue's set, which it hands on.
func (lowering *lowering) namesOtherTypes(reference *ast.Node, seen map[*ast.Node]bool) bool {
	if reference == nil || reference.Kind != ast.KindTypeReference || reference.Parent == nil {
		return false
	}
	around := reference.Parent
	var named *ast.Node
	switch around.Kind {
	case ast.KindIndexedAccessType:
		return around.AsIndexedAccessTypeNode().ObjectType == reference
	case ast.KindTypeOperator:
		return around.AsTypeOperatorNode().Operator == ast.KindKeyOfKeyword
	case ast.KindTypeReference:
		named = around.AsTypeReferenceNode().TypeName
	case ast.KindCallExpression, ast.KindNewExpression, ast.KindExpressionWithTypeArguments:
		named = around.Expression()
	default:
		return false
	}
	index := slices.Index(around.TypeArguments(), reference)
	symbol := lowering.symbol(named)
	if index < 0 || symbol == nil || len(symbol.Declarations()) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		parameters := declaration.TypeParameters()
		file := ast.GetSourceFileOfNode(declaration)
		if index >= len(parameters) ||
			load.IsLibrary(file) ||
			load.IsNodeLibrary(file) ||
			lowering.standsForValue(parameters[index], declaration, seen) {
			return false
		}
	}
	return true
}
