package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

func namespaceStatements(declaration *ast.Node) []*ast.Node {
	body := declaration.AsModuleDeclaration().Body
	if body == nil {
		return nil
	}
	if body.Kind == ast.KindModuleDeclaration {
		return []*ast.Node{body}
	}
	return body.AsModuleBlock().Statements.Nodes
}

func namespaceRuntime(declaration *ast.Node) bool {
	// Ambient declarations describe host values, not executable namespace bodies.
	// The context flag includes nested declarations without their own declare token.
	if declaration.Flags&ast.NodeFlagsAmbient != 0 ||
		ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAmbient) ||
		ast.GetSourceFileOfNode(declaration).IsDeclarationFile {
		return false
	}
	for _, member := range namespaceStatements(declaration) {
		switch member.Kind {
		case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindEmptyStatement:
		case ast.KindModuleDeclaration:
			if namespaceRuntime(member) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// Flatten scoped declarations, never names: the checker's symbols retain every namespace and
// private binding's identity. The qualified-only subset cannot observe a namespace object.
func namespaceDeclarations(statements []*ast.Node) []*ast.Node {
	result := []*ast.Node{}
	for _, statement := range statements {
		if statement.Kind == ast.KindModuleDeclaration {
			result = append(result, namespaceDeclarations(namespaceStatements(statement))...)
		} else {
			result = append(result, statement)
		}
	}
	return result
}

func init() { refusalRules.register(2100, "namespaceRefusal", (*lowering).namespaceRefusal) }

// namespaceVariable identifies direct singleton storage, excluding function-local var.
func namespaceVariable(list *ast.Node) bool {
	return list.Parent != nil && list.Parent.Parent != nil && list.Parent.Parent.Kind == ast.KindModuleBlock
}

// The parser's factory destructuring declares symbols on the renamed identifiers,
// not on the ObjectBindingPattern. Other binding forms retain their own NotYet.
func namespaceObjectBindings(pattern *ast.Node) bool {
	if pattern.Kind != ast.KindObjectBindingPattern {
		return false
	}
	for _, binding := range pattern.AsBindingPattern().Elements.Nodes {
		declared := binding.AsBindingElement()
		if !ast.IsIdentifier(binding.Name()) || declared.Initializer != nil || declared.DotDotDotToken != nil {
			return false
		}
		if declared.PropertyName != nil &&
			!ast.IsIdentifier(declared.PropertyName) &&
			declared.PropertyName.Kind != ast.KindStringLiteral {
			return false
		}
	}
	return true
}

// namespaceDeclaredBefore orders declarations by where they're written: file name, then offset.
func namespaceDeclaredBefore(left, right *ast.Node) bool {
	fileA, fileB := ast.GetSourceFileOfNode(left).FileName(), ast.GetSourceFileOfNode(right).FileName()
	if fileA != fileB {
		return fileA < fileB
	}
	return left.Pos() < right.Pos()
}
