package load

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// WorkersModule and HttpModule are the Workers KV binding's home and the handler types' home, the
// prelude's adamic: modules that declare them (prelude.d.ts). Load, lowering and the worker build
// read each module by this one name, so they can't drift.
const (
	WorkersModule = "adamic:workers/Kv"
	HttpModule    = "adamic:protocols/http/HttpServer"
)

// WorkerKv is the prelude export's symbol identity, never a program's spelling.
func WorkerKv(types *checker.Checker, subjectType *checker.Type) bool {
	module := types.TryFindAmbientModule(WorkersModule)
	if module == nil || subjectType == nil || subjectType.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	for _, symbol := range types.GetExportsOfModule(module) {
		if symbol.Name() != "KvNamespace" || subjectType.Symbol() != symbol {
			continue
		}
		for _, declaration := range symbol.Declarations() {
			if IsPrelude(ast.GetSourceFileOfNode(declaration)) {
				return true
			}
		}
	}
	return false
}

// WorkersImport finds the first source import, including type-only dependencies.
// Every program lowers through it, so a file whose text never names the module is
// skipped before any node is visited, and only a file that names it is walked: an
// import or export declaration, an import-equals' external module reference, or an
// import type anywhere in a type. Two spellings are not found here, and both fail
// closed elsewhere: import("adamic:workers/Kv") as a call, which stops as a dynamic
// import, and a declare module 'adamic:workers/Kv' augmentation, whose members no
// registration names.
func (program *Program) WorkersImport() *ast.Node {
	for _, file := range program.compiler.GetSourceFiles() {
		if IsPrelude(file) ||
			IsLibrary(file) ||
			IsNodeLibrary(file) ||
			!strings.Contains(file.Text(), WorkersModule) {
			continue
		}
		var found *ast.Node
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindStringLiteral && node.Text() == WorkersModule {
				parent := node.Parent
				if parent != nil && (parent.Kind == ast.KindImportDeclaration ||
					parent.Kind == ast.KindExportDeclaration ||
					parent.Kind == ast.KindExternalModuleReference ||
					parent.Kind == ast.KindLiteralType &&
						parent.Parent != nil &&
						parent.Parent.Kind == ast.KindImportType) {
					found = node
					return true
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
		if found != nil {
			return found
		}
	}
	return nil
}
