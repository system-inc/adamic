package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// A shared archive has one builder package. The owner names the product test
// go/command/adamic waits for in go/command/steward/policy/product-order.json before finding it.
// An empty owner means only go/command/adamic needs this key and builds it ahead, lean,
// through runtime_products.CommandArchive, so its key is runtime_products' import
// closure and never this package's test binary; its options are declared there,
// in runtime_products.CommandVariants.
type commandRuntimeSpec struct {
	name     string
	options  native_runtime.Options
	features []string
	owner    string
}

var commandRuntimes = []commandRuntimeSpec{
	{"debug", native_runtime.Options{Release: true, Debug: true}, nil, ""},
	{"shipped", native_runtime.Options{Release: true}, nil, "go/tests/oracle TestProduct_NativeRuntimesShipped0"},
	{"counted", native_runtime.Options{Count: true}, nil, "go/tests/oracle TestProduct_NativeRuntimesCounted0"},
	{"sanitized", native_runtime.Options{Sanitize: true}, nil, "go/tests/oracle TestProduct_NativeRuntimesSanitized0"},
	{"wasm", native_runtime.Options{Target: "wasm32-wasi"}, nil, "go/tests/oracle TestProduct_NativeRuntimesWasi0"},
	// commandRuntime drops Request, so this is the archive go/tests/oracle's wasm-request variant builds for the empty
	// set.
	{
		"wasm-counted",
		native_runtime.Options{Target: "wasm32-wasi", Count: true},
		nil,
		"go/tests/oracle TestProduct_NativeRuntimesWasiRequest0",
	},
}

func init() { native_runtime.SupplyRuntimes(commandRuntime) }

func commandRuntime(request native_runtime.RuntimeRequest) (string, error) {
	options := request.Options
	// Request selects the link `ABI` only. Flags and therefore the runtime key are
	// identical to an ordinary `WASI` build, whose existing archive we reuse.
	options.Request = false
	// A source directory affects only the program, never the runtime identity.
	options.DebugDirectory = ""
	// Release does not change these archives, so find their existing products.
	if options.Count || options.Sanitize || options.ThreadSanitize || options.Target == "wasm32-wasi" {
		options.Release = false
	}
	// A request's options name its triple, and a row's native options leave it empty for the build's own, so each row
	// is compared resolved.
	declared := slices.ContainsFunc(commandRuntimes, func(product commandRuntimeSpec) bool {
		resolved, resolveTargetError := native_runtime.ResolveTarget(product.options)
		return resolveTargetError == nil && resolved == options && slices.Equal(product.features, request.Features)
	})
	if !declared {
		return "", fmt.Errorf(
			"go/command/adamic: no runtime product declared for features %v with options %+v (commandRuntimes)",
			request.Features,
			request.Options,
		)
	}
	// Even an ordinary developer test must build products ahead. A cache miss must
	// never compile C inside a behavior test, including its driver subprocesses.
	return build_cache.BuiltAhead(commandRuntimeInputs(request), fmt.Errorf(
		"go/command/adamic: runtime product not built ahead for features %v with options %+v; run TestProduct_CommandRuntime tests first",
		request.Features,
		request.Options,
	))
}

// The shared package owns the identity, so readers and builders cannot drift apart.
func commandRuntimeInputs(request native_runtime.RuntimeRequest) build_cache.Inputs {
	return runtime_products.Inputs(request)
}

func commandRuntimeProduct(test *testing.T, name string) {
	test.Helper()
	for _, product := range commandRuntimes {
		if product.name != name {
			continue
		}
		if product.options.Target == "wasm32-wasi" && os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
			test.Skip("set ADAMIC_ORACLE_WASI=1")
		}
		if product.owner == "" {
			runtime_products.CommandArchive(test, product.options, product.features)
			return
		}
		request, runtimeRequestForError := native_runtime.RuntimeRequestFor(product.options, product.features...)
		if runtimeRequestForError != nil {
			test.Fatal(runtimeRequestForError)
		}
		jobserver, processError := compiler_job_server.Process()
		if processError != nil {
			test.Fatal(processError)
		}
		build_cache.BuiltElsewhere(
			test,
			"the "+product.name+" command runtime archive",
			commandRuntimeInputs(request),
			product.owner,
			func(directory string) error { return request.Build(directory, 4, jobserver) },
		)
		return
	}
	test.Fatalf("no command runtime product %s", name)
}

func TestProduct_CommandRuntimeShipped(test *testing.T) {
	test.Parallel()
	commandRuntimeProduct(test, "shipped")
}
func TestProduct_CommandRuntimeCounted(test *testing.T) {
	test.Parallel()
	commandRuntimeProduct(test, "counted")
}
func TestProduct_CommandRuntimeSanitized(test *testing.T) {
	test.Parallel()
	commandRuntimeProduct(test, "sanitized")
}
func TestProduct_CommandRuntimeWasi(test *testing.T) {
	test.Parallel()
	commandRuntimeProduct(test, "wasm")
}
func TestProduct_CommandRuntimeWasiCounted(test *testing.T) {
	test.Parallel()
	commandRuntimeProduct(test, "wasm-counted")
}

// Dropping any native key part must change the product identity. Mutant: omit
// Portable's first part when declaring the product.
func TestCommandRuntimeProductKeyHoldsEveryPart(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(native_runtime.Options{Sanitize: true})
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	key := build_cache.NameKey(root, commandRuntimeInputs(request))
	for index, part := range request.Portable {
		changed := request
		changed.Portable = slices.Clone(request.Portable)
		changed.Portable[index] += "!"
		if build_cache.NameKey(root, commandRuntimeInputs(changed)) == key {
			test.Errorf("native key part %.60q is missing from the product key", part)
		}
	}
}

func TestProduct_CommandRuntimeDebug(test *testing.T) {
	test.Parallel()
	debugDriverEnvironment(test)
	commandRuntimeProduct(test, "debug")
}
