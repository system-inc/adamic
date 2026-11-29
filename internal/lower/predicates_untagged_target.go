package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// The Nov 29 decision on #0wewj9w and #712zpvj checks the outer shape at the
// call and leaves primitive fields and nested contents to the checked view.
func (l *lowering) untaggedPredicateMembership(node *ast.Node, value ir.Expression, source, target *checker.Type, local func(string, ir.Type) int, deep bool) ([]ir.Statement, ir.Expression, error) {
	for _, property := range l.checker.GetPropertiesOfType(target) {
		if property.Flags&ast.SymbolFlagsOptional == 0 && l.predicateFieldHasMethods(l.checker.GetTypeOfSymbol(property), map[*checker.Type]bool{}) {
			if deep {
				return nil, nil, l.notYet(node, "a required field holding an untagged record ("+l.checker.TypeToString(target)+")")
			}
			return nil, nil, l.notYet(node, "checked predicate overload target "+l.checker.TypeToString(target))
		}
	}

	if _, err := l.view(node, nil, source, target); err != nil {
		return nil, nil, err
	}
	l.viewSources[len(l.viewSources)-1].narrows = true

	object := fit(value, ir.Union)
	outer := l.jsonObjectArmTest(object)
	var fields []ir.Statement
	var matches ir.Read
	for _, property := range l.checker.GetPropertiesOfType(target) {
		if property.Flags&ast.SymbolFlagsOptional != 0 {
			continue
		}
		of := l.concrete(l.checker.GetTypeOfSymbol(property))
		if !l.isArrayType(of) && !l.untaggedRecord(of, map[*checker.Type]bool{}) {
			continue
		}
		if fields == nil {
			matches = ir.Read{Local: local("predicate_object_matches", ir.Boolean), Of: ir.Boolean}
		}
		field := ir.Read{Local: local("predicate_field", ir.Union), Of: ir.Union}
		read := ir.DynamicProperty{Object: object, Name: property.Name}
		test := l.untaggedPredicateFieldTest(field, of)
		fields = append(fields, ir.If{Condition: matches, Then: []ir.Statement{
			ir.Declare{Local: field.Local, Value: read},
			ir.Assign{Local: matches.Local, Value: test},
		}})
	}
	if fields == nil {
		return nil, outer, nil
	}
	return []ir.Statement{ir.Declare{Local: matches.Local, Value: outer}, ir.If{Condition: matches, Then: fields}}, matches, nil
}

func (l *lowering) predicateFieldHasMethods(field *checker.Type, visited map[*checker.Type]bool) bool {
	field = l.concrete(field)
	if visited[field] {
		return false
	}
	visited[field] = true
	switch {
	case field.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0:
		return slices.ContainsFunc(field.Types(), func(part *checker.Type) bool {
			return l.predicateFieldHasMethods(part, visited)
		})
	case l.isArrayType(field) || checker.IsTupleType(field):
		return slices.ContainsFunc(l.checker.GetTypeArguments(field), func(element *checker.Type) bool {
			return l.predicateFieldHasMethods(element, visited)
		})
	case field.Flags()&checker.TypeFlagsObject == 0 || l.isLibrary(field):
		return false
	}
	return l.callableViewContract(field) || slices.ContainsFunc(l.checker.GetPropertiesOfType(field), func(property *ast.Symbol) bool {
		return property.Flags&ast.SymbolFlagsMethod != 0
	})
}

func (l *lowering) untaggedPredicateFieldTest(value ir.Expression, of *checker.Type) ir.Expression {
	if l.isArrayType(of) || checker.IsTupleType(of) {
		return ir.ArrayIsArray{Value: value}
	}
	if of.Flags()&checker.TypeFlagsUnion == 0 {
		return l.jsonObjectArmTest(value)
	}
	var test ir.Expression = ir.BooleanConstant{Value: false}
	var object, array bool
	for _, member := range of.Types() {
		var name string
		switch {
		case member.Flags()&checker.TypeFlagsStringLike != 0:
			name = "string"
		case member.Flags()&checker.TypeFlagsNumberLike != 0:
			name = "number"
		case member.Flags()&checker.TypeFlagsBooleanLike != 0:
			name = "boolean"
		case member.Flags()&checker.TypeFlagsUndefined != 0:
			name = "undefined"
		case l.isArrayType(member) || checker.IsTupleType(member):
			array = true
		case member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) != 0:
			object = true
		}
		if name != "" {
			isType := ir.Binary{Operator: ir.Equal, Left: ir.TypeOf{Value: value}, Right: ir.StringConstant{Index: l.constant(name)}}
			test = ir.Binary{Operator: ir.Or, Left: test, Right: isType}
		}
	}
	if array {
		test = ir.Binary{Operator: ir.Or, Left: test, Right: ir.ArrayIsArray{Value: value}}
	}
	if object {
		test = ir.Binary{Operator: ir.Or, Left: test, Right: l.jsonObjectArmTest(value)}
	}
	return test
}
