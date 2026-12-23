package lower

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func TestPhantomRefusals(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, source, what, fix string }{
		{
			"prototype",
			"type Brand = string & { __proto__: void };",
			"a primitive brand member __proto__ that exists on the primitive",
			"use a member name the primitive does not have on its own properties or prototype chain",
		},
		{
			"length",
			"type Brand = string & { length: void };",
			"a primitive brand member length that exists on the primitive",
			"use a member name the primitive does not have on its own properties or prototype chain",
		},
		{
			"nonvoid",
			"type Brand = string & { __escapedIdentifier: number };",
			"a primitive brand member __escapedIdentifier whose type is not void",
			"make __escapedIdentifier undefined (or void) so the brand is phantom",
		},
		{
			"any Path",
			"type Path = string & { __pathBrand: any };",
			"a primitive brand member __pathBrand whose type is not void",
			"make __pathBrand undefined (or void) so the brand is phantom",
		},
		{
			"string index",
			"type Brand = string & { '0': void };",
			"a primitive brand member 0 that exists on the primitive",
			"use a member name the primitive does not have on its own properties or prototype chain",
		},
		{
			"well-known symbol",
			"type Brand = string & { [Symbol.iterator]: void };",
			"a primitive brand member keyed by a symbol",
			"key the brand member by a name the primitive does not have on its own properties or prototype chain",
		},
		{
			"unique symbol",
			"const k: unique symbol = Symbol('k');\ntype Brand = string & { [k]: void };",
			"a primitive brand member keyed by a symbol",
			"key the brand member by a name the primitive does not have on its own properties or prototype chain",
		},
		{
			"well-known symbol undefined",
			"type Brand = string & { [Symbol.iterator]: undefined };",
			"a primitive brand member keyed by a symbol",
			"key the brand member by a name the primitive does not have on its own properties or prototype chain",
		},
		{
			"number",
			"type Brand = string & { _b: number };",
			"a primitive brand member _b whose type is not void",
			"make _b undefined (or void) so the brand is phantom",
		},
		{
			"length undefined",
			"type Brand = string & { length: undefined };",
			"a primitive brand member length that exists on the primitive",
			"use a member name the primitive does not have on its own properties or prototype chain",
		},
		{
			"prototype method undefined",
			"type Brand = string & { toString: undefined };",
			"a primitive brand member toString that exists on the primitive",
			"use a member name the primitive does not have on its own properties or prototype chain",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, testCase.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) {
				test.Fatalf("got %v, want Refused", lowerSourceError)
			}
			if refused.What != testCase.what || refused.Fix != testCase.fix {
				test.Fatalf("got %v; want %s; %s", lowerSourceError, testCase.what, testCase.fix)
			}
		})
	}
	test.Run("fixture exact message", func(test *testing.T) {
		test.Parallel()
		source, readError := os.ReadFile(filepath.Join("testdata", "phantom_brands", "prototype-read.a"))
		if readError != nil {
			test.Fatal(readError)
		}
		_, lowerSourceError := lowerSource(test, string(source))
		want := "main.a:2:14: Adamic 0.1 refuses a primitive brand member __proto__ that exists on the primitive; use a member name the primitive does not have on its own properties or prototype chain"
		if lowerSourceError == nil || !strings.HasSuffix(lowerSourceError.Error(), want) {
			test.Fatalf("got %v, want %s", lowerSourceError, want)
		}
	})
}

func TestPhantomCastsAreErased(test *testing.T) {
	test.Parallel()
	plain := `type Escaped = string;
function into(value: string): Escaped { return value; }
function out(value: Escaped): string { return value; }
console.log(out(into('made' + 'now')));`
	// A required undefined member is as phantom on a primitive as a void one: it's never present.
	for _, brand := range []string{"{ __escapedIdentifier: void }", "{ _b: undefined }"} {
		test.Run(brand, func(test *testing.T) {
			test.Parallel()
			branded := `type Escaped = string & ` + brand + `;
function into(value: string): Escaped { return value as Escaped; }
function out(value: Escaped): string { return value as string; }
console.log(out(into('made' + 'now')));`
			got, lowerSourceError := lowerSource(test, branded)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			want, lowerSourceError := lowerSource(test, plain)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			// Checker function IDs are local to each load, and this fixture has no indirect calls.
			got.FunctionTypeTargets, want.FunctionTypeTargets = nil, nil
			got.SourceDirectory, want.SourceDirectory = "", ""
			got.WriteWheres, want.WriteWheres = nil, nil
			// Each source is lowered from its own temporary directory, so its file's path differs. A
			// boundary schema describes a parameter's or result's declared type, not a cast, and a brand
			// can't be described as boundary data (ir.FunctionBoundary: no Schema), where string can. The
			// bodies, which are what a cast could change, are compared whole.
			for index := range got.Functions {
				got.Functions[index].Position.File = want.Functions[index].Position.File
				got.Functions[index].Boundary, want.Functions[index].Boundary = ir.FunctionBoundary{},
					ir.FunctionBoundary{}
			}
			if !reflect.DeepEqual(got, want) {
				test.Fatalf("casts must leave identical IR:\ngot %#v\nwant %#v", got.Functions, want.Functions)
			}
			for _, function := range got.Functions {
				returned, ok := function.Body[0].(ir.Return)
				if !ok {
					test.Fatalf("unexpected body %v", function.Body)
				}
				if _, ok := returned.Value.(ir.Read); !ok {
					test.Fatalf("cast kept runtime operation %T", returned.Value)
				}
			}
		})
	}
}

func TestPhantomPrimitiveNames(test *testing.T) {
	test.Parallel()
	// Node owns the inventory. Test every observed name, including ones absent from Adamic's lib.
	script := `const results = []; for (const value of ['', 0, false]) { let at = Object(value), names = new Set(); while (at !== null) { for (const name of Object.getOwnPropertyNames(at)) names.add(name); at = Object.getPrototypeOf(at); } results.push([...names].sort()); } console.log(JSON.stringify(results));`
	output, combinedOutputError := exec.Command("node", "-e", script).CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("Node: %v: %s", combinedOutputError, output)
	}
	var inventory [][]string
	if decodeError := json.Unmarshal(output, &inventory); decodeError != nil {
		test.Fatal(decodeError)
	}
	flags := []checker.TypeFlags{checker.TypeFlagsString, checker.TypeFlagsNumber, checker.TypeFlagsBoolean}
	for index, names := range inventory {
		for _, name := range names {
			if !primitiveMember(flags[index], name) {
				test.Errorf("Node's primitive %d has %s, but brand rule accepts it", index, name)
			}
		}
	}
	for _, name := range []string{"0", "1", "9007199254740990"} {
		if !primitiveMember(checker.TypeFlagsString, name) {
			test.Errorf("string own index %s allowed", name)
		}
	}
	for _, name := range []string{"00", "-0", "1.0", "__escapedIdentifier"} {
		if primitiveMember(checker.TypeFlagsString, name) {
			test.Errorf("absent name %s refused", name)
		}
	}
	if primitiveMember(checker.TypeFlagsBoolean, "length") || primitiveMember(checker.TypeFlagsNumber, "slice") {
		test.Error("used another primitive's chain")
	}
}

func TestPhantomLiteralCastsStayRefused(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		`type Only = 'yes' & { brand: void }; const value = 'no' as Only;`,
		`type Numeric = number & { brand: void }; function into(value: string | number): Numeric { return value as Numeric; }`,
	} {
		// Stock tsc permits the first assertion but the phantom rule must retain the literal proof.
		_, lowerSourceError := lowerSource(test, source)
		var refused *Refused
		if !errors.As(lowerSourceError, &refused) {
			test.Fatalf("got %v, want a refused cast", lowerSourceError)
		}
	}
}

func TestPhantomRealPathRefusal(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile(filepath.Join("testdata", "phantom_brands", "nonvoid-path.a"))
	if readError != nil {
		test.Fatal(readError)
	}
	_, lowerSourceError := lowerSource(test, string(source))
	want := "main.a:3:20: Adamic 0.1 refuses a primitive brand member __pathBrand whose type is not void; make __pathBrand undefined (or void) so the brand is phantom"
	if lowerSourceError == nil || !strings.HasSuffix(lowerSourceError.Error(), want) {
		test.Fatalf("got %v, want %s", lowerSourceError, want)
	}
}

func TestPhantomOverloadOnlyBrandsKeepMainProof(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../tests/oracle/testdata/overload_ancestor_directory.a")
	if readError != nil {
		test.Fatal(readError)
	}
	if _, lowerSourceError := lowerSource(test, string(source)); lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	_, lowerSourceError := lowerSource(test, `type Path = string & { readonly pathBrand: true };
 function read(path: Path): string { return path; }`)
	if lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), "whose type is not void") {
		test.Fatalf("want non-phantom runtime brand refusal, got %v", lowerSourceError)
	}
}
