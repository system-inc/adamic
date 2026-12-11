package oracle

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"reflect"
	"testing"
)

func TestCheckedViewObjects(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, stdout, diagnostic string }{
		{"objects-good", "true:okok\ntrue\n", ""},
		{"objects-untagged-good", "true:okok\ntrue:1\n", ""},
		{
			"objects-untagged-wrong",
			"",
			"field read failed: view.child.ready is not a boolean; expected boolean, found number",
		},
		{
			"objects-wrong-nested",
			"",
			"field read failed: view.child.ready is not a boolean; expected boolean, found number",
		},
		{
			"objects-missing-nested",
			"",
			"field read failed: view.child.ready is not initialized; expected boolean, found missing",
		},
		{
			"objects-uninitialized-nested",
			"",
			"field read failed: view.child.ready is not initialized; expected boolean, found uninitialized",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, path := interfaceFixture(test, "lane1/"+probe.name)
			want := run{stdout: []byte(probe.stdout)}
			if probe.diagnostic == "" {
				if difference := disagreement(want, onNode(test, path)); difference != "" {
					test.Fatal("Node: " + difference)
				}
			} else {
				want.exitCode = 70
				want.stderr = []byte("adamic: panic: " + probe.diagnostic + "\n")
			}
			actual, _ := nativelyUncached(test, program)
			for _, got := range []run{actual, releasedUncached(test, program), onJavaScriptBackend(test, program)} {
				if difference := disagreement(want, got); difference != "" {
					test.Fatalf("%s; got %#v", difference, got)
				}
			}
			if probe.name == "objects-wrong-nested" {
				// The root object check stays. Only the nested read loses its view marker.
				// Numeric zero read as false is valid release C, so a sanitizer is not the catch.
				dropNestedView(program)
				for _, got := range []run{releasedUncached(test, program), onJavaScriptBackend(test, program)} {
					if disagreement(want, got) == "" {
						test.Fatal("skip-transitive-view mutant escaped independent assertion")
					}
				}
				test.Log("skip transitive view caught by pinned exit/message with valid C")
			}
		})
	}
}

// dropNestedView plants the skip-transitive-view mutant: the nested ready read loses its view marker.
//
// Mutates: program the caller's lowered program, which the caller runs again with the mutant planted in it.
func dropNestedView(program *ir.Program) {
	var rewrite func(reflect.Value) reflect.Value
	rewrite = func(value reflect.Value) reflect.Value {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return value
			}
			result := reflect.New(value.Type()).Elem()
			result.Set(rewrite(value.Elem()))
			return result
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(rewrite(value.Field(index)))
			}
			if property, ok := result.Interface().(ir.Property); ok && property.Name == "ready" {
				property.View = ""
				result.Set(reflect.ValueOf(property))
			}
			return result
		case reflect.Slice:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(rewrite(value.Index(index)))
			}
			return result
		default:
			return value
		}
	}
	rewrittenMain := rewrite(reflect.ValueOf(program.Main)).Interface()
	mainStatements, isStatements := rewrittenMain.([]ir.Statement)
	if !isStatements {
		// Invariant: rewrite builds each value as the type it was given, and Main is a []ir.Statement.
		panic(fmt.Sprintf("the rewritten main is a %T", rewrittenMain))
	}
	program.Main = mainStatements
	for index := range program.Functions {
		rewrittenBody := rewrite(reflect.ValueOf(program.Functions[index].Body)).Interface()
		body, isBody := rewrittenBody.([]ir.Statement)
		if !isBody {
			// Invariant: rewrite builds each value as the type it was given, and a Body is a []ir.Statement.
			panic(fmt.Sprintf("function %d's rewritten body is a %T", index, rewrittenBody))
		}
		program.Functions[index].Body = body
	}
}
