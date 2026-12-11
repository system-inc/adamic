package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// The Nov 29 decision on #0wewj9w and #712zpvj checks the outer shape at the
// call and leaves primitive fields and nested contents to the checked view.
func (lowering *lowering) untaggedPredicateMembership(
	node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
	local func(string, ir.Type) int,
	deep bool,
) ([]ir.Statement, ir.Expression, error) {
	properties := lowering.checker.GetPropertiesOfType(target)
	// An undefined-only field has no checked read (#4cvdkk3), even when optional.
	for _, property := range properties {
		if lowering.checker.GetTypeOfSymbol(property).Flags()&checker.TypeFlagsUndefined != 0 {
			return nil, nil, lowering.notYet(
				node,
				"checked predicate overload target "+lowering.checker.TypeToString(target),
			)
		}
	}
	object := fit(value, ir.Union)
	outer := lowering.jsonObjectArmTest(object)
	var fields []ir.Statement
	var matches ir.Read
	for _, property := range properties {
		if property.Flags()&ast.SymbolFlagsOptional != 0 {
			continue
		}
		of := lowering.concrete(lowering.checker.GetTypeOfSymbol(property))
		if !lowering.isArrayType(of) && !lowering.untaggedRecord(of, map[*checker.Type]bool{}) {
			continue
		}
		if fields == nil {
			matches = ir.Read{Local: local("predicate_object_matches", ir.Boolean), Of: ir.Boolean}
		}
		field := ir.Read{Local: local("predicate_field", ir.Union), Of: ir.Union}
		read := ir.DynamicProperty{Object: object, Name: property.Name()}
		test, untaggedPredicateFieldTestError := lowering.untaggedPredicateFieldTest(node, field, of, target)
		if untaggedPredicateFieldTestError != nil {
			return nil, nil, untaggedPredicateFieldTestError
		}
		fields = append(fields, ir.If{Condition: matches, Then: []ir.Statement{
			ir.Declare{Local: field.Local, Value: read},
			ir.Assign{Local: matches.Local, Value: test},
		}})
	}
	for _, property := range properties {
		if property.Flags()&ast.SymbolFlagsOptional == 0 &&
			lowering.predicateFieldHasMethods(lowering.checker.GetTypeOfSymbol(property), map[*checker.Type]bool{}) {
			if deep {
				return nil, nil, lowering.notYet(
					node,
					"a required field holding an untagged record ("+lowering.checker.TypeToString(target)+")",
				)
			}
			return nil, nil, lowering.notYet(
				node,
				"checked predicate overload target "+lowering.checker.TypeToString(target),
			)
		}
	}

	// The view appends its own entry first and may append nested contracts' entries after it.
	views := len(lowering.viewSources)
	if _, viewError := lowering.view(node, nil, source, target); viewError != nil {
		return nil, nil, viewError
	}
	lowering.viewSources[views].narrows = true

	if fields == nil {
		return nil, outer, nil
	}
	return []ir.Statement{
		ir.Declare{Local: matches.Local, Value: outer},
		ir.If{Condition: matches, Then: fields},
	}, matches, nil
}

// predicateFieldHasMethods is whether field, through a union's or intersection's members and an array's or tuple's
// elements, is a callable view or declares a method, the library's own types aside.
//
// Mutates: visited is the walk's types already met, shared through its recursion so a recursive type ends.
func (lowering *lowering) predicateFieldHasMethods(field *checker.Type, visited map[*checker.Type]bool) bool {
	concrete := lowering.concrete(field)
	if visited[concrete] {
		return false
	}
	visited[concrete] = true
	switch {
	case concrete.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0:
		return slices.ContainsFunc(concrete.Types(), func(part *checker.Type) bool {
			return lowering.predicateFieldHasMethods(part, visited)
		})
	case lowering.isArrayType(concrete) || checker.IsTupleType(concrete):
		return slices.ContainsFunc(lowering.checker.GetTypeArguments(concrete), func(element *checker.Type) bool {
			return lowering.predicateFieldHasMethods(element, visited)
		})
	case concrete.Flags()&checker.TypeFlagsObject == 0 || lowering.isLibrary(concrete):
		return false
	}
	return lowering.callableViewContract(concrete) ||
		slices.ContainsFunc(lowering.checker.GetPropertiesOfType(concrete), func(property *ast.Symbol) bool {
			return property.Flags()&ast.SymbolFlagsMethod != 0
		})
}

func (lowering *lowering) untaggedPredicateFieldTest(
	node *ast.Node,
	value ir.Expression,
	of, target *checker.Type,
) (ir.Expression, error) {
	if lowering.isArrayType(of) || checker.IsTupleType(of) {
		return ir.ArrayIsArray{Value: value}, nil
	}
	if of.Flags()&checker.TypeFlagsUnion == 0 {
		return lowering.jsonObjectArmTest(value), nil
	}
	var test ir.Expression = ir.BooleanConstant{Value: false}
	var object bool
	var array bool
	for _, member := range of.Types() {
		var name string
		// A literal takes its primitive's typeof test, and the checked view checks its exact value.
		switch {
		case member.Flags()&(checker.TypeFlagsString|checker.TypeFlagsStringLiteral) != 0:
			name = "string"
		case member.Flags()&(checker.TypeFlagsNumber|checker.TypeFlagsNumberLiteral) != 0:
			name = "number"
		case member.Flags()&(checker.TypeFlagsBoolean|checker.TypeFlagsBooleanLiteral) != 0:
			name = "boolean"
		case member.Flags()&checker.TypeFlagsUndefined != 0:
			name = "undefined"
		case member.Flags()&checker.TypeFlagsNull != 0:
			// A native dynamic read gives undefined for a bare null reference, so a null arm would disagree with Node.
			return nil, lowering.notYet(
				node,
				"checked predicate overload target "+lowering.checker.TypeToString(target),
			)
		case member.Flags()&checker.TypeFlagsBigIntLike != 0:
			name = "bigint"
		case member.Flags()&checker.TypeFlagsESSymbolLike != 0:
			name = "symbol"
		case lowering.isArrayType(member) || checker.IsTupleType(member):
			array = true
		case member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) != 0 &&
			!lowering.callableViewContract(member):
			object = true
		default:
			return nil, lowering.notYet(
				node,
				"checked predicate overload target "+lowering.checker.TypeToString(target),
			)
		}
		if name != "" {
			isType := ir.Binary{
				Operator: ir.Equal,
				Left:     ir.TypeOf{Value: value},
				Right:    ir.StringConstant{Index: lowering.constant(name)},
			}
			test = ir.Binary{Operator: ir.Or, Left: test, Right: isType}
		}
	}
	if array {
		test = ir.Binary{Operator: ir.Or, Left: test, Right: ir.ArrayIsArray{Value: value}}
	}
	if object {
		test = ir.Binary{Operator: ir.Or, Left: test, Right: lowering.jsonObjectArmTest(value)}
	}
	return test, nil
}
