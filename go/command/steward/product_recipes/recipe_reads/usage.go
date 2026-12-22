package recipe_reads

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	modulePath        = "github.com/system-inc/adamic/"
	productTestPrefix = "TestProduct_"
)

// A Usage is who names whom in the tree's Go: for each name a package declares, as `<directory>.<name>` (inFunction),
// the declarations that name it. It is by names alone, so it holds each function that runs another and more besides: a
// method is taken for used wherever its package or one that imports it names a method so.
type Usage struct {
	users map[string]map[string]bool
	// tests are each directory's product tests, as `<directory> <test>`.
	tests map[string][]string
	// elsewhere are the product tests this machine's build leaves out, each with where it is built.
	elsewhere map[string]string
}

// Elsewhere is where test, as `<directory> <test>`, is built when this machine leaves it out by its file's build
// constraint, "" when it is built here.
func (found Usage) Elsewhere(test string) string {
	return found.elsewhere[test]
}

// builtElsewhere is where the file named name in directory is built, "" when this machine's build holds it.
func builtElsewhere(directory string, name string) (string, error) {
	here := build.Default
	held, matchError := here.MatchFile(directory, name)
	if held || matchError != nil {
		return "", matchError
	}
	for _, other := range []struct{ goos, called string }{{"darwin", "a Mac"}, {"linux", "Linux"}} {
		here.GOOS = other.goos
		if held, matchError = here.MatchFile(directory, name); held || matchError != nil {
			return other.called, matchError
		}
	}
	return "another platform", nil
}

// parsedPackage is one package's files, its external tests' among them, and the names they declare.
type parsedPackage struct {
	files    []*ast.File
	declared map[string]bool
	methods  map[string][]string
}

// UsageOf reads the Go under root's go folder. testdata's isn't the tree's.
func UsageOf(root string) (Usage, error) {
	packages := map[string]*parsedPackage{}
	elsewhere := map[string]string{}
	walkError := filepath.WalkDir(filepath.Join(root, "go"), func(at string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(at) != ".go" {
			return nil
		}
		file, parseError := parser.ParseFile(token.NewFileSet(), at, nil, parser.SkipObjectResolution)
		if parseError != nil {
			return parseError
		}
		relative, relativePathError := filepath.Rel(root, filepath.Dir(at))
		if relativePathError != nil {
			return relativePathError
		}
		directory := filepath.ToSlash(relative)
		if packages[directory] == nil {
			packages[directory] = &parsedPackage{declared: map[string]bool{}, methods: map[string][]string{}}
		}
		packages[directory].files = append(packages[directory].files, file)
		where, builtError := builtElsewhere(filepath.Dir(at), filepath.Base(at))
		if where != "" {
			for _, declaration := range file.Decls {
				for _, name := range declaredNames(declaration) {
					elsewhere[directory+" "+name] = where
				}
			}
		}
		return builtError
	})
	if walkError != nil {
		return Usage{}, walkError
	}
	for _, each := range packages {
		for _, file := range each.files {
			for _, declaration := range file.Decls {
				for _, name := range declaredNames(declaration) {
					each.declared[name] = true
					if _, method, isMethod := strings.Cut(name, "."); isMethod {
						each.methods[method] = append(each.methods[method], name)
					}
				}
			}
		}
	}
	found := Usage{users: map[string]map[string]bool{}, tests: map[string][]string{}, elsewhere: elsewhere}
	for directory, each := range packages {
		for name := range each.declared {
			if isProductTest(directory + "." + name) {
				found.tests[directory] = append(found.tests[directory], directory+" "+name)
			}
		}
		for _, file := range each.files {
			found.addFile(packages, directory, file)
		}
	}
	return found, nil
}

// addFile adds what each declaration of file, in directory, names.
func (found Usage) addFile(packages map[string]*parsedPackage, directory string, file *ast.File) {
	imported := map[string]string{}
	for _, each := range file.Imports {
		at, unquoteError := strconv.Unquote(each.Path.Value)
		from, ours := strings.CutPrefix(at, modulePath)
		if unquoteError != nil || !ours || packages[from] == nil {
			continue
		}
		name := path.Base(from)
		if each.Name != nil {
			name = each.Name.Name
		}
		imported[name] = from
	}
	for _, declaration := range file.Decls {
		names := declaredNames(declaration)
		add := func(used string) {
			if found.users[used] == nil {
				found.users[used] = map[string]bool{}
			}
			for _, name := range names {
				found.users[used][directory+"."+name] = true
			}
		}
		ast.Inspect(declaration, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.SelectorExpr:
				if from, isNamed := node.X.(*ast.Ident); isNamed && imported[from.Name] != "" {
					add(imported[from.Name] + "." + node.Sel.Name)
				}
				for _, from := range imported {
					for _, method := range packages[from].methods[node.Sel.Name] {
						add(from + "." + method)
					}
				}
			case *ast.Ident:
				if packages[directory].declared[node.Name] {
					add(directory + "." + node.Name)
				}
				for _, method := range packages[directory].methods[node.Name] {
					add(directory + "." + method)
				}
			}
			return true
		})
	}
}

// declaredNames are the names declaration declares, a method's as `Type.Method`.
func declaredNames(declaration ast.Decl) []string {
	switch declaration := declaration.(type) {
	case *ast.FuncDecl:
		if declaration.Recv == nil {
			return []string{declaration.Name.Name}
		}
		receiver := declaration.Recv.List[0].Type
		if pointer, isPointer := receiver.(*ast.StarExpr); isPointer {
			receiver = pointer.X
		}
		if indexed, isIndexed := receiver.(*ast.IndexExpr); isIndexed {
			receiver = indexed.X
		}
		if named, isNamed := receiver.(*ast.Ident); isNamed {
			return []string{named.Name + "." + declaration.Name.Name}
		}
	case *ast.GenDecl:
		var names []string
		for _, spec := range declaration.Specs {
			switch spec := spec.(type) {
			case *ast.ValueSpec:
				for _, name := range spec.Names {
					names = append(names, name.Name)
				}
			case *ast.TypeSpec:
				names = append(names, spec.Name.Name)
			}
		}
		return names
	}
	return nil
}

// rings are the declarations that lead to name, by how far: name itself, then those that name it, then those that name
// those, each in one ring alone.
func (found Usage) rings(name string) [][]string {
	seen := map[string]bool{name: true}
	rings := [][]string{{name}}
	for {
		var next []string
		for _, each := range rings[len(rings)-1] {
			for user := range found.users[each] {
				if !seen[user] {
					seen[user] = true
					next = append(next, user)
				}
			}
		}
		if len(next) == 0 {
			return rings
		}
		slices.Sort(next)
		rings = append(rings, next)
	}
}

// isProductTest says name, as a ring has it, is a product test, which builds ahead what its package's tests find.
func isProductTest(name string) bool {
	return strings.HasPrefix(name[strings.LastIndex(name, ".")+1:], productTestPrefix)
}

// runsWithEveryTest names the functions go runs for every test of their package, though no test names them.
var runsWithEveryTest = []string{"TestMain", "init"}

// ProductTests are the product tests that lead to name, as `<directory> <test>`, the settle's own spelling, sorted. A
// name that only a function go runs for every test leads to, a runtime's supplier TestMain hands over for one, is led
// to by each of that package's.
func (found Usage) ProductTests(name string) []string {
	var tests []string
	var withEvery []string
	for _, ring := range found.rings(name) {
		for _, each := range ring {
			dot := strings.LastIndex(each, ".")
			if isProductTest(each) {
				tests = append(tests, each[:dot]+" "+each[dot+1:])
			} else if slices.Contains(runsWithEveryTest, each[dot+1:]) {
				withEvery = append(withEvery, found.tests[each[:dot]]...)
			}
		}
	}
	if len(tests) == 0 {
		tests = withEvery
	}
	slices.Sort(tests)
	return slices.Compact(tests)
}
