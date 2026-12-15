package oracle

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/wasitest"
)

// Every process of this binary takes its runtime archives from their products (go/compiler/native/runtime_products),
// go/tests/typescript/fixtures' oracle hook too, this binary run once per fixture in go/tests/typescript/fixtures'
// unit: that package declares the sanitized archives its hook links as its own products, which its unit fetches, rather
// than the hook compiling seven archives in every unit, 12 s before its first fixture could finish and most of its CPU
// (#43k99f8).
func init() {
	native_runtime.SupplyRuntimes(runtime_products.Supply)
}

// Every variant's archives, built ahead a third of the sets at a time (runtime_products.Build).
func TestProduct_NativeRuntimesSanitized0(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "sanitized", 0)
}
func TestProduct_NativeRuntimesSanitized1(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "sanitized", 1)
}
func TestProduct_NativeRuntimesSanitized2(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "sanitized", 2)
}
func TestProduct_NativeRuntimesRelease0(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "release", 0)
}
func TestProduct_NativeRuntimesRelease1(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "release", 1)
}
func TestProduct_NativeRuntimesRelease2(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "release", 2)
}
func TestProduct_NativeRuntimesCounted0(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "counted", 0)
}
func TestProduct_NativeRuntimesCounted1(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "counted", 1)
}
func TestProduct_NativeRuntimesCounted2(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "counted", 2)
}
func TestProduct_NativeRuntimesWasi0(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "wasm", 0)
}
func TestProduct_NativeRuntimesWasi1(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "wasm", 1)
}
func TestProduct_NativeRuntimesWasi2(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "wasm", 2)
}
func TestProduct_NativeRuntimesWasiRequest0(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "wasm-request", 0)
}
func TestProduct_NativeRuntimesWasiRequest1(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "wasm-request", 1)
}
func TestProduct_NativeRuntimesWasiRequest2(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "wasm-request", 2)
}

// Each set in the table is one some program needs: its witness turns on exactly its features, so a set no program
// needs any more fails here rather than staying to be built ahead for nothing. A program needing a set the table lacks
// fails its own build (runtime_products.Declared). Mutants: a set's witness turning on another set; a set removed from
// the table, which its programs' builds name.
func TestRuntimeSetsAreEachUsed(test *testing.T) {
	test.Parallel()
	seen := map[string]bool{}
	for _, set := range runtime_products.Sets {
		name := strings.Join(set.Features, "+")
		if seen[name] {
			test.Errorf("the set [%s] is in runtime_products.Sets twice", name)
		}
		seen[name] = true
		path, absolutePathError := filepath.Abs(filepath.Join(repository, set.Witness))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		program, loweredError := lowered(test, path)
		if loweredError != nil {
			test.Errorf("the witness of [%s], %s: %v", name, set.Witness, loweredError)
			continue
		}
		if got := native_runtime.Features(native.C(program)); !slices.Equal(got, set.Features) {
			test.Errorf(
				"the witness of [%s], %s, turns on %v: name a program that needs exactly the set, or drop the set",
				name,
				set.Witness,
				got,
			)
		}
	}
}

// An archive's product key holds every part of its runtime cache key, as every machine spells it: each moves the key
// alone (native's TestRuntimeKeyIncludesEveryInput moves the parts with each input), and the compiler and archiver are
// keyed by their reports. The features and options it was asked with are a test of their own (the next), since each
// request runs clang over the runtime to list the headers its compile reads, and the two in one test were 39.9 s alone
// (#8k8yzn0). Mutant: a part dropped from runtimeInputs.
func TestRuntimeProductKeyHoldsEveryPart(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(
		native_runtime.Options{},
		"ADAMIC_CLOSURE_CONVENTION",
	)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	key := build_cache.NameKey(root, runtime_products.Inputs(request))
	for index, part := range request.Portable {
		changed := request
		changed.Portable = slices.Clone(request.Portable)
		changed.Portable[index] += "!"
		if build_cache.NameKey(root, runtime_products.Inputs(changed)) == key {
			test.Errorf("changing the part %.60q kept the product key", part)
		}
	}
	// The parts the portable ones leave out are keyed by their tools' reports.
	inputs := runtime_products.Inputs(request)
	if !slices.Equal(inputs.Toolchain, []string{
		build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version"),
		build_cache.Tool(request.Archiver, "--version"),
	}) {
		test.Errorf("the product isn't keyed by the compiler's and archiver's reports: %q", inputs.Toolchain)
	}
	if len(request.Portable) != len(request.Parts)-3 {
		test.Errorf(
			"the portable parts are %d of the key's %d, want all but the compiler, its version and the archiver",
			len(request.Portable),
			len(request.Parts),
		)
	}
}

// An archive's product key holds the features and options it was asked with: each feature alone and each option apart
// from the release build's keys apart from the plain release archive and from every other, and a set's key is its
// features' flags, so these move every set's. Each request runs clang over the runtime to list the headers its compile
// reads, so the requests are asked at once and their keys compared once all are in, where one after another they were
// most of 39.9 s (#8k8yzn0). They're asked on goroutines inside the test, which holds its one slot of go test's
// -parallel throughout: as parallel subtests each waited for a slot behind every oracle test still waiting, and their
// group waited again to take its own back, 333 s of the test's 333 beside four other packages, where the requests
// themselves took under a second (#k39bv3t, J-gh6hptf). A wasm variant's request needs WASI_SYSROOT: without it the
// variant is left out and the log says so, and opted in to what it requires without it the test fails (#p3rd3vn).
// Mutant: a part dropped from runtimeInputs.
func TestRuntimeProductKeyHoldsEveryFeatureAndOption(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	asks := map[string]func() (native_runtime.RuntimeRequest, error){
		"the plain release archive": func() (native_runtime.RuntimeRequest, error) {
			return plain(native_runtime.Options{})
		},
	}
	for _, feature := range []string{
		"ADAMIC_CLOSURE_CONVENTION",
		"ADAMIC_CANONICAL_CLOSURES",
		"ADAMIC_CLOSURE_RECEIVERS",
		"ADAMIC_REGEXP_REPLACE_CALLBACK",
		"ADAMIC_NODE_HOST",
		"ADAMIC_CLOSURE_DISCARDS",
	} {
		asks["the feature "+feature] = func() (native_runtime.RuntimeRequest, error) {
			return plain(native_runtime.Options{}, feature)
		}
	}
	for _, option := range runtime_products.Variants {
		if option.Name == "release" {
			continue
		}
		if option.Requires != "" {
			if _, runs := wasitest.Sysroot(test, option.Requires, "the "+option.Name+" options' product key"); !runs {
				continue
			}
		}
		asks["the "+
			option.Name+
			" options"] = func() (native_runtime.RuntimeRequest, error) { return plain(option.Options) }
	}
	names := slices.Sorted(maps.Keys(asks))
	// Each request fills its own entry, so the goroutines share nothing until the wait below.
	keyed := make([]string, len(names))
	failures := make([]error, len(names))
	var group sync.WaitGroup
	for index, name := range names {
		group.Go(func() {
			request, askError := asks[name]()
			if askError != nil {
				failures[index] = askError
				return
			}
			keyed[index] = build_cache.NameKey(root, runtime_products.Inputs(request))
		})
	}
	group.Wait()
	for index, name := range names {
		if failures[index] != nil {
			test.Errorf("%s: %v", name, failures[index])
		}
	}
	if test.Failed() {
		return
	}
	for index, name := range names {
		for other := index + 1; other < len(names); other++ {
			if keyed[index] == keyed[other] {
				test.Errorf("%s and %s share a product key", name, names[other])
			}
		}
	}
}

// plain is the request for an archive with options and features (native_runtime.RuntimeRequestFor), or why it couldn't
// be made. It reports through its error, since the product key test asks it off the test's goroutine.
func plain(options native_runtime.Options, features ...string) (native_runtime.RuntimeRequest, error) {
	return native_runtime.RuntimeRequestFor(options, features...)
}

// One archive's product key is one key however the machine reached its compiler: a runner's $ADAMIC_TOOLS/bin/clang
// and Workshop's ~/.adamic-tools/bin/clang (a link to that directory, found on PATH) key the same, since the tree build
// keys on one and a runner reads on the other. Each spelling is a child process of its own, as each machine is.
// Mutant: runtimeInputs keyed by the raw parts, which name where clang was reached.
func TestARuntimeProductKeyIsTheSameThroughEitherLink(test *testing.T) {
	test.Parallel()
	const variable = "ADAMIC_TEST_RUNTIME_PRODUCT_KEY"
	if os.Getenv(variable) == "1" {
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		for _, features := range [][]string{nil, {"ADAMIC_CLOSURE_CONVENTION", "ADAMIC_REGEXP_REPLACE_CALLBACK"}} {
			request, plainError := plain(native_runtime.Options{Sanitize: true}, features...)
			if plainError != nil {
				test.Fatal(plainError)
			}
			if _, printError := fmt.Printf(
				"compiler %s\nkey %v %s\n",
				request.Compiler,
				features,
				build_cache.NameKey(root, runtime_products.Inputs(request)),
			); printError != nil {
				test.Fatal(printError)
			}
		}
		return
	}
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Fatal(pathError)
	}
	real, resolveSymlinksError := filepath.EvalSymlinks(compiler)
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	home, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	tools := filepath.Join(home, "adamic-tools")
	if createDirectoryError := os.MkdirAll(filepath.Join(tools, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	links := map[string]string{"clang": real}
	if archiver := filepath.Join(filepath.Dir(real), "llvm-ar"); fileExists(archiver) {
		links["llvm-ar"] = archiver
	}
	for name, target := range links {
		if symlinkError := os.Symlink(target, filepath.Join(tools, "bin", name)); symlinkError != nil {
			test.Fatal(symlinkError)
		}
	}
	if symlinkError := os.Symlink("adamic-tools", filepath.Join(home, ".adamic-tools")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	keys := func(environment ...string) (string, string) {
		test.Helper()
		command := exec.Command(os.Args[0], "-test.run=^TestARuntimeProductKeyIsTheSameThroughEitherLink$")
		command.Dir = "."
		for _, variable := range os.Environ() {
			if !strings.HasPrefix(variable, "ADAMIC_TOOLS=") && !strings.HasPrefix(variable, "PATH=") {
				command.Env = append(command.Env, variable)
			}
		}
		command.Env = append(command.Env, append(environment, variable+"=1")...)
		output, combinedOutputError := command.CombinedOutput()
		if combinedOutputError != nil {
			test.Fatalf("%v\n%s", combinedOutputError, output)
		}
		var compilers []string
		var keys []string
		for _, line := range strings.Split(string(output), "\n") {
			if reached, found := strings.CutPrefix(line, "compiler "); found {
				compilers = append(compilers, reached)
			}
			if strings.HasPrefix(line, "key ") {
				keys = append(keys, line)
			}
		}
		if len(keys) != 2 {
			test.Fatalf("the child gave %d keys, want 2:\n%s", len(keys), output)
		}
		return strings.Join(slices.Compact(compilers), " "), strings.Join(keys, "\n")
	}
	path := os.Getenv("PATH")
	runnerCompiler, runner := keys("ADAMIC_TOOLS="+tools, "PATH="+path)
	workshopCompiler, workshop := keys(
		"PATH=" + filepath.Join(home, ".adamic-tools/bin") + string(os.PathListSeparator) + path,
	)
	if runnerCompiler != filepath.Join(tools, "bin/clang") ||
		workshopCompiler != filepath.Join(home, ".adamic-tools/bin/clang") {
		test.Fatalf(
			"the children didn't reach clang through the two links: %s and %s",
			runnerCompiler,
			workshopCompiler,
		)
	}
	if runner != workshop {
		test.Fatalf("one archive through two links keyed\n%s\nand\n%s", runner, workshop)
	}
}

func fileExists(path string) bool {
	info, statError := os.Stat(path)
	return statError == nil && info.Mode().IsRegular()
}

func TestProduct_NativeRuntimesShipped0(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "shipped", 0)
}
func TestProduct_NativeRuntimesShipped1(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "shipped", 1)
}
func TestProduct_NativeRuntimesShipped2(test *testing.T) {
	test.Parallel()
	runtime_products.Build(test, "shipped", 2)
}
