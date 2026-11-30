package lower

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/parser"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
)

// No .a in the repository imports a node: module or a .ts, the two ways a file most often breaks the claim its
// extension makes (docs/0.1.md, item 8; #8pmeaj0), so the refusal never meets one in the tree. Each file is parsed
// with the compiler's own parser and its imports read by importSpecifier and judged by extensionClaimBreak, the
// refusal's own functions, so the guard and the compiler agree on what an import is and which one breaks the claim.
// It reads the source alone, with no program, so a file that doesn't check, or that refuses for another reason, is
// still judged, and with no checker to resolve a module by name, as moduleClaimBreak does, it reads a node: import by
// its scheme, which only Node's modules have, and leaves a bare builtin (fs) and a package to the compiler. node_modules holds packages' own files, and cohere is a submodule, another repository's tree. A
// conformance case that promises a refusal imports what a .a can't on purpose, a_imports_node.a and a_imports_ts.a
// among them, and TestEveryCaseKeepsTheSpecsPromise holds it to the refusal's words, so it isn't judged here.
// Mutant (extension_claim.mutants.md): one .a the rename wave renamed `.ts` named `.a` again, and this goes red
// naming it.
func TestNoAdamicFileImportsNodeOrTypeScript(t *testing.T) {
	t.Parallel()
	// Reads: **/*.a
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var hosts, typeScripts []string
	both := 0
	err = filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" || name == filepath.Join(root, "cohere") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".a") {
			return nil
		}
		source, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if strings.HasPrefix(filepath.ToSlash(relative), "internal/conformance/testdata/") && conformanceRefusedCase(string(source)) {
			return nil
		}
		// The loader serves X.a to the parser as X.a.ts, a TypeScript file (internal/appleimports does the same).
		served := filepath.ToSlash(name) + ".ts"
		parsed := parser.ParseSourceFile(ast.SourceFileParseOptions{FileName: tspath.RootedFilePathFromAbsolute(served), PathKey: tspath.CaseSensitive.PathKey(tspath.RootedPathFromAbsolute(served))}, string(source), core.ScriptKindTS)
		host, typeScript := false, false
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if specifier := importSpecifier(node); specifier != nil {
				switch {
				case strings.HasPrefix(specifier.Text(), "node:"):
					host = true
				case extensionClaimBreak(true, specifier.Text()) == importTypeScript:
					typeScript = true
				}
			}
			node.ForEachChild(visit)
			return false
		}
		parsed.AsNode().ForEachChild(visit)
		if host {
			hosts = append(hosts, filepath.ToSlash(relative))
		}
		if typeScript {
			typeScripts = append(typeScripts, filepath.ToSlash(relative))
		}
		if host && typeScript {
			both++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) > 0 || len(typeScripts) > 0 {
		slices.Sort(hosts)
		slices.Sort(typeScripts)
		t.Errorf("%d .a files import what a .a can't, %d of them both kinds; rename each `.ts`, or make its imports `.a` files, 'adamic' or `adamic:` modules\n%d import a node: module:\n\t%s\n%d import a .ts:\n\t%s",
			len(hosts)+len(typeScripts)-both, both, len(hosts), strings.Join(hosts, "\n\t"), len(typeScripts), strings.Join(typeScripts, "\n\t"))
	}
}

// conformanceRefusedCase reports whether source is a conformance case that promises a refusal: an "Expect: refused"
// line among its leading comments, as internal/conformance's readExpectation reads one.
func conformanceRefusedCase(source string) bool {
	for _, line := range strings.Split(source, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "//") {
			return false
		}
		if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(line, "//")), "Expect: refused ") {
			return true
		}
	}
	return false
}
