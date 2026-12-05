package main

// This read-only trace follows optionalWidened from the census's f1c9173 implementation.
// It records the nested path which the saved census omitted. No lowering is invoked.
import (
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// relationRow is where a trace found an optional property the source lacks. Its fields are in the order of their
// JSON names, so it encodes with its keys sorted, as the map it replaces did.
type relationRow struct {
	Flags                    uint32 `json:"flags"`
	NeverFlag                bool   `json:"never_flag"`
	Path                     string `json:"path"`
	Property                 string `json:"property"`
	ReducedNeverIntersection bool   `json:"reduced_never_intersection"`
	ShimFlagsMatch           bool   `json:"shim_flags_match"`
	ShimObjectFlagsMatch     bool   `json:"shim_object_flags_match"`
	Source                   string `json:"source"`
	Target                   string `json:"target"`
}

// trace is the first optional property the source lacks on the way from source to target, or nil.
//
// Mutates: visited each pair of types the trace enters is marked, the one record the recursion shares so a cycle
// ends, which valueTrace hands in empty.
func trace(
	typeChecker *checker.Checker,
	source, target *checker.Type,
	path string,
	visited map[[2]*checker.Type]bool,
) *relationRow {
	if source == nil ||
		target == nil ||
		!typeChecker.IsTypeAssignableTo(source, target) ||
		source == target ||
		visited[[2]*checker.Type{source, target}] {
		return nil
	}
	visited[[2]*checker.Type{source, target}] = true
	if source.Flags()&checker.TypeFlagsUnion != 0 {
		for index, memberType := range source.Types() {
			finding := trace(typeChecker, memberType, target, fmt.Sprintf("%s/source-union[%d]", path, index), visited)
			if finding != nil {
				return finding
			}
		}
		return nil
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		for index, memberType := range target.Types() {
			finding := trace(typeChecker, source, memberType, fmt.Sprintf("%s/target-union[%d]", path, index), visited)
			if finding != nil {
				return finding
			}
		}
		return nil
	}
	if source.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return trace(
			typeChecker,
			typeChecker.GetBaseConstraintOfType(source),
			target,
			path+"/source-constraint",
			visited,
		)
	}
	if target.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return trace(
			typeChecker,
			source,
			typeChecker.GetBaseConstraintOfType(target),
			path+"/target-constraint",
			visited,
		)
	}
	if source.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 ||
		target.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
		return nil
	}
	if (typeChecker.IsArrayType(source) || checker.IsTupleType(source)) &&
		(typeChecker.IsArrayType(target) || checker.IsTupleType(target)) {
		sourceArguments, targetArguments := typeChecker.GetTypeArguments(source), typeChecker.GetTypeArguments(target)
		for index, subjectType := range sourceArguments {
			targetIndex := index
			if !checker.IsTupleType(target) {
				targetIndex = 0
			}
			if targetIndex < len(targetArguments) {
				finding := trace(
					typeChecker,
					subjectType,
					targetArguments[targetIndex],
					fmt.Sprintf("%s/element[%d]", path, index),
					visited,
				)
				if finding != nil {
					return finding
				}
			}
		}
		return nil
	}
	for _, symbol := range typeChecker.GetPropertiesOfType(target) {
		declared := typeChecker.GetPropertyOfType(source, symbol.Name())
		if declared == nil {
			if symbol.Flags()&ast.SymbolFlagsOptional != 0 {
				return &relationRow{
					Source:                   typeChecker.TypeToString(source),
					Target:                   typeChecker.TypeToString(target),
					Flags:                    uint32(source.Flags()),
					Property:                 symbol.Name(),
					Path:                     path,
					NeverFlag:                source.Flags()&checker.TypeFlagsNever != 0,
					ShimFlagsMatch:           checker.FlagsOfType(source) == source.Flags(),
					ShimObjectFlagsMatch:     checker.ObjectFlagsOfType(source) == source.ObjectFlags(),
					ReducedNeverIntersection: source.ObjectFlags()&checker.ObjectFlagsIsNeverIntersection != 0,
				}
			}
			continue
		}
		if finding := trace(
			typeChecker,
			typeChecker.GetTypeOfSymbol(declared),
			typeChecker.GetTypeOfSymbol(symbol),
			path+"/property:"+symbol.Name(),
			visited,
		); finding != nil {
			return finding
		}
	}
	sourceSignatures, targetSignatures := typeChecker.GetSignaturesOfType(
		source,
		checker.SignatureKindCall,
	), typeChecker.GetSignaturesOfType(target, checker.SignatureKindCall)
	if len(sourceSignatures) == 1 &&
		len(targetSignatures) == 1 &&
		len(sourceSignatures[0].TypeParameters()) == 0 &&
		len(targetSignatures[0].TypeParameters()) == 0 {
		if finding := trace(
			typeChecker,
			typeChecker.GetReturnTypeOfSignature(sourceSignatures[0]),
			typeChecker.GetReturnTypeOfSignature(targetSignatures[0]),
			path+"/return",
			visited,
		); finding != nil {
			return finding
		}
		x, y := sourceSignatures[0].Parameters(), targetSignatures[0].Parameters()
		for index := 0; index < len(x) && index < len(y); index++ {
			if finding := trace(
				typeChecker,
				typeChecker.GetTypeOfSymbol(y[index]),
				typeChecker.GetTypeOfSymbol(x[index]),
				fmt.Sprintf("%s/parameter[%d]-contravariant", path, index),
				visited,
			); finding != nil {
				return finding
			}
		}
	}
	return nil
}
func targetAt(typeChecker *checker.Checker, node *ast.Node) *checker.Type {
	if node.Kind == ast.KindAsExpression {
		return typeChecker.GetTypeAtLocation(node)
	}
	if subjectType := typeChecker.GetContextualType(node, checker.ContextFlagsNone); subjectType != nil {
		return subjectType
	}
	child := node
	for child.Parent != nil && child.Parent.Kind == ast.KindParenthesizedExpression {
		child = child.Parent
	}
	parent := child.Parent
	if parent == nil {
		return nil
	}
	if parent.Kind == ast.KindConditionalExpression || parent.Kind == ast.KindBinaryExpression {
		return typeChecker.GetTypeAtLocation(parent)
	}
	if parent.Kind == ast.KindReturnStatement || parent.Kind == ast.KindArrowFunction {
		for function := parent; function != nil; function = function.Parent {
			if ast.IsFunctionLike(function) {
				return typeChecker.GetReturnTypeOfSignature(typeChecker.GetSignatureFromDeclaration(function))
			}
		}
	}
	return nil
}
func valueTrace(typeChecker *checker.Checker, node *ast.Node, target *checker.Type, path string) *relationRow {
	operand := node
	if operand.Kind == ast.KindAsExpression {
		operand = operand.AsAsExpression().Expression
	}
	if operand.Kind == ast.KindConditionalExpression {
		expression := operand.AsConditionalExpression()
		for index, branch := range []*ast.Node{expression.WhenTrue, expression.WhenFalse} {
			if finding := valueTrace(
				typeChecker,
				branch,
				target,
				fmt.Sprintf("%s/branch[%d]", path, index),
			); finding != nil {
				return finding
			}
		}
		return nil
	}
	return trace(typeChecker, typeChecker.GetTypeAtLocation(operand), target, path, map[[2]*checker.Type]bool{})
}
