package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/adamic/tree_walk"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/wasitest"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// There is one builder package per native-runtime name key this package reads.
// Oracle's count products call Supply through identity(), so they belong to the
// same owner package as NativeRuntimes. The packages that build runtime_products'
// archives are tree_walk.RuntimeBuilders, which tree_walk's own test holds to the
// source tree, so this package's key never reads every Go file (#hbq28nr).
// A wasm product's key needs WASI_SYSROOT: without it the product is left out
// and the log says so, and opted in (ADAMIC_ORACLE_WASI=1) without it the test
// fails (#p3rd3vn). Mutant: clear sanitized's owner, making
// commandRuntimeProduct build the already-owned sanitized key a second time.
func TestCommandRuntimeArchivesHaveOneBuilder(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, product := range commandRuntimes {
		if product.options.Target == "wasm32-wasi" {
			if _, runs := wasitest.Sysroot(
				test,
				"ADAMIC_ORACLE_WASI",
				"the "+product.name+" product's builder",
			); !runs {
				continue
			}
		}
		request, runtimeRequestForError := native_runtime.RuntimeRequestFor(product.options, product.features...)
		if runtimeRequestForError != nil {
			test.Fatal(runtimeRequestForError)
		}
		key := build_cache.NameKey(root, commandRuntimeInputs(request))
		var builders []string
		if productsBuildKey(test, root, key, product.features) {
			builders = append(builders, tree_walk.RuntimeBuilders...)
		}
		if product.owner == "" {
			builders = append(builders, "go/command/adamic")
		}
		if len(builders) != 1 {
			test.Errorf(
				"%s native-runtime name key %s has %d builder packages %v, want exactly one",
				product.name,
				key,
				len(builders),
				builders,
			)
			continue
		}
		if product.owner != "" && strings.Fields(product.owner)[0] != builders[0] {
			test.Errorf("%s finds %s, but its builder is %s", product.name, product.owner, builders[0])
		}
		test.Logf("%s native-runtime name key %s builder %s", product.name, key, builders[0])
	}
}

// productsBuildKey says whether runtime_products builds the archive with this name key ahead, under any variant of
// the feature set. It compares keys, not options: commandRuntime drops Request, so the wasm-request variant over
// the empty set builds the key of go/command/adamic's wasm-counted row although their options differ, and comparing
// options let both packages build it (#eh4ym89). A wasm variant is compared only where WASI_SYSROOT is set, as the
// caller's products are (wasitest.Sysroot). Mutant: clear wasm-counted's owner, and this finds two builders.
func productsBuildKey(test *testing.T, root, key string, features []string) bool {
	test.Helper()
	if !slices.ContainsFunc(
		runtime_products.Sets,
		func(set runtime_products.Set) bool { return slices.Equal(set.Features, features) },
	) {
		return false
	}
	for _, variant := range runtime_products.Variants {
		if variant.Options.Target == "wasm32-wasi" {
			if _, runs := wasitest.Sysroot(
				test,
				variant.Requires,
				"the runtime_products "+variant.Name+" variant's key",
			); !runs {
				continue
			}
		}
		request, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options, features...)
		if runtimeRequestForError != nil {
			test.Fatal(runtimeRequestForError)
		}
		if build_cache.NameKey(root, runtime_products.Inputs(request)) == key {
			return true
		}
	}
	return false
}

// A shared product must already exist when its finder starts. Mutant: remove the
// sanitized finder's wait; BuiltElsewhere's missing-owner failure is also exercised
// under the real tracer, with an empty cache, in the unit's review evidence.
func TestCommandRuntimeProductsWaitForOwners(test *testing.T) {
	test.Parallel()
	// Reads: go/command/steward/policy/product-order.json
	contents, readError := os.ReadFile("../steward/policy/product-order.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var order struct {
		Waits map[string][]string `json:"waits"`
	}
	if decodeError := json.Unmarshal(contents, &order); decodeError != nil {
		test.Fatal(decodeError)
	}
	tests := map[string]string{}
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "runtimes_test.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || !strings.HasPrefix(function.Name.Name, "TestProduct_") {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			name, ok := call.Fun.(*ast.Ident)
			if !ok || name.Name != "commandRuntimeProduct" || len(call.Args) != 2 {
				return true
			}
			argument, ok := call.Args[1].(*ast.BasicLit)
			if !ok {
				test.Fatal("runtime product name must be a literal")
			}
			product, unquoteError := strconv.Unquote(argument.Value)
			if unquoteError != nil {
				test.Fatal(unquoteError)
			}
			tests[product] = "go/command/adamic " + function.Name.Name
			return true
		})
	}
	for _, product := range commandRuntimes {
		productTest, exists := tests[product.name]
		if !exists {
			test.Errorf("no product test for %s", product.name)
			continue
		}
		if product.owner != "" && !slices.Contains(order.Waits[productTest], product.owner) {
			test.Errorf("%s must wait for %s in product-order.json", productTest, product.owner)
		}
	}
}

// Exercise the product itself with the tree builder's trace protocol and no owner
// product. It must fail by name, before compiling an archive. Mutant: replace
// BuiltElsewhere with Product, adding a second builder of Loom's a33c0b598f8a key.
func TestSharedCommandRuntimeCannotBuildItsOwnersArchive(test *testing.T) {
	test.Parallel()
	command := exec.CommandContext(
		test.Context(),
		os.Args[0],
		append(
			[]string{"-test.run=^TestProduct_CommandRuntimeSanitized$", "-test.v"},
			test_deadline.ChildTimeout(test)...,
		)...,
	)
	command.Env = append(
		os.Environ(),
		"ADAMIC_BUILD_CACHE_DIR="+test.TempDir(),
		"ADAMIC_BUILD_TRACE="+test.TempDir(),
		"ADAMIC_BUILD_CACHE=",
		"ADAMIC_BUILD_STORE=off",
	)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	output := append(stdout, stderr...)
	if captureError == nil ||
		!strings.Contains(string(output), "go/tests/oracle TestProduct_NativeRuntimesSanitized0's to build") ||
		!strings.Contains(string(output), "is this test in the tree's product order after it?") {
		test.Fatalf(
			"a shared runtime product must fail for its missing owner, never build: %v\n%s",
			captureError,
			output,
		)
	}
}
