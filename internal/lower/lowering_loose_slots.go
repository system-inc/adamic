package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// noteLooseInit keeps each field, element or entry of a literal lowering just made, read in the
// instantiation being lowered, for the stop to judge once H is whole; the stop keeps only those that land
// in a loose slot. A literal is made as the slot it's written into, unless that slot is loose itself,
// where it keeps its own type.
func (lowering *lowering) noteLooseInit(node *ast.Node) {
	holderOf := func() (*checker.Type, *checker.Type) {
		own := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		if slot := lowering.slotType(node); slot != nil {
			if slot = lowering.concrete(lowering.checker.GetNonNullableType(slot)); !looseSource(slot) {
				return slot, own
			}
		}
		return own, own
	}
	note := func(holder, slot *checker.Type, value, at *ast.Node, field string) {
		lowering.looseInits = append(lowering.looseInits, looseInit{
			holder: holder,
			slot:   slot,
			value:  lowering.concrete(lowering.checker.GetTypeAtLocation(value)),
			node:   at,
			field:  field,
		})
	}
	switch node.Kind {
	case ast.KindObjectLiteralExpression:
		holder, own := holderOf()
		for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
			var value *ast.Node
			switch property.Kind {
			case ast.KindPropertyAssignment:
				value = property.AsPropertyAssignment().Initializer
			case ast.KindShorthandPropertyAssignment:
				value = property.Name()
			case ast.KindSpreadAssignment:
				// A spread can fill any field, so it lands in a loose slot if the literal has one.
				note(holder, nil, property.AsSpreadAssignment().Expression, property, "...")
				continue
			default:
				continue
			}
			if value == nil {
				continue
			}
			if property.Name() == nil || property.Name().Kind == ast.KindComputedPropertyName {
				note(holder, nil, value, property, "[]")
				continue
			}
			key := property.Name().Text()
			slot := lowering.checker.GetTypeOfPropertyOfType(holder, key)
			if slot == nil {
				slot = lowering.checker.GetTypeOfPropertyOfType(own, key)
			}
			if slot == nil {
				for _, info := range lowering.checker.GetIndexInfosOfType(holder) {
					slot = info.ValueType()
				}
			}
			note(holder, slot, value, property, key)
		}
	case ast.KindArrayLiteralExpression:
		holder, _ := holderOf()
		arguments := []*checker.Type{}
		if holder.Flags()&checker.TypeFlagsObject != 0 &&
			holder.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
			(lowering.isArrayType(holder) || checker.IsTupleType(holder)) {
			arguments = lowering.checker.GetTypeArguments(holder)
		}
		for index, element := range node.AsArrayLiteralExpression().Elements.Nodes {
			var slot *checker.Type
			if len(arguments) > 0 {
				slot = arguments[min(index, len(arguments)-1)]
			}
			if element.Kind == ast.KindSpreadElement {
				element = element.AsSpreadElement().Expression
			}
			note(holder, slot, element, element, "")
		}
	case ast.KindNewExpression:
		holder := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		arguments := node.AsNewExpression().Arguments
		if arguments == nil || len(arguments.Nodes) == 0 || !lowering.isLibraryType(holder, "Map", "Set") {
			return
		}
		for _, argument := range lowering.checker.GetTypeArguments(holder) {
			note(holder, argument, arguments.Nodes[0], node, "")
		}
	}
}
