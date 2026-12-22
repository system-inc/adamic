package build_cache

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sysrootHolding is a sysroot of one library that holds text.
func sysrootHolding(test *testing.T, text string) string {
	test.Helper()
	directory := test.TempDir()
	if writeError := os.WriteFile(filepath.Join(directory, "libc.a"), []byte(text), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return directory
}

// A product built for WebAssembly, which says so by a flag or by its clang's report, is held by what the sysroot's
// files hold, wherever it is laid, and any other product's keys are the same with a sysroot, with another and with
// none. The files are read once in a process. Mutants: the sysroot left out; the sysroot held by every product; the
// sysroot read for every key.
//
// Not parallel: test.Setenv changes the whole process's environment.
func TestOnlyAWasiProductIsHeldByTheSysroot(test *testing.T) {
	withNoSetting(test)
	first, same, other := sysrootHolding(test, "one"), sysrootHolding(test, "one"), sysrootHolding(test, "two")
	for name, inputs := range map[string]Inputs{
		"by a flag":   {Name: "wasm", Flags: []string{"flag " + wasiTarget}},
		"by its tool": {Name: "wasm", Toolchain: []string{"clang " + wasiTarget + " --version: clang version 20"}},
	} {
		keys := map[string][2]string{}
		for _, sysroot := range []string{"", first, same, other} {
			test.Setenv(wasiSysroot, sysroot)
			keys[sysroot] = bothKeys(test, inputs)
		}
		if keys[first] != keys[same] {
			test.Errorf("%s: the same sysroot laid elsewhere moves the keys to %q, from %q", name, keys[same],
				keys[first])
		}
		for _, apart := range []string{"", other} {
			if keys[first][0] == keys[apart][0] || keys[first][1] == keys[apart][1] {
				test.Errorf("%s: another sysroot leaves the keys %q as %q", name, keys[apart], keys[first])
			}
		}
	}
	for _, sysroot := range []string{"", first, other} {
		test.Setenv(wasiSysroot, sysroot)
		if keys := bothKeys(test, plainInputs); keys != [2]string{plainKey, plainNameKey} {
			test.Errorf("a sysroot moves the keys of a product that isn't built with it to %q", keys)
		}
	}
	read := sysrootValue(first)
	if writeError := os.WriteFile(filepath.Join(first, "libc.a"), []byte("three"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if again := sysrootValue(first); again != read {
		test.Errorf("the sysroot is read again in one process: %q, then %q", read, again)
	}
}

// askingNames are build_cache's functions that ask for a product of inputs their caller declares.
var askingNames = []string{
	"BuiltAhead", "BuiltElsewhere", "Get", "LeanGet", "LeanProduct", "LeanProductOf", "Product",
}

// A recipePart is what one name of a package does toward a product: whether it asks for one, builds for WebAssembly, or
// says the target in what the product declares, and the names it uses.
type recipePart struct {
	asks, wasi, named bool
	uses              map[string]bool
}

// forgetfulRecipes are the functions of one directory's files that ask for a product, reach a build for WebAssembly by
// the names they use, and never say its target in what they declare. What builds for it is found by how: the target by
// its name, the compiler's `--wasm`, the sysroot, or a helper of wasitest's or native_runtime's that needs one. What
// says the target is a `--target=` among flags or a report's arguments, the flags of a runtime request, or
// runtime_products, whose Inputs hold those. Only the files recipes are in are followed, tests and those that ask
// build_cache, since the compiler's own code builds for whatever target it is handed.
func forgetfulRecipes(test *testing.T, files map[string]string) []string {
	test.Helper()
	parts := map[string]*recipePart{}
	for _, name := range sortedNames(files) {
		file, parseError := parser.ParseFile(token.NewFileSet(), name, files[name], parser.SkipObjectResolution)
		if parseError != nil {
			test.Fatal(parseError)
		}
		imported := map[string]string{}
		for _, spec := range file.Imports {
			if from, isText := spelled(spec.Path); isText {
				named := path.Base(from)
				if spec.Name != nil {
					named = spec.Name.Name
				}
				imported[named] = path.Base(from)
			}
		}
		asksHere := false
		for _, from := range imported {
			asksHere = asksHere || from == "build_cache"
		}
		if !strings.HasSuffix(name, "_test.go") && !asksHere {
			continue
		}
		read := func(name string, node ast.Node) {
			part := parts[name]
			if part == nil {
				part = &recipePart{uses: map[string]bool{}}
				parts[name] = part
			}
			ast.Inspect(node, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.BasicLit:
					text, isText := spelled(node)
					part.wasi = part.wasi || isText &&
						(strings.Contains(text, "wasm32-wasi") || text == "--wasm" || text == wasiSysroot)
					part.named = part.named || isText && strings.HasPrefix(text, "--target=")
				case *ast.SelectorExpr:
					if from, isNamed := node.X.(*ast.Ident); isNamed {
						part.asks = part.asks || imported[from.Name] == "build_cache" &&
							slices.Contains(askingNames, node.Sel.Name)
						part.wasi = part.wasi || imported[from.Name] == "wasitest"
						part.named = part.named || imported[from.Name] == "runtime_products"
					}
					part.wasi = part.wasi || node.Sel.Name == "WasiClang"
					part.named = part.named || node.Sel.Name == "Portable"
				case *ast.Ident:
					part.uses[node.Name] = true
				}
				return true
			})
		}
		for _, declaration := range file.Decls {
			switch declared := declaration.(type) {
			case *ast.FuncDecl:
				read(declared.Name.Name, declared)
			case *ast.GenDecl:
				for _, spec := range declared.Specs {
					if values, isValues := spec.(*ast.ValueSpec); isValues {
						for _, named := range values.Names {
							read(named.Name, values)
						}
					}
				}
			}
		}
	}
	var forgetful []string
	for _, name := range sortedNames(parts) {
		if !parts[name].asks {
			continue
		}
		reached := map[string]bool{name: true}
		wasi, named := false, false
		for waiting := []string{name}; len(waiting) > 0; waiting = waiting[1:] {
			part := parts[waiting[0]]
			wasi, named = wasi || part.wasi, named || part.named
			for used := range part.uses {
				if parts[used] != nil && !reached[used] {
					reached[used] = true
					waiting = append(waiting, used)
				}
			}
		}
		if wasi && !named {
			forgetful = append(forgetful, name)
		}
	}
	return forgetful
}

// sortedNames are values' names in order.
func sortedNames[Value any](values map[string]Value) []string {
	var names []string
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// A recipe that builds for WebAssembly and never says so is found by how it builds, through its helpers, and one that
// says the target, by a flag, a report or a runtime request's flags, isn't, nor one that builds for this machine alone.
// Mutants: what a recipe's helpers do left unfollowed; a compiler's `--wasm` taken for nothing.
func TestARecipeThatForgetsItsWasiTargetIsFound(test *testing.T) {
	test.Parallel()
	const head = "package a\n\nimport \"github.com/system-inc/adamic/go/compiler/build_cache\"\n\n"
	const made = "func made() { build_cache.Product(nil, build_cache.Inputs{"
	const build = "}, build) }\nfunc build() { run("
	for _, row := range []struct {
		name, source string
		forgets      bool
	}{
		{"native", made + build + "\"build\") }", false},
		{"by the target", made + build + "\"--target\", \"wasm32-wasi\") }", true},
		{"by the compiler", made + build + "\"worker\", \"--wasm\") }", true},
		{"by the sysroot", made + build + "os.Getenv(\"WASI_SYSROOT\")) }", true},
		{"said by a report", made + "Toolchain: tools()" + build + "\"wasm32-wasi\") }\n" +
			"func tools() string { return tool(\"--target=\" + target) }", false},
		{"said by a request", made + "Flags: request.Portable" + build + "\"wasm32-wasi\") }", false},
	} {
		forgetful := forgetfulRecipes(test, map[string]string{"a_test.go": head + row.source})
		var want []string
		if row.forgets {
			want = []string{"made"}
		}
		if !slices.Equal(forgetful, want) {
			test.Errorf("%s: the recipes that forget are %q, want %q", row.name, forgetful, want)
		}
	}
}

// Every recipe of the tree that builds for WebAssembly says its target in what it declares, so its key holds the
// sysroot (buildsForWasi).
func TestEveryRecipeThatBuildsForWasiNamesItsTarget(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root := repositoryRootForTest(test)
	directories := map[string]map[string]string{}
	walkError := filepath.WalkDir(filepath.Join(root, "go"), func(at string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() && (entry.Name() == "testdata" || entry.Name() == "node_modules" ||
			at == filepath.Join(root, "go", "compiler", "build_cache")) {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(at) != ".go" {
			return nil
		}
		contents, readError := os.ReadFile(at)
		if readError != nil {
			return readError
		}
		directory := filepath.Dir(at)
		if directories[directory] == nil {
			directories[directory] = map[string]string{}
		}
		directories[directory][entry.Name()] = string(contents)
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	for _, directory := range sortedNames(directories) {
		for _, recipe := range forgetfulRecipes(test, directories[directory]) {
			test.Errorf("%s in %s asks for a product built for wasm32-wasi and never says so in what it declares, so "+
				"its key doesn't hold the sysroot it's linked with: read its clang's report with "+
				"`--target=wasm32-wasi`, or give it the request's Portable flags", recipe, directory)
		}
	}
}
