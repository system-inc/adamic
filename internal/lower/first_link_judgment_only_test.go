package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

// firstLinkBackends are the packages that make what a lowered program runs as, or read it to: the native emitter,
// the JavaScript backend, the flow passes and the worker. A Program field none of them names is read by lowering's
// own judging passes alone.
var firstLinkBackends = []string{"../native", "../javascript", "../flow", "../worker"}

// firstLinkKeptRoots are the program's tables that can hold a reference to a function, that no backend names, and
// that still count as a table, a root that keeps every helper it names live, each with why it isn't judgment-only.
var firstLinkKeptRoots = map[string]string{
	"ViewOrigins": "each view cast's origin value, read by lowering's cast proof and view passes (cast_proof.go, view_arrays.go) and by no backend; not ruled judgment-only (#wavembw wall 14 rules ViewArrayUses and ViewArrayCasts alone), so it stays a root, failing closed",
}

// firstLinkBackendNames is every name a selector in the backends' non-test files selects, a field's or a method's,
// on any receiver: a field of Program's is named by a backend when its name is among them. A name some other type
// shares counts too, so a judgment-only field is never taken for one no backend reads.
func firstLinkBackendNames(t *testing.T) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, directory := range firstLinkBackends {
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatal(err)
		}
		files := 0
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(directory, entry.Name()), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files++
			ast.Inspect(file, func(node ast.Node) bool {
				if selector, isSelector := node.(*ast.SelectorExpr); isSelector {
					names[selector.Sel.Name] = true
				}
				return true
			})
		}
		if files == 0 {
			t.Fatalf("%s holds no Go file to read", directory)
		}
	}
	return names
}

// firstLinkHoldsReferences is whether a value of type of, held in the field key names ("Program.Exports"), can hold a
// reference firstLinkFunctionReferences notes: an ir.Expression or any interface, or an integer in a field
// functionReferenceFields names, through slices, arrays, pointers, maps and structs' exported fields.
func firstLinkHoldsReferences(of reflect.Type, key string, seen map[reflect.Type]bool) bool {
	switch of.Kind() {
	case reflect.Interface:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return firstLinkHoldsReferences(of.Elem(), key, seen)
	case reflect.Map:
		return firstLinkHoldsReferences(of.Key(), key, seen) || firstLinkHoldsReferences(of.Elem(), key, seen)
	case reflect.Struct:
		if seen[of] {
			return false
		}
		seen[of] = true
		for index := 0; index < of.NumField(); index++ {
			if of.Field(index).IsExported() && firstLinkHoldsReferences(of.Field(index).Type, of.Name()+"."+of.Field(index).Name, seen) {
				return true
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		_, names := functionReferenceFields[key]
		return names
	}
	return false
}

// The judgment-only tables firstLinkHelperUses passes over are held to the rule, both ways (#wavembw wall 14,
// Compiler's ruling). Each listed one is a field of Program that internal/native, internal/javascript, internal/flow
// and internal/worker never name, so a field a backend starts to read fails here until it leaves the list and is a
// table, a root, again. And every field of Program those backends never name that can hold a reference to a function
// is listed, or kept a root in firstLinkKeptRoots with why, so a new judgment-only record never becomes, unasked, a
// root that keeps a dead helper live, nor a table a backend reads is passed over.
func TestFirstLinkJudgmentOnlyFieldsNoBackendReads(t *testing.T) {
	t.Parallel()
	named := firstLinkBackendNames(t)
	program := reflect.TypeFor[ir.Program]()
	for name := range firstLinkJudgmentOnlyFields {
		field, found := program.FieldByName(name)
		switch {
		case !found || !field.IsExported():
			t.Errorf("firstLinkJudgmentOnlyFields lists %s, which isn't an exported field of ir.Program", name)
		case named[name]:
			t.Errorf("firstLinkJudgmentOnlyFields lists %s, which a backend names: it's a table a backend reads, so a root, and leaves the list", name)
		}
		if _, kept := firstLinkKeptRoots[name]; kept {
			t.Errorf("%s is both judgment-only and kept a root", name)
		}
	}
	for name, why := range firstLinkKeptRoots {
		field, found := program.FieldByName(name)
		switch {
		case !found || !field.IsExported():
			t.Errorf("firstLinkKeptRoots lists %s, which isn't an exported field of ir.Program", name)
		case named[name]:
			t.Errorf("firstLinkKeptRoots lists %s, which a backend names, so it's a root without being listed", name)
		case !firstLinkHoldsReferences(field.Type, "Program."+name, map[reflect.Type]bool{}):
			t.Errorf("firstLinkKeptRoots lists %s, which can hold no reference to a function", name)
		case strings.TrimSpace(why) == "":
			t.Errorf("firstLinkKeptRoots lists %s without saying why", name)
		}
	}
	for index := 0; index < program.NumField(); index++ {
		field := program.Field(index)
		if !field.IsExported() || field.Name == "Main" || field.Name == "Functions" || named[field.Name] {
			continue
		}
		if !firstLinkHoldsReferences(field.Type, "Program."+field.Name, map[reflect.Type]bool{}) {
			continue
		}
		if _, kept := firstLinkKeptRoots[field.Name]; !kept && !firstLinkJudgmentOnlyFields[field.Name] {
			t.Errorf("Program.%s can hold a reference to a function and no backend names it: list it in firstLinkJudgmentOnlyFields if only a judging pass reads it, or keep it a root in firstLinkKeptRoots with why", field.Name)
		}
	}
}
