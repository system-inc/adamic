package lower

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type tagScanGenericWrite struct {
	node, owner *ast.Node
}

type tagScanGenericUses struct {
	calls   []*ast.Node
	escaped bool
}

func (s *tagWriteScanner) recordGenericWrite(node *ast.Node) {
	if filepath.Base(ast.GetSourceFileOfNode(node).FileName().AsString()) != "core.ts" {
		return
	}
	for owner := node.Parent; owner != nil; owner = owner.Parent {
		if !ast.IsFunctionLike(owner) {
			continue
		}
		if owner.Kind == ast.KindFunctionDeclaration && owner.Name() != nil &&
			(owner.Name().Text() == "assign" || owner.Name().Text() == "extend") {
			for _, parameter := range owner.TypeParameters() {
				if parameter.Name().Text() == "T" {
					s.genericWrites = append(s.genericWrites, tagScanGenericWrite{node, owner})
					break
				}
			}
		}
		return
	}
}

func (s *tagWriteScanner) reportGenericWrites(files []*ast.SourceFile) {
	if len(s.genericWrites) == 0 {
		return
	}
	uses := map[*ast.Node]*tagScanGenericUses{}
	for _, write := range s.genericWrites {
		uses[write.owner] = &tagScanGenericUses{}
	}
	for _, file := range files {
		if !file.IsDeclarationFile {
			tagScanWalk(file.AsNode(), func(node *ast.Node) { s.recordGenericUse(node, uses) })
		}
	}
	for _, write := range s.genericWrites {
		found := uses[write.owner]
		site := s.location(write.node)
		tagged := 0
		for _, call := range found.calls {
			t := s.genericArgument(call, write.owner)
			typeText, carrier := "<unresolved>", "none"
			if t != nil {
				typeText = strings.Join(strings.Fields(s.checker.TypeToString(t)), " ")
				if s.mayReceiveTag(t) {
					tagged++
					carrier = s.genericCarrier(t)
				}
			}
			fmt.Fprintf(s.out, "TAGGENERIC %s call=%s T=%s carrier=%s\n", site, s.location(call), typeText, carrier)
		}
		escaped := "no"
		if found.escaped {
			escaped = "yes"
		}
		fmt.Fprintf(s.out, "TAGGENERIC %s escaped=%s\n", site, escaped)
		fmt.Fprintf(s.out, "TAGGENERIC %s calls=%d tagged=%d\n", site, len(found.calls), tagged)
	}
}

func (s *tagWriteScanner) recordGenericUse(node *ast.Node, uses map[*ast.Node]*tagScanGenericUses) {
	switch node.Kind {
	case ast.KindCallExpression:
		ref := tagScanUnwrap(node.Expression())
		if found := uses[tagScanFunctionDeclaration(s.genericValueSymbol(ref))]; found != nil {
			found.calls = append(found.calls, node)
		}
	case ast.KindBindingElement:
		if node.Parent.Kind != ast.KindObjectBindingPattern || node.AsBindingElement().DotDotDotToken != nil {
			return
		}
		patternOwner := node.Parent.Parent
		if patternOwner.Kind != ast.KindVariableDeclaration && patternOwner.Kind != ast.KindParameter {
			return
		}
		init := patternOwner.Initializer()
		if init == nil {
			return
		}
		name := node.AsBindingElement().PropertyName
		if name == nil {
			name = node.Name()
		}
		if name.Kind == ast.KindIdentifier || name.Kind == ast.KindStringLiteral {
			symbol := s.checker.GetPropertyOfType(s.checker.GetTypeAtLocation(init), name.Text())
			if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
				symbol = s.checker.GetAliasedSymbol(symbol)
			}
			if found := uses[tagScanFunctionDeclaration(symbol)]; found != nil {
				found.escaped = true
			}
		}
	case ast.KindIdentifier, ast.KindElementAccessExpression:
		if ast.IsPartOfTypeNode(node) || (ast.IsDeclarationName(node) && node.Parent.Kind != ast.KindShorthandPropertyAssignment) || node.Parent.Kind == ast.KindTypeQuery {
			return
		}
		switch node.Parent.Kind {
		case ast.KindImportSpecifier, ast.KindExportSpecifier, ast.KindImportClause, ast.KindNamespaceImport:
			// Naming an internal function in an import or re-export does
			// not pass its value. Uses of the resolved alias are scanned.
			return
		}
		ref := node
		if node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
			ref = node.Parent
		}
		found := uses[tagScanFunctionDeclaration(s.genericValueSymbol(ref))]
		if found == nil {
			return
		}
		for ref.Parent != nil && isTagScanCalleeWrapper(ref.Parent, ref) {
			ref = ref.Parent
		}
		if parent := ref.Parent; parent == nil || parent.Kind != ast.KindCallExpression || parent.Expression() != ref {
			found.escaped = true
		}
	}
}

func isTagScanCalleeWrapper(parent, child *ast.Node) bool {
	switch parent.Kind {
	case ast.KindParenthesizedExpression, ast.KindNonNullExpression, ast.KindAsExpression,
		ast.KindTypeAssertionExpression, ast.KindSatisfiesExpression:
		return parent.Expression() == child
	}
	return false
}

func (s *tagWriteScanner) genericValueSymbol(ref *ast.Node) *ast.Symbol {
	symbol := s.checker.GetSymbolAtLocation(ref)
	if symbol == nil {
		if name := tagScanAccessName(ref); name != nil {
			symbol = s.checker.GetSymbolAtLocation(name)
		}
	}
	if ref.Kind == ast.KindIdentifier && ref.Parent.Kind == ast.KindShorthandPropertyAssignment {
		symbol = s.checker.GetShorthandAssignmentValueSymbol(ref.Parent)
	}
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = s.checker.GetAliasedSymbol(symbol)
	}
	return symbol
}

func (s *tagWriteScanner) genericArgument(call, owner *ast.Node) *checker.Type {
	sig := s.checker.GetResolvedSignature(call)
	if sig == nil || sig.Target() == nil {
		return nil
	}
	decl := sig.Target().Declaration()
	if decl == nil || tagScanFunctionDeclaration(s.checker.GetSymbolOfDeclaration(decl)) != owner {
		return nil
	}
	// The checker uses this mapper when printing a resolved signature's type
	// arguments. Reuse it here to keep the instantiated type object available
	// for assignability. The pinned shim does not expose Signature.mapper.
	field := reflect.ValueOf(sig).Elem().FieldByName("mapper")
	if !field.IsValid() || field.Kind() != reflect.Pointer || field.IsNil() {
		return nil
	}
	mapper := (*typeMapper)(field.UnsafePointer())
	for _, parameter := range sig.Target().TypeParameters() {
		if symbol := parameter.Symbol(); symbol != nil && symbol.Name == "T" {
			return instantiateType(s.checker, parameter, mapper)
		}
	}
	return nil
}

func (s *tagWriteScanner) genericCarrier(t *checker.Type) string {
	best := ""
	for carrier := range s.carriers {
		if s.carrierFits(carrier, t) {
			text := strings.Join(strings.Fields(s.checker.TypeToString(carrier)), " ")
			if best == "" || text < best {
				best = text
			}
		}
	}
	if best == "" {
		return "none"
	}
	return best
}
