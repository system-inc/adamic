package build_cache

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strings"
	"testing"
)

// askingNames are build_cache's functions that ask for a product of inputs their caller declares.
var askingNames = []string{
	"BuiltAhead", "BuiltElsewhere", "Get", "LeanGet", "LeanProduct", "LeanProductOf", "Product",
}

// wasiPlatform is WebAssembly's target as a recipe spells it.
const wasiPlatform = "wasm32-wasi"

// recipeFiles are the declarations of one directory's files that hold recipes, by name: its functions, and its
// variables and constants by the value each is given.
type recipeFiles struct {
	functions map[string]*ast.FuncDecl
	values    map[string]ast.Expr
	// imported is each file's packages, by the name it calls them, by its functions' and values' names.
	imported map[string]map[string]string
}

// forgetfulRecipes are the functions of one directory's files that ask for a product, reach a build for WebAssembly by
// the names they use, and never say its target in what they declare. What builds for it is found by how: the target by
// its name, the compiler's `--wasm`, the sysroot, or a helper of wasitest's or native_runtime's that needs one. What
// says it is wasiSaid's, and building are all that do build for it. Only the files recipes are in are followed, tests
// and those that ask build_cache, since the compiler's own code builds for whatever target it is handed.
//
// Two things it can't see: a build for WebAssembly inside another package's helper, and a recipe that spells
// `--target=wasm32-wasi` for the command it runs and not in what it declares.
func forgetfulRecipes(test *testing.T, files map[string]string) (forgetful []string, building []string) {
	test.Helper()
	held := recipeFilesOf(test, files)
	for _, name := range sortedNames(held.functions) {
		if !held.asks(name) || !held.buildsForWasi(name) {
			continue
		}
		building = append(building, name)
		// What a recipe is handed is its caller's to say, so a target it takes from there is said.
		handed := map[string]bool{}
		for _, parameter := range parametersOf(held.functions[name]) {
			handed[parameter] = true
		}
		if !held.wasiSaid(name, handed, map[string]bool{}) {
			forgetful = append(forgetful, name)
		}
	}
	return forgetful, building
}

// recipeFilesOf reads files, by name.
func recipeFilesOf(test *testing.T, files map[string]string) recipeFiles {
	test.Helper()
	held := recipeFiles{
		functions: map[string]*ast.FuncDecl{},
		values:    map[string]ast.Expr{},
		imported:  map[string]map[string]string{},
	}
	for _, name := range sortedNames(files) {
		file, parseError := parser.ParseFile(token.NewFileSet(), name, files[name], parser.SkipObjectResolution)
		if parseError != nil {
			test.Fatal(parseError)
		}
		imported := map[string]string{}
		asksHere := false
		for _, spec := range file.Imports {
			from, isText := spelled(spec.Path)
			if !isText {
				continue
			}
			named := path.Base(from)
			if spec.Name != nil {
				named = spec.Name.Name
			}
			imported[named] = path.Base(from)
			asksHere = asksHere || path.Base(from) == "build_cache"
		}
		if !strings.HasSuffix(name, "_test.go") && !asksHere {
			continue
		}
		for _, declaration := range file.Decls {
			switch declared := declaration.(type) {
			case *ast.FuncDecl:
				held.functions[declared.Name.Name] = declared
				held.imported[declared.Name.Name] = imported
			case *ast.GenDecl:
				for _, spec := range declared.Specs {
					values, isValues := spec.(*ast.ValueSpec)
					if !isValues || len(values.Values) != len(values.Names) {
						continue
					}
					for index, named := range values.Names {
						held.values[named.Name] = values.Values[index]
						held.imported[named.Name] = imported
					}
				}
			}
		}
	}
	return held
}

// node is what name declares, nil when it declares nothing here.
func (held recipeFiles) node(name string) ast.Node {
	if function := held.functions[name]; function != nil {
		return function
	}
	if value := held.values[name]; value != nil {
		return value
	}
	return nil
}

// asks says the function name asks build_cache for a product itself.
func (held recipeFiles) asks(name string) bool {
	return holdsNode(held.functions[name], func(node ast.Node) bool {
		from, called := selected(node)
		return held.imported[name][from] == "build_cache" && slices.Contains(askingNames, called)
	})
}

// buildsForWasi says name, or a name it uses here, however far, builds for WebAssembly.
func (held recipeFiles) buildsForWasi(name string) bool {
	return held.reaches(name, func(at string, node ast.Node) bool {
		if literal, isLiteral := node.(ast.Expr); isLiteral {
			if text, isText := spelled(literal); isText {
				return strings.Contains(text, wasiPlatform) || text == "--wasm" || text == wasiSysroot
			}
		}
		from, called := selected(node)
		return held.imported[at][from] == "wasitest" || called == "WasiClang"
	})
}

// reaches says is holds of a node in what name declares or in what a name used there declares, however far.
func (held recipeFiles) reaches(name string, is func(at string, node ast.Node) bool) bool {
	reached := map[string]bool{name: true}
	for waiting := []string{name}; len(waiting) > 0; waiting = waiting[1:] {
		at := waiting[0]
		if holdsNode(held.node(at), func(node ast.Node) bool {
			if used, isName := node.(*ast.Ident); isName && held.node(used.Name) != nil && !reached[used.Name] {
				reached[used.Name] = true
				waiting = append(waiting, used.Name)
			}
			return is(at, node)
		}) {
			return true
		}
	}
	return false
}

// wasiSaid says the function name says WebAssembly's target in a flag or a report, handed being those of its parameters
// that may hold it: `--target=wasm32-wasi` whole, or `--target=` before a value that may be it, a runtime request made
// with one, whose Portable flags hold it, or one handed to runtime_products, whose Inputs hold those. A helper here is
// followed with what it's handed, so one handed this machine's options says this machine's target. asked are the calls
// followed already.
//
// Mutates: asked gains each call it follows.
func (held recipeFiles) wasiSaid(name string, handed map[string]bool, asked map[string]bool) bool {
	call := fmt.Sprint(name, sortedNames(handed))
	if asked[call] {
		return false
	}
	asked[call] = true
	may := func(expression ast.Expr) bool { return held.mayBeWasi(name, expression, handed, map[string]bool{}) }
	return holdsNode(held.functions[name], func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.BasicLit:
			text, isText := spelled(node)
			return isText && strings.Contains(text, wasiTarget)
		case *ast.BinaryExpr:
			text, isText := spelled(node.X)
			return isText && text == "--target=" && may(node.Y)
		case *ast.CallExpr:
			from, called := selected(node.Fun)
			if called == "RuntimeRequestFor" || held.imported[name][from] == "runtime_products" {
				return slices.ContainsFunc(node.Args, may)
			}
			helper, isName := node.Fun.(*ast.Ident)
			if !isName || held.functions[helper.Name] == nil {
				return false
			}
			parameters, given := parametersOf(held.functions[helper.Name]), map[string]bool{}
			for index, argument := range node.Args {
				if len(parameters) > 0 && may(argument) {
					given[parameters[min(index, len(parameters)-1)]] = true
				}
			}
			return held.wasiSaid(helper.Name, given, asked)
		case *ast.Ident:
			// A helper handed on by name is called with what this can't say.
			return held.functions[node.Name] != nil && node.Name != name &&
				held.wasiSaid(node.Name, map[string]bool{}, asked)
		}
		return false
	})
}

// mayBeWasi says expression, in the function name, may hold WebAssembly's target: it spells it, or a name in it does, a
// parameter of handed, a local by anything it's given or ranged over, or a value or a function declared here. seen are
// the names asked already.
//
// Mutates: seen gains each name it asks.
func (held recipeFiles) mayBeWasi(
	name string,
	expression ast.Expr,
	handed map[string]bool,
	seen map[string]bool,
) bool {
	return holdsNode(expression, func(node ast.Node) bool {
		if literal, isLiteral := node.(*ast.BasicLit); isLiteral {
			text, isText := spelled(literal)
			return isText && strings.Contains(text, wasiPlatform)
		}
		used, isName := node.(*ast.Ident)
		if !isName || seen[used.Name] {
			return false
		}
		if handed[used.Name] {
			return true
		}
		seen[used.Name] = true
		if slices.Contains(parametersOf(held.functions[name]), used.Name) {
			return false
		}
		for _, given := range givenTo(held.functions[name], used.Name) {
			if held.mayBeWasi(name, given, handed, seen) {
				return true
			}
		}
		return held.node(used.Name) != nil && used.Name != name &&
			held.reaches(used.Name, func(_ string, node ast.Node) bool {
				literal, isLiteral := node.(*ast.BasicLit)
				if !isLiteral {
					return false
				}
				text, isText := spelled(literal)
				return isText && text == wasiPlatform
			})
	})
}

// givenTo are what function gives its local named name: what is assigned to it or to a field of it, what it's declared
// as, and what it ranges over.
func givenTo(function *ast.FuncDecl, name string) []ast.Expr {
	var given []ast.Expr
	isIt := func(expression ast.Expr) bool {
		root := expression
		for {
			selector, isSelector := root.(*ast.SelectorExpr)
			if !isSelector {
				break
			}
			root = selector.X
		}
		named, isName := root.(*ast.Ident)
		return isName && named.Name == name
	}
	ast.Inspect(function, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			for index, left := range node.Lhs {
				if isIt(left) {
					given = append(given, node.Rhs[min(index, len(node.Rhs)-1)])
				}
			}
		case *ast.ValueSpec:
			for index, named := range node.Names {
				if named.Name == name && len(node.Values) > 0 {
					given = append(given, node.Values[min(index, len(node.Values)-1)])
				}
			}
		case *ast.RangeStmt:
			if node.Key != nil && isIt(node.Key) || node.Value != nil && isIt(node.Value) {
				given = append(given, node.X)
			}
		}
		return true
	})
	return given
}

// parametersOf are function's parameters' names, in order.
func parametersOf(function *ast.FuncDecl) []string {
	var names []string
	for _, field := range function.Type.Params.List {
		for _, name := range field.Names {
			names = append(names, name.Name)
		}
	}
	return names
}

// selected is a selector on a name, `from.called`, or "" twice for any other node.
func selected(node ast.Node) (from string, called string) {
	selector, isSelector := node.(*ast.SelectorExpr)
	if !isSelector {
		return "", ""
	}
	named, isName := selector.X.(*ast.Ident)
	if !isName {
		return "", selector.Sel.Name
	}
	return named.Name, selector.Sel.Name
}

// holdsNode says is holds of a node of tree.
func holdsNode(tree ast.Node, is func(node ast.Node) bool) bool {
	isFound := false
	ast.Inspect(tree, func(node ast.Node) bool {
		isFound = isFound || node != nil && is(node)
		return !isFound
	})
	return isFound
}
