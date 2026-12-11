package lower

import (
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// The cycle finder judges every instantiation of a generic class by its own types (cycles.go). Inside
// Maker<Node>, a new Box<T>() is a Box<Node>, though the source only ever writes Box<T>; the checker
// knows how to make that type, but its shim doesn't export the way. These two pull it from the
// checker's own package, as the shim's generated code does for what it exports. They belong in
// cohere's shim (extra-shim.json); until they're there, this is where they are.

// typeMapper is the checker's TypeMapper, held only by pointer here.
type typeMapper struct{}

// Unsafe: the checker's newTypeMapper takes the same two []*checker.Type and gives back a pointer to its
// TypeMapper, which this package holds only as an opaque *typeMapper and hands back to instantiateType unread.
//
//go:linkname newTypeMapper github.com/microsoft/TypeScript/tsc/internal/checker.newTypeMapper
func newTypeMapper(sources []*checker.Type, targets []*checker.Type) *typeMapper

// Unsafe: the checker's (*Checker).instantiateType takes its receiver, a type and a pointer to its TypeMapper and
// gives back a type, as this declares, and the only *typeMapper this package holds is one newTypeMapper gave back.
//
//go:linkname instantiateType github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).instantiateType
func instantiateType(receiver *checker.Checker, proven *checker.Type, mapper *typeMapper) *checker.Type

// typeMapperOf is what a class's type parameters stand for in a type of it, as a mapper the checker
// instantiates with, or the one in force when the class has none.
func (lowering *lowering) typeMapperOf(declaration *ast.Node, classType *checker.Type) *typeMapper {
	parameters := declaration.TypeParameters()
	arguments := lowering.checker.GetTypeArguments(classType)
	if len(parameters) == 0 || len(parameters) != len(arguments) {
		return lowering.typeMapper
	}
	sources := []*checker.Type{}
	for _, parameter := range parameters {
		sources = append(sources, lowering.checker.GetTypeAtLocation(parameter.Name()))
	}
	return newTypeMapper(sources, arguments)
}

// closureNodeOf is where a function value is written.
func (lowering *lowering) closureNodeOf(function int) *ast.Node {
	for _, closure := range lowering.closureRecords {
		if closure.function == function {
			return closure.node
		}
	}
	return nil
}

// concrete is a type as the instantiation being lowered makes it: its type parameters, and those of
// every instantiation it's inside, replaced by what they stand for, and a NoInfer<T> read as its T.
func (lowering *lowering) concrete(proven *checker.Type) *checker.Type {
	if proven == nil {
		return nil
	}
	if lowering.typeMapper != nil {
		return withoutNoInfer(instantiateType(lowering.checker, proven, lowering.typeMapper))
	}
	return withoutNoInfer(proven)
}

// withoutNoInfer is T for a NoInfer<T>, and any other type as it is. NoInfer is only an inference marker:
// the checker holds it as a substitution type whose constraint is unknown (isNoInferType), types every
// use of it as T, and gives it no representation of its own, so a NoInfer<T> is stored, read and judged
// as T (#dwr9t5a). It's kept around a T that could hold a type variable, an object type included
// (isNoInferTargetType), so instantiating NoInfer<S> at S = Symbol still gives NoInfer<Symbol>. An array
// of them is unwrapped where its element passes through concrete, as kept's representation does.
func withoutNoInfer(proven *checker.Type) *checker.Type {
	unwrapped := proven
	for unwrapped.Flags()&checker.TypeFlagsSubstitution != 0 &&
		unwrapped.AsSubstitutionType().SubstConstraint().Flags()&checker.TypeFlagsUnknown != 0 {
		unwrapped = unwrapped.AsSubstitutionType().BaseType()
	}
	return unwrapped
}

// classNodeFor is where a class type's class is declared, to point at.
func (lowering *lowering) classNodeFor(proven *checker.Type) *ast.Node {
	if symbol := proven.Symbol(); symbol != nil && len(symbol.Declarations()) > 0 {
		return symbol.Declarations()[0]
	}
	return nil
}
