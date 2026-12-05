package lower

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"path"
	"strings"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/load"
)

// The extension is the claim (docs/0.1.md, item 8; #8pmeaj0). A .a file means sound, so it imports only what is
// proven: a .a file, or Adamic's trusted surface, the axioms of docs/rulings.md's trusted declarations row (Adamic's
// library, the prelude with 'adamic', adamic/http and adamic/workers, and the generated platform bindings), each
// judged by the file the import resolves to, never by its spelling. A .ts imports anything Adamic compiles. And in
// every file a relative import carries its file's extension, so one path names one file and the boundary between
// proven and unproven is visible at the top of each file.

// importBreak is how one import breaks the claim its file makes, or importKept when it keeps it.
type importBreak int

const (
	importKept importBreak = iota
	// importModule is a .a's import of a module by name, not by path, which moduleClaimBreak judges by the file it
	// resolves to.
	importModule
	// importHost is a .a's import of one of Node's modules, node:fs or fs.
	importHost
	// importTypeScript is a .a's import of a .ts, .tsx, .mts or .cts file, a .d.ts among them, by its path or as a
	// package's, or of a package resolving to any file but a .a, a .js among them.
	importTypeScript
	// importOtherFile is a .a's relative import of a file with any other extension, a .js or a .json.
	importOtherFile
	// importExtensionless is a relative import, in any file, whose last segment carries no extension.
	importExtensionless
)

// extensionClaimGrandfathered is the grandfather list (#w3h2sx6, Adamic's ruling): each .a that broke rule 1 the day
// the rule landed, as its path from the repository root, the sha256 of its text and its wave's task, a tab apart. Its
// header is the contract, and TestNoAdamicFileImportsNodeOrTypeScript holds the tree and the list to it, so the list
// only shrinks.
//
//go:embed extension_claim_grandfathered.txt
var extensionClaimGrandfathered string

// grandfatheredClaims is the sha256 of each grandfathered file's text, read once from the list. The compiler keys
// the exemption by a file's text, never its path: harnesses lower a program under another name, a copy at a fixed or
// temporary path (counts_test.go writes each as <source>.a), and a byte-identical copy is the same debt. It's
// temporary, as the list is: each wave removes its lines, and the list goes when it's empty (#8pmeaj0).
var grandfatheredClaims = sync.OnceValue(func() map[string]bool {
	hashes := map[string]bool{}
	for _, line := range strings.Split(extensionClaimGrandfathered, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if fields := strings.Split(line, "\t"); len(fields) == 3 {
			hashes[fields[1]] = true
		}
	}
	return hashes
})

// claimTextHash is the sha256, in hex, of a file's text as Load read it. tsc's file system (vfs's decodeBytes)
// hands the parser a file's bytes unchanged but for a leading UTF-8 byte order mark, which it drops, and normalizes
// no line ending, so the guard, which reads a file's bytes from disk, drops that mark too, and both hash the same
// text. A UTF-16 file, which tsc decodes, would hash apart; the tree holds none.
func claimTextHash(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimPrefix(text, "\uFEFF")))
	return hex.EncodeToString(sum[:])
}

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
	return l.extensionClaimRefusalUnder(module, grandfatheredClaims())
}

// extensionClaimRefusalUnder is extensionClaimRefusal with the grandfathered texts' hashes given, so a test can
// grandfather a text it writes without a line in the list.
func (l *lowering) extensionClaimRefusalUnder(module *ast.SourceFile, grandfathered map[string]bool) error {
	return l.extensionClaimRefusalListed(module, grandfathered, grandfatheredLines())
}

// extensionClaimRefusalListed is extensionClaimRefusalUnder with the list's lines, each file's path and hash, given as
// well, so a test can list an original a copy names without a line in the list.
func (l *lowering) extensionClaimRefusalListed(module *ast.SourceFile, grandfathered map[string]bool, lines map[string]string) error {
	if module.IsDeclarationFile || load.IsPrelude(module) || load.IsLibrary(module) || load.IsApple(module) || strings.HasPrefix(l.program.FileName(module), "bundled://") {
		return nil
	}
	// A grandfathered .a is judged as a .ts is, so rule 1 passes over it and rule 2 still holds. So is a copy of a
	// listed one that a test named (extension_claim_copies.go).
	claimed := strings.HasSuffix(l.program.FileName(module), ".a") && !grandfathered[claimTextHash(module.Text())] && !l.copyOfListed(module, lines)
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
			broken := extensionClaimBreak(claimed, specifier.Text())
			if broken == importModule {
				broken = l.moduleClaimBreak(specifier)
			}
			found = l.importClaimStop(specifier, broken)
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
// an export declaration with a from, an import-equals of require, an import() call, a require() call or an import("x")
// type, typeof import("x") among them, which tsc resolves as it does an import type. It's nil for any other node, and
// for a specifier that isn't a string written in place, which names no module the source shows.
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
	case ast.KindImportType:
		if argument := node.AsImportTypeNode().Argument; argument.Kind == ast.KindLiteralType {
			specifier = argument.AsLiteralTypeNode().Literal
		}
	}
	if specifier == nil || !ast.IsStringLiteralLike(specifier) {
		return nil
	}
	return specifier
}

// extensionClaimBreak is how specifier, imported by a .a file when claimed is set and by a .ts otherwise, breaks the
// file's claim, as far as its spelling says: a relative path by its extension, and a .a's import of a module by name
// is importModule, for moduleClaimBreak to judge by what it resolves to. A relative path is ./ or ../, or . or ..
// alone, as tsc reads one.
func extensionClaimBreak(claimed bool, specifier string) importBreak {
	relative := specifier == "." || specifier == ".." || strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../")
	if !relative {
		if claimed {
			return importModule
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

// moduleClaimBreak judges a .a's import of a module by name by the files that declare the module the checker resolved
// it to, never by its spelling, so a package named adamic-impostor is the package it is. Node's declarations
// (load.IsNodeLibrary) are Node's module, node:fs or fs, and the node: words. Adamic's trusted surface, the library,
// the prelude, which declares 'adamic', adamic/http and adamic/workers, and the Apple bindings the loader serves, is
// kept, as is a package whose file is a .a. Anything else, a package's .ts, .d.ts or .js or a module a program
// declares, is a claim nobody proved, and the .ts words. A module several files declare is Node's if Node declares
// it, and trusted if Adamic does: the others augment it, which ambientRefusal refuses wherever it is written.
//
// An import, an export, an import-equals and an import() of a module tsc can't resolve is TS2307, so Load refuses the
// program before Lower. Only a require() reaches here unresolved: tsc resolves require() only in a JavaScript file,
// and in a TypeScript file it's a call of Node's global require, so it's Node's, and the node: words.
func (l *lowering) moduleClaimBreak(specifier *ast.Node) importBreak {
	symbol := l.checker.GetSymbolAtLocation(specifier)
	if symbol == nil || len(symbol.Declarations) == 0 {
		return importHost
	}
	broken := importTypeScript
	for _, declaration := range symbol.Declarations {
		file := ast.GetSourceFileOfNode(declaration)
		switch {
		case load.IsNodeLibrary(file):
			return importHost
		case load.IsLibrary(file) || load.IsPrelude(file) || load.IsApple(file):
			broken = importKept
		case declaration.Kind == ast.KindSourceFile && !file.IsDeclarationFile && strings.HasSuffix(l.program.FileName(file), ".a"):
			broken = importKept
		}
	}
	return broken
}

// importClaimStop is the refusal of specifier for how it breaks its file's claim, or nil when it keeps it.
func (l *lowering) importClaimStop(specifier *ast.Node, broken importBreak) error {
	written := `"` + specifier.Text() + `"`
	what := "an import of " + written + " in a .a file"
	var fix string
	switch broken {
	case importKept:
		return nil
	case importHost, importModule:
		// extensionClaimRefusal judges an importModule by its resolution before it asks for a stop, so none reaches
		// here; it shares importHost's words so that no stop is ever made without a fix.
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
