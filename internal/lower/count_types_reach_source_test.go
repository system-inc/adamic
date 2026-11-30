package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// countTypeRowReadKeys are the fields a FunctionTypeTargets read may index by: a CallClosure's FunctionType, or a
// callback node's CallbackType, each the key of a call countTypeTargets' walk meets (count_types_reach.go, #wavembw).
var countTypeRowReadKeys = []string{"FunctionType", "CallbackType"}

// The whys of a use of FunctionTypeTargets that isn't indexed by a call's key.
const (
	countTypeRowWrites   = "countTypeTargets writes the rows"
	countTypeRowCompared = "a test-only comparison reads the rows it wrote, by every target"
	countTypeRowCacheKey = "the argument facts' cache is keyed by how many rows there are, which no row's absence can make read wrong"
	countTypeRowEvery    = "the argument facts read every row whole, as a set of peers, so a row no call reads makes no call's convention"
)

// countTypeRowUsesAllowed is each function in internal/ir, internal/native and internal/lower that uses
// FunctionTypeTargets other than by indexing it with a call's key, by directory, file and name, with how many uses
// and why.
var countTypeRowUsesAllowed = []struct {
	function string
	uses     int
	why      string
}{
	{"ir argument_slots.go argumentFactsOf", 1, countTypeRowCacheKey},
	{"ir argument_slots.go deriveArgumentFacts", 2, countTypeRowEvery},
	{"lower count_types_classes.go countTypeTargets", 1, countTypeRowWrites},
	{"lower count_types_classes.go countTypeRows", 3, countTypeRowWrites},
	{"lower count_types_classes.go countTypeTargetsCompared", 2, countTypeRowCompared},
	{"lower count_types_reach.go countTypeReachCompared", 1, countTypeRowCompared},
}

// A row is read only at a call keyed by its target, which countTypeTargets' walk meets, so a target the walk sees no
// call of can go without a row (count_types_reach.go's rule 1, #wavembw). So every use of FunctionTypeTargets in
// internal/ir, internal/native and internal/lower indexes it by a field named in countTypeRowReadKeys, or is allowed in
// countTypeRowUsesAllowed with why; and every CallClosure internal/ir or internal/native makes for itself, which no
// walk of the IR meets, takes its FunctionType from a callback node's CallbackType, or from a parameter every call of
// its function hands one (native's callbackCall), or sets none. A CallClosure lower makes is IR the walk meets, or a
// query that sets no FunctionType. Mutant: a reader indexing the rows by another key, or a native CallClosure keyed
// by another field, and this goes red.
func TestCountTypeRowsAreReadByACallsKey(t *testing.T) {
	t.Parallel()
	files := token.NewFileSet()
	counted := map[string]int{}
	var wrong []string
	// handed is each function of internal/ir and internal/native whose CallClosure takes its FunctionType from one of
	// its parameters, by name, with that parameter's index; calls is every call of a function by name there, with
	// where it lies.
	handed := map[string]int{}
	type located struct {
		call  *ast.CallExpr
		where string
	}
	calls := map[string][]located{}
	for _, directory := range []string{"ir", "native", "lower"} {
		entries, err := os.ReadDir(filepath.Join("..", directory))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			path := filepath.Join("..", directory, entry.Name())
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, declaration := range file.Decls {
				function, isFunction := declaration.(*ast.FuncDecl)
				if !isFunction || function.Body == nil {
					continue
				}
				key := directory + " " + entry.Name() + " " + function.Name.Name
				parameters := []string{}
				for _, field := range function.Type.Params.List {
					for _, name := range field.Names {
						parameters = append(parameters, name.Name)
					}
				}
				keyed := map[*ast.SelectorExpr]bool{}
				ast.Inspect(function.Body, func(node ast.Node) bool {
					index, isIndex := node.(*ast.IndexExpr)
					if !isIndex {
						return true
					}
					rows, isRows := index.X.(*ast.SelectorExpr)
					if !isRows || rows.Sel.Name != "FunctionTypeTargets" {
						return true
					}
					if field, isField := index.Index.(*ast.SelectorExpr); isField && slices.Contains(countTypeRowReadKeys, field.Sel.Name) {
						keyed[rows] = true
					}
					return true
				})
				ast.Inspect(function.Body, func(node ast.Node) bool {
					switch node := node.(type) {
					case *ast.SelectorExpr:
						if node.Sel.Name == "FunctionTypeTargets" && !keyed[node] {
							counted[key]++
						}
					case *ast.CallExpr:
						if directory == "lower" {
							return true
						}
						switch called := node.Fun.(type) {
						case *ast.Ident:
							calls[called.Name] = append(calls[called.Name], located{node, files.Position(node.Pos()).String()})
						case *ast.SelectorExpr:
							calls[called.Sel.Name] = append(calls[called.Sel.Name], located{node, files.Position(node.Pos()).String()})
						}
					case *ast.CompositeLit:
						if directory == "lower" || !countTypeRowsCallClosure(node.Type) {
							return true
						}
						for _, element := range node.Elts {
							field, isField := element.(*ast.KeyValueExpr)
							if !isField {
								continue
							}
							if name, isName := field.Key.(*ast.Ident); !isName || name.Name != "FunctionType" {
								continue
							}
							if value, isSelector := field.Value.(*ast.SelectorExpr); isSelector && value.Sel.Name == "CallbackType" {
								continue
							}
							if value, isIdent := field.Value.(*ast.Ident); isIdent && slices.Contains(parameters, value.Name) {
								handed[function.Name.Name] = slices.Index(parameters, value.Name)
								continue
							}
							wrong = append(wrong, files.Position(field.Pos()).String()+": "+key+" makes a CallClosure keyed by something other than a callback node's CallbackType")
						}
					}
					return true
				})
			}
		}
	}
	for name, parameter := range handed {
		if len(calls[name]) == 0 {
			wrong = append(wrong, name+" keys a CallClosure by its parameter, and nothing calls it, so this test reads nothing of what it's handed")
		}
		for _, call := range calls[name] {
			if parameter >= len(call.call.Args) {
				continue
			}
			if value, isSelector := call.call.Args[parameter].(*ast.SelectorExpr); !isSelector || value.Sel.Name != "CallbackType" {
				wrong = append(wrong, call.where+": a call of "+name+" hands the key of the CallClosure it makes something other than a callback node's CallbackType")
			}
		}
	}
	allowed := map[string]int{}
	for _, allowance := range countTypeRowUsesAllowed {
		if _, twice := allowed[allowance.function]; twice || allowance.why == "" {
			t.Errorf("%s is allowed twice, or with no why", allowance.function)
		}
		allowed[allowance.function] = allowance.uses
	}
	keys := maps.Clone(allowed)
	maps.Copy(keys, counted)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if counted[key] != allowed[key] {
			wrong = append(wrong, key+": "+strconv.Itoa(counted[key])+" uses of FunctionTypeTargets not indexed by a call's FunctionType or a callback node's CallbackType, allowed "+strconv.Itoa(allowed[key]))
		}
	}
	if len(wrong) > 0 {
		t.Errorf("a row read by a key countTypeTargets' walk doesn't meet may be a row rule 1 left out (count_types_reach.go); index it by the call's key, cover its call in countTypeCalls, or allow it with why:\n%s", strings.Join(wrong, "\n"))
	}
}

// countTypeRowsCallClosure is whether a composite literal's type names CallClosure, as ir.CallClosure or, in package
// ir, CallClosure.
func countTypeRowsCallClosure(kind ast.Expr) bool {
	switch kind := kind.(type) {
	case *ast.Ident:
		return kind.Name == "CallClosure"
	case *ast.SelectorExpr:
		return kind.Sel.Name == "CallClosure"
	}
	return false
}
