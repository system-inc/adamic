package lower

import (
	"path"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/load"
)

// The extension is the claim (docs/0.1.md, item 8; #8pmeaj0). A .a file means sound, so it imports only what is
// proven: a .a file, 'adamic' or an adamic: module, which as a virtual path carries no extension. A .ts imports
// anything Adamic compiles. And in every file a relative import carries its file's extension, so one path names one
// file and the boundary between proven and unproven is visible at the top of each file.

// importBreak is how one import breaks the claim its file makes, or importKept when it keeps it.
type importBreak int

const (
	importKept importBreak = iota
	// importHost is a .a's import of a module that is neither 'adamic' nor adamic:, a node: module among them.
	importHost
	// importTypeScript is a .a's relative import of a .ts, .tsx, .mts or .cts file, a .d.ts among them.
	importTypeScript
	// importOtherFile is a .a's relative import of a file with any other extension, a .js or a .json.
	importOtherFile
	// importExtensionless is a relative import, in any file, whose last segment carries no extension.
	importExtensionless
)

// typeScriptExtensions are the extensions of a file that makes no soundness claim. path.Ext reads a .d.ts as .ts.
var typeScriptExtensions = map[string]bool{".ts": true, ".tsx": true, ".mts": true, ".cts": true}

// extensionClaims judges the claim of every source file the program holds, in the program's order, once a lowering
// and before any step that can stop it. That is every file tsc loaded, whatever form reached it, so a .a reached
// only by an import type, an import() or a require() is judged as the entry is, where moduleOrder's runnable modules
// leave it out. A first-link lowering judges each file as refuse's pre-checks are judged (firstLinkPrecheck): each
// stop traps the top-level statement or function holding it in its own file, and the file is judged again past it.
// A file no import, export or import type reaches, one only an import() or a require() does, has no module path to
// name a unit by (modulePath), so its first stop is a row with no unit, a measurement gap, and judging goes on with
// the next file.
func (l *lowering) extensionClaims() error {
	for _, file := range l.program.SourceFiles() {
		if !l.firstLinkTraps {
			if err := l.extensionClaimRefusal(file); err != nil {
				return err
			}
			continue
		}
		if l.sourceModules == nil {
			l.indexSourceModules()
		}
		if l.sourceModules[file] == "" {
			if err := l.extensionClaimRefusal(file); err != nil {
				l.firstLinkRefusalGap(err)
			}
			continue
		}
		if err := l.firstLinkPrecheck(file, l.extensionClaimRefusal); err != nil {
			return err
		}
	}
	return nil
}

// extensionClaimRefusal refuses a module's first import, in source order, that breaks the claim its extension
// makes. Every form that names a module counts, an import type and a bare import among them, since each puts the
// module in the file's graph: tsc checks a type-only import against what the module declares, so an unproven module
// reached by type is still unproven. Library, prelude and declaration files make no claim and are never judged, nor
// are the files the compiler serves itself, the Apple bindings and whatever is bundled, as the library is.
func (l *lowering) extensionClaimRefusal(module *ast.SourceFile) error {
	if module.IsDeclarationFile || load.IsPrelude(module) || load.IsLibrary(module) || load.IsApple(module) || strings.HasPrefix(l.program.FileName(module), "bundled://") {
		return nil
	}
	claimed := strings.HasSuffix(l.program.FileName(module), ".a")
	var found error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found != nil {
			return true
		}
		if l.firstLinkTrapped[node] {
			// A first-link lowering's trapped unit is past judging (first_link_refusals.go).
			return false
		}
		if specifier := importSpecifier(node); specifier != nil {
			found = l.importClaimStop(specifier, extensionClaimBreak(claimed, specifier.Text()))
			if found != nil {
				return true
			}
		}
		return node.ForEachChild(visit)
	}
	module.AsNode().ForEachChild(visit)
	return found
}

// importSpecifier is the module specifier node names, when node is a form that imports one: an import declaration,
// an export declaration with a from, an import-equals of require, an import() call or a require() call. It's nil for
// any other node, and for a specifier that isn't a string written in place, which names no module the source shows.
// TestNoAdamicFileImportsNodeOrTypeScript reads the repository's .a files with it, so the guard and the refusal
// agree on what an import is.
func importSpecifier(node *ast.Node) *ast.Node {
	var specifier *ast.Node
	switch node.Kind {
	case ast.KindImportDeclaration, ast.KindExportDeclaration:
		specifier = node.ModuleSpecifier()
	case ast.KindImportEqualsDeclaration:
		if reference := node.AsImportEqualsDeclaration().ModuleReference; reference.Kind == ast.KindExternalModuleReference {
			specifier = reference.AsExternalModuleReference().Expression
		}
	case ast.KindCallExpression:
		if ast.IsImportCall(node) || ast.IsRequireCall(node, false) {
			if arguments := node.AsCallExpression().Arguments; arguments != nil && len(arguments.Nodes) > 0 {
				specifier = arguments.Nodes[0]
			}
		}
	}
	if specifier == nil || !ast.IsStringLiteralLike(specifier) {
		return nil
	}
	return specifier
}

// extensionClaimBreak is how specifier, imported by a .a file when claimed is set and by a .ts otherwise, breaks the
// file's claim. A relative path is ./ or ../, or . or .. alone, as tsc reads one.
func extensionClaimBreak(claimed bool, specifier string) importBreak {
	relative := specifier == "." || specifier == ".." || strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../")
	if !relative {
		if claimed && specifier != "adamic" && !strings.HasPrefix(specifier, "adamic:") {
			return importHost
		}
		return importKept
	}
	// The last segment's extension, so a dot in a directory's name is no extension; "." and ".." are directories.
	extension := path.Ext(path.Base(specifier))
	switch {
	case extension == "" || extension == ".":
		return importExtensionless
	case !claimed || extension == ".a":
		// A .ts writes any extension that names its file, ./checker.js for checker.ts as tsc's own source does.
		return importKept
	case typeScriptExtensions[extension]:
		return importTypeScript
	}
	return importOtherFile
}

// importClaimStop is the refusal of specifier for how it breaks its file's claim, or nil when it keeps it.
func (l *lowering) importClaimStop(specifier *ast.Node, broken importBreak) error {
	written := `"` + specifier.Text() + `"`
	what := "an import of " + written + " in a .a file"
	var fix string
	switch broken {
	case importKept:
		return nil
	case importHost:
		fix = "rename it `.ts`, or use `adamic:<area>/<Module>`"
	case importTypeScript:
		fix = "a `.a` can't import a `.ts`; rename the importer `.ts` or make the import `.a`"
	case importOtherFile:
		fix = "a `.a` imports only `.a` files, `'adamic'` and `adamic:` modules; rename the importer `.ts` or make the import `.a`"
	case importExtensionless:
		what = "the relative import " + written + ", which names no extension"
		fix = "every relative import must carry its file's extension: " + l.extensionWritten(specifier)
	}
	return &Refused{Where: l.stopWhere(stopSite{node: specifier, function: -1, statement: -1}), What: what, Fix: fix}
}

// extensionWritten says how to write an extensionless relative specifier with its file's extension: the file the
// checker resolved it to, written as the specifier plus that file's extension, or as the specifier's directory's
// index file when it named a directory. When the checker resolved it to no source file, which a require() in a .ts
// can be, it asks for the extension of whatever file the path names.
func (l *lowering) extensionWritten(specifier *ast.Node) string {
	symbol := l.checker.GetSymbolAtLocation(specifier)
	if symbol == nil || len(symbol.Declarations) == 0 || symbol.Declarations[0].Kind != ast.KindSourceFile {
		return "write the extension of the file \"" + specifier.Text() + "\" names"
	}
	// The name as the program writes it, so a .a reads as .a, never as the .a.ts the loader serves it as.
	name := path.Base(l.program.FileName(symbol.Declarations[0].AsSourceFile()))
	extension := path.Ext(name)
	if strings.HasSuffix(strings.TrimSuffix(name, extension), ".d") {
		extension = ".d" + extension
	}
	if path.Base(specifier.Text()) == strings.TrimSuffix(name, extension) {
		return "write \"" + specifier.Text() + extension + "\""
	}
	return "write \"" + strings.TrimSuffix(specifier.Text(), "/") + "/" + name + "\""
}
