// Package first_link_option holds the guard that keeps trap mode out of every build: one command sets lower's
// Options.FirstLinkTraps, and nothing else in the tree can. It reads every Go file of the tree, so it's a package of
// its own: go/compiler/lower's key would hold them all beside it, and lower's tests would run in nearly every merge.
package first_link_option

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// firstLinkOptionDoors are the directories, from the repository's root, whose Go files may set any field called
// FirstLinkTraps, lower's Options' and the two backends' of the same name: go/command/adamic_first_link, the one
// command that sets them, and go/compiler/lower, whose own tests set lower's and whose other files may only read it. A
// trap-mode program is measurement and never a product, so a setter anywhere else is how one would leak into a
// build, an oracle run or a gate.
var firstLinkOptionDoors = []string{"go/compiler/lower", "go/command/adamic_first_link"}

// firstLinkOptionBackends are the directories whose Go files may read a FirstLinkTraps but never set one: the
// backends, each refusing a trap-mode program unless its own field is set (native_runtime.Options and
// javascript.Options), and native_runtime, which declares native's.
var firstLinkOptionBackends = []string{"go/compiler/native", "go/compiler/javascript", "go/compiler/native_runtime"}

// firstLinkLowerImport is go/compiler/lower's import path, as a file outside it names lower's Options through.
const firstLinkLowerImport = `"github.com/system-inc/adamic/go/compiler/lower"`

// firstLinkOptionLeaks is every Go file under root that could set a FirstLinkTraps but the door's, by its path from
// root. Outside go/command/adamic_first_link and go/compiler/lower's tests, that's a setter: a composite literal's key,
// an assignment to the field, the field's address taken, which a write could go through, or a literal of lower's
// Options with its fields unkeyed, which sets every one. Outside go/compiler/lower and the backends, it's a read as
// well, and, in a file that isn't a test, a string literal holding the name, which reflection could set the field
// by. override, by path from root, is read in place of a file's text, so a mutant needs no tree of its own. Test
// data, the TypeScript checkout under cohere and node_modules hold no Go of ours, so they aren't walked. A file
// that doesn't parse is a leak if its text names FirstLinkTraps at all, so it fails closed.
func firstLinkOptionLeaks(test *testing.T, root string, override map[string]string) []string {
	test.Helper()
	var leaks []string
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if name := entry.Name(); name == ".git" ||
				name == "testdata" ||
				name == "node_modules" ||
				relative == "libraries/cohere" {
				return filepath.SkipDir
			}
			return nil
		}
		directory := filepath.ToSlash(filepath.Dir(relative))
		test := strings.HasSuffix(relative, "_test.go")
		lowerItself := directory == "go/compiler/lower"
		if !strings.HasSuffix(relative, ".go") || directory == "go/command/adamic_first_link" || lowerItself && test {
			return nil
		}
		reads := lowerItself || slices.Contains(firstLinkOptionBackends, directory)
		text, overridden := override[relative]
		if !overridden {
			contents, readError := os.ReadFile(path)
			if readError != nil {
				return readError
			}
			text = string(contents)
		}
		if !strings.Contains(text, "FirstLinkTraps") && !strings.Contains(text, firstLinkLowerImport) && !lowerItself {
			return nil
		}
		file, parseFileError := parser.ParseFile(token.NewFileSet(), relative, text, parser.SkipObjectResolution)
		if parseFileError != nil {
			if strings.Contains(text, "FirstLinkTraps") {
				leaks = append(leaks, relative+" (doesn't parse, and names FirstLinkTraps)")
			}
			return nil
		}
		// lowerName is how this file names lower's package: "." inside it or by a dot import, its import's name
		// otherwise, and "" in a file that doesn't import it.
		lowerName := ""
		if lowerItself {
			lowerName = "."
		}
		for _, imported := range file.Imports {
			if imported.Path.Value != firstLinkLowerImport {
				continue
			}
			lowerName = "lower"
			if imported.Name != nil {
				lowerName = imported.Name.Name
			}
		}
		options := func(expression ast.Expr) bool {
			switch expression := ast.Unparen(expression).(type) {
			case *ast.Ident:
				return lowerName == "." && expression.Name == "Options"
			case *ast.SelectorExpr:
				name, isName := expression.X.(*ast.Ident)
				return isName && lowerName != "" && name.Name == lowerName && expression.Sel.Name == "Options"
			}
			return false
		}
		unkeyed := func(literal *ast.CompositeLit) bool {
			if len(literal.Elts) == 0 {
				return false
			}
			_, keyed := literal.Elts[0].(*ast.KeyValueExpr)
			return !keyed
		}
		named := func(expression ast.Expr) bool {
			selector, isSelector := ast.Unparen(expression).(*ast.SelectorExpr)
			return isSelector && selector.Sel.Name == "FirstLinkTraps"
		}
		leaked := false
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.KeyValueExpr:
				if key, isName := node.Key.(*ast.Ident); isName && key.Name == "FirstLinkTraps" {
					leaked = true
				}
			case *ast.AssignStmt:
				leaked = leaked || slices.ContainsFunc(node.Lhs, named)
			case *ast.UnaryExpr:
				leaked = leaked || node.Op == token.AND && named(node.X)
			case *ast.SelectorExpr:
				leaked = leaked || !reads && named(node)
			case *ast.BasicLit:
				leaked = leaked ||
					!reads && !test && node.Kind == token.STRING && strings.Contains(node.Value, "FirstLinkTraps")
			case *ast.CompositeLit:
				leaked = leaked || options(node.Type) && unkeyed(node)
				// A slice's, an array's or a map's elements may leave their type out: []lower.Options{{true}}.
				var element ast.Expr
				switch collection := node.Type.(type) {
				case *ast.ArrayType:
					element = collection.Elt
				case *ast.MapType:
					element = collection.Value
				}
				if star, isPointer := element.(*ast.StarExpr); isPointer {
					element = star.X
				}
				if element == nil || !options(element) {
					break
				}
				for _, value := range node.Elts {
					if pair, isPair := value.(*ast.KeyValueExpr); isPair {
						value = pair.Value
					}
					if inner, isLiteral := value.(*ast.CompositeLit); isLiteral && inner.Type == nil && unkeyed(inner) {
						leaked = true
					}
				}
			}
			return !leaked
		})
		if leaked {
			leaks = append(leaks, relative)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	return leaks
}

// Options.FirstLinkTraps has one door: no Go file in the repository but go/command/adamic_first_link and
// go/compiler/lower's tests sets it or either backend's field of the same name, none outside go/compiler/lower and the
// backends reads one, and none of theirs that isn't a test holds the name in a string, so no environment variable, flag
// or gate of adamic's can lower or build a program in trap mode. Mutants, each named: go/command/adamic's
// loweringOptions sets
// FirstLinkTraps: true; go/command/adamic finds the field by its name through reflection; go/command/adamic writes
// lower's Options unkeyed; LowerWithOptions sets it from the environment.
func TestFirstLinkTrapsOptionHasOneDoor(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if leaks := firstLinkOptionLeaks(test, root, nil); len(leaks) != 0 {
		test.Fatalf("FirstLinkTraps can be set outside %v's door: %v", firstLinkOptionDoors, leaks)
	}
	for _, mutant := range []struct{ name, path, before, after string }{
		{
			"loweringOptions setting it",
			"go/command/adamic/main.go",
			"Debug:          debug,\n\t\tModuleFormat:   format,\n\t}",
			"Debug:          debug,\n\t\tModuleFormat:   format,\n\t\tFirstLinkTraps: true,\n\t}",
		},
		{
			"the field found by its name",
			"go/command/adamic/main.go",
			"\nfunc compileLibrary(",
			"\nvar firstLinkField, _ = reflect.TypeFor[lower.Options]().FieldByName(\"FirstLinkTraps\")\n\nfunc compileLibrary(",
		},
		{
			"lower's Options unkeyed",
			"go/command/adamic/main.go",
			"\nfunc compileLibrary(",
			"\nvar unkeyed = lower.Options{true}\n\nfunc compileLibrary(",
		},
		{
			"LowerWithOptions setting it from the environment",
			"go/compiler/lower/lower.go",
			"options Options) (*ir.Program, error) {\n",
			"options Options) (*ir.Program, error) {\n\toptions.FirstLinkTraps = os.Getenv(\"ADAMIC_FIRST_LINK_TRAPS\") == \"1\"\n",
		},
	} {
		text, readError := os.ReadFile(filepath.Join(root, mutant.path))
		if readError != nil {
			test.Fatal(readError)
		}
		if strings.Count(string(text), mutant.before) != 1 {
			test.Fatalf(
				"%s: %s no longer holds %q once; the mutant can't be planted",
				mutant.name,
				mutant.path,
				mutant.before,
			)
		}
		planted := strings.Replace(string(text), mutant.before, mutant.after, 1)
		if leaks := firstLinkOptionLeaks(
			test,
			root,
			map[string]string{mutant.path: planted},
		); !slices.Equal(leaks, []string{mutant.path}) {
			test.Errorf("with %s: got %v, want %s named", mutant.name, leaks, mutant.path)
		}
	}
}

// The door's directory may be there or not: on a tree without go/command/adamic_first_link the guard still finds no
// leak, and one there that sets the option is let through, while the same line in go/command/adamic is named, as an
// assignment or a key. go/compiler/lower's tests may set lower's, and its other files may only read it. A backend
// may read its own field but never set it, by a key, an assignment or the field's address, and anywhere else a
// plain read is named too, as is the name in a string outside a test, and lower's Options unkeyed, through an
// import's own name or with its type left out.
func TestFirstLinkTrapsOptionDoorMayBeAbsent(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	write := func(path, text string) {
		test.Helper()
		if createDirectoryError := os.MkdirAll(
			filepath.Dir(filepath.Join(root, path)),
			0o755,
		); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(filepath.Join(root, path), []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	write(
		"go/compiler/lower/lower.go",
		"package lower\n\ntype Options struct{ FirstLinkTraps bool }\n\nfunc read(options Options) bool { return options.FirstLinkTraps }\n",
	)
	write(
		"go/compiler/lower/lower_test.go",
		"package lower\n\nvar trapped = Options{FirstLinkTraps: true}\n\nvar unkeyed = Options{true}\n",
	)
	write(
		"go/compiler/native/emit.go",
		"package native\n\nfunc refuses(options EmitOptions) bool { return !options.Options.FirstLinkTraps }\n",
	)
	write(
		"go/compiler/javascript/javascript.go",
		"package javascript\n\nfunc refuses(options Options) bool { return !(options).FirstLinkTraps }\n",
	)
	write(
		"go/command/adamic/keyed.go",
		"package main\n\nimport \"github.com/system-inc/adamic/go/compiler/lower\"\n\nvar options = lower.Options{Debug: true}\n",
	)
	write("go/command/adamic/reflect_test.go", "package main\n\nconst field = \"FirstLinkTraps\"\n")
	if leaks := firstLinkOptionLeaks(test, root, nil); len(leaks) != 0 {
		test.Fatalf(
			"without go/command/adamic_first_link, lower and the backends reading theirs: got %v, want no leak",
			leaks,
		)
	}
	write("go/command/adamic_first_link/main.go", "package main\n\nvar options = lower.Options{FirstLinkTraps: true}\n")
	if leaks := firstLinkOptionLeaks(test, root, nil); len(leaks) != 0 {
		test.Fatalf("with go/command/adamic_first_link setting it: got %v, want no leak", leaks)
	}
	write(
		"go/command/adamic/main.go",
		"package main\n\nfunc set(options *lower.Options) { options.FirstLinkTraps = true }\n",
	)
	write("go/command/adamic/options.go", "package main\n\nvar options = lower.Options{FirstLinkTraps: true}\n")
	write(
		"go/command/adamic/read.go",
		"package main\n\nfunc read(options lower.Options) bool { return options.FirstLinkTraps }\n",
	)
	write(
		"go/command/adamic/reflect.go",
		"package main\n\nvar field, _ = reflect.TypeFor[lower.Options]().FieldByName(\"FirstLinkTraps\")\n",
	)
	write(
		"go/command/adamic/unkeyed.go",
		"package main\n\nimport lowering \"github.com/system-inc/adamic/go/compiler/lower\"\n\nvar options = &lowering.Options{true}\n",
	)
	write(
		"go/compiler/javascript/set.go",
		"package javascript\n\nfunc set(options *Options) { (options.FirstLinkTraps), _ = true, 0 }\n",
	)
	write(
		"go/compiler/lower/door.go",
		"package lower\n\nfunc set(options *Options) { options.FirstLinkTraps = true }\n",
	)
	write("go/compiler/lower/positional.go", "package lower\n\nvar options = Options{true}\n")
	write(
		"go/compiler/native/key.go",
		"package native\n\nvar options = EmitOptions{Options: native_runtime.Options{FirstLinkTraps: true}}\n",
	)
	write(
		"go/compiler/native_runtime/address.go",
		"package native_runtime\n\nfunc set(options *Options) { flag := &options.FirstLinkTraps; *flag = true }\n",
	)
	write(
		"go/tests/oracle/elided.go",
		"package oracle\n\nimport \"github.com/system-inc/adamic/go/compiler/lower\"\n\nvar options = map[string]*lower.Options{\"trapped\": {true}}\n",
	)
	want := []string{
		"go/command/adamic/main.go",
		"go/command/adamic/options.go",
		"go/command/adamic/read.go",
		"go/command/adamic/reflect.go",
		"go/command/adamic/unkeyed.go",
		"go/compiler/javascript/set.go",
		"go/compiler/lower/door.go",
		"go/compiler/lower/positional.go",
		"go/compiler/native/key.go",
		"go/compiler/native_runtime/address.go",
		"go/tests/oracle/elided.go",
	}
	if leaks := firstLinkOptionLeaks(test, root, nil); !slices.Equal(leaks, want) {
		test.Fatalf(
			"setters, and a read, a string or an unkeyed Options outside the backends: got %v, want %v",
			leaks,
			want,
		)
	}
}
