package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// An ESM namespace qualification denotes the export's live binding, even through
// re-export barrels. A structural object with the same type is not that binding.
func (lowering *lowering) moduleNamespace(node *ast.Node) bool {
	symbol := lowering.symbol(ast.SkipParentheses(node))
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindSourceFile &&
			!load.IsLibrary(declaration.AsSourceFile()) &&
			!load.IsPrelude(declaration.AsSourceFile()) {
			return true
		}
	}
	return false
}

func (lowering *lowering) moduleNamespaceRefusal(node *ast.Node) error {
	if lowering.namespaceValueNode(node) && lowering.moduleNamespace(node) {
		view, namespaceEnumViewOfError := lowering.namespaceEnumViewOf(node)
		if namespaceEnumViewOfError != nil {
			return namespaceEnumViewOfError
		}
		parent := node.Parent
		if view == nil &&
			(parent == nil || parent.Kind != ast.KindPropertyAccessExpression || parent.Expression() != node) {
			return lowering.notYet(node, "an ESM namespace object used as a value; use qualified live bindings")
		}
	}
	if node.Kind != ast.KindPropertyAccessExpression || !lowering.moduleNamespace(node.Expression()) {
		return nil
	}
	symbol := lowering.symbol(node)
	if symbol == nil {
		return nil
	}
	for _, declaration := range symbol.Declarations() {
		if ast.IsFunctionLike(declaration) && namespaceOwnThis(declaration) {
			return lowering.notYet(
				node,
				"an ESM namespace function observing its receiver; the module object is not represented",
			)
		}
	}
	return nil
}

// namespaceEnumView is the enum declaration (ns as Readonly<Record<"K", V>>).K reads, the way tsc's
// debug.ts reads an enum object through its own ESM namespace, or nil. It's admitted only when all of
// these hold (Adamic's ruling on #52zja36, Nov 6):
//   - ns is an ESM namespace;
//   - the cast's type has one property, K, read only, and no index, so K is one string literal;
//   - the namespace's export K resolves, through export *, to an enum declaration whose object exists;
//   - V is a readonly string-index view whose value type holds every value the enum's table holds:
//     string | number for a numeric enum, whose reverse keys hold its names.
//
// Such a read is the enum's live binding, the same one ns.K reads. Every other use of the namespace
// object stays as it was.
func (lowering *lowering) namespaceEnumView(node *ast.Node) (*ast.Node, error) {
	if node.Kind != ast.KindPropertyAccessExpression ||
		node.AsPropertyAccessExpression().QuestionDotToken != nil ||
		node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, nil
	}
	cast := ast.SkipParentheses(node.Expression())
	if cast.Kind != ast.KindAsExpression {
		return nil, nil
	}
	namespace := ast.SkipParentheses(cast.AsAsExpression().Expression)
	if !ast.IsIdentifier(namespace) || !lowering.moduleNamespace(namespace) {
		return nil, nil
	}
	name := node.Name().Text()
	viewed := lowering.checker.GetTypeAtLocation(cast)
	properties := lowering.checker.GetPropertiesOfType(viewed)
	if len(properties) != 1 ||
		properties[0].Name() != name ||
		!lowering.checker.IsReadonlySymbol(properties[0]) ||
		len(lowering.checker.GetIndexInfosOfType(viewed)) != 0 {
		return nil, nil
	}
	target := lowering.namespaceExport(namespace, name)
	if target == nil ||
		target.Flags()&ast.SymbolFlagsEnum == 0 ||
		target.ValueDeclaration() == nil ||
		target.ValueDeclaration().Kind != ast.KindEnumDeclaration ||
		len(target.Declarations()) != 1 {
		return nil, nil
	}
	declaration := target.ValueDeclaration()
	if built, enumObjectBuiltError := lowering.enumObjectBuilt(declaration); enumObjectBuiltError != nil || !built {
		return nil, enumObjectBuiltError
	}
	view := lowering.checker.GetTypeOfSymbol(properties[0])
	infos := lowering.checker.GetIndexInfosOfType(view)
	if len(infos) != 1 ||
		infos[0].KeyType().Flags() != checker.TypeFlagsString ||
		!infos[0].IsReadonly() ||
		len(lowering.checker.GetPropertiesOfType(view)) != 0 {
		return nil, nil
	}
	// An enum whose fields don't lower stops at its declaration, so the cast stays as it was.
	fields, enumFieldsError := lowering.enumFields(declaration)
	if enumFieldsError != nil {
		return nil, nil
	}
	for _, field := range fields {
		held := lowering.checker.GetStringType()
		if field.Value.Type() == ir.Number {
			held = lowering.checker.GetNumberType()
		}
		if !lowering.checker.IsTypeAssignableTo(held, infos[0].ValueType()) {
			return nil, nil
		}
	}
	return declaration, nil
}

// namespaceEnumViewOf is the enum namespaceEnumView admits where node is the namespace it casts, or nil.
func (lowering *lowering) namespaceEnumViewOf(node *ast.Node) (*ast.Node, error) {
	access := lowering.namespaceCastAccess(node)
	if access == nil {
		return nil, nil
	}
	return lowering.namespaceEnumView(access)
}

// namespaceCastAccess is (node as T).K, the property read of a cast whose operand is node, or nil. The
// operand may be parenthesized, ((ts) as T).K, and node either the name or its parentheses.
func (lowering *lowering) namespaceCastAccess(node *ast.Node) *ast.Node {
	cast := node.Parent
	for cast != nil && cast.Kind == ast.KindParenthesizedExpression {
		cast = cast.Parent
	}
	if cast == nil ||
		cast.Kind != ast.KindAsExpression ||
		ast.SkipParentheses(cast.AsAsExpression().Expression) != ast.SkipParentheses(node) {
		return nil
	}
	access := cast.Parent
	for access != nil && access.Kind == ast.KindParenthesizedExpression {
		access = access.Parent
	}
	if access == nil ||
		access.Kind != ast.KindPropertyAccessExpression ||
		ast.SkipParentheses(access.Expression()) != cast {
		return nil
	}
	return access
}

// qualifiedNamespaceRead reports whether node, a namespace, is read only for one export: ns.K.
func (lowering *lowering) qualifiedNamespaceRead(node *ast.Node) bool {
	parent := node.Parent
	return parent != nil && parent.Kind == ast.KindPropertyAccessExpression && parent.Expression() == node
}

// namespaceExport is the value a namespace's export name resolves to, through export * and aliases,
// as recordExports resolves them, or nil. A type-only export has no value.
func (lowering *lowering) namespaceExport(namespace *ast.Node, name string) *ast.Symbol {
	for _, exported := range lowering.namespaceExportSymbols(namespace) {
		if exported.Name() == name {
			return lowering.resolvedExport(exported)
		}
	}
	return nil
}

func (lowering *lowering) namespaceExportSymbols(namespace *ast.Node) []*ast.Symbol {
	module := lowering.symbol(namespace)
	if module == nil {
		return nil
	}
	return lowering.checker.GetExportsOfModule(module)
}

func (lowering *lowering) resolvedExport(exported *ast.Symbol) *ast.Symbol {
	if lowering.checker.GetTypeOnlyAliasDeclaration(exported) != nil {
		return nil
	}
	resolved := exported
	if exported.Flags()&ast.SymbolFlagsAlias != 0 {
		resolved = lowering.checker.GetAliasedSymbol(exported)
	}
	return lowering.checker.GetExportSymbolOfSymbol(resolved)
}
