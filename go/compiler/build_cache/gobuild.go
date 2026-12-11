package build_cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/go_plan"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// GoBuild is the product of 'go build <arguments> -o <output> <pkg>' run at the repository root with environment
// added: the stage 0 compiler, the checker archive, an oracle binary. It returns the built file's path. Its key is
// every file of every package in this repository the build compiles (from go list -deps under the same arguments
// and environment), each module's go.mod and go.sum (which pin every module outside it), the arguments, the build
// environment as go itself resolves it, and the Go and C toolchains. An -overlay build is keyed too when every file
// its overlay reads is inside the repository (@system_adamic, Oct 9 04:57Z): the key adds the overlay's map and each
// replacement file's content, and leaves out the overlay file's own path, which is a temporary name. One that reads a
// file outside the repository is refused: such a build stays the caller's own.
func GoBuild(test testing.TB, output, packagePath string, arguments []string, environment ...string) string {
	test.Helper()
	return goProduct(
		test,
		goRequest{
			verb:        "build",
			output:      output,
			packagePath: packagePath,
			arguments:   arguments,
			environment: environment,
		},
	)
}

// GoTest is GoBuild for a test binary: the product of 'go test -c <arguments> -o <output> <pkg>' run in module, a
// directory of the repository with a go.mod of its own (libraries/cohere,
// libraries/cohere/libraries/typescript_go/tsc), or the root when empty. It is how a port's test builds its Go oracle:
// a package of the module with a harness laid over it by -overlay, then run.
// Its key is GoBuild's, with the test files go list -test names, and the module's own go.mod, go.sum and go.work. An
// overlay file that adds a path the module doesn't have (a harness, a synthesized main) is keyed through the overlay,
// never as a file on disk.
func GoTest(test testing.TB, module, output, packagePath string, arguments []string, environment ...string) string {
	test.Helper()
	return goProduct(test, goRequest{
		verb:        "test -c",
		module:      module,
		output:      output,
		packagePath: packagePath,
		arguments:   arguments,
		environment: environment,
	})
}

// GoBuildIn is GoBuild run in module, a directory of the repository with a go.mod of its own (libraries/cohere): how a
// port builds a Go oracle from a main its overlay synthesizes. packagePath may name several files, separated by spaces,
// as go build takes them.
func GoBuildIn(test testing.TB, module, output, packagePath string, arguments []string, environment ...string) string {
	test.Helper()
	return goProduct(test, goRequest{
		verb:        "build",
		module:      module,
		output:      output,
		packagePath: packagePath,
		arguments:   arguments,
		environment: environment,
	})
}

// GoTestMutated is GoTest with mutations planted. Each mutated copy is written inside the product while it builds and
// laid over the original by an overlay of its own, so the product names no machine. The key is GoTest's with each
// mutation's file, before and after: a changed after-string is another product.
func GoTestMutated(
	test testing.TB,
	module, output, packagePath string,
	arguments []string,
	mutations []Mutation,
	environment ...string,
) string {
	test.Helper()
	return goProduct(test, goRequest{
		verb:        "test -c",
		module:      module,
		output:      output,
		packagePath: packagePath,
		arguments:   arguments,
		mutations:   mutations,
		environment: environment,
	})
}

// GoBuildInMutated is GoBuildIn with mutations planted, as GoTestMutated plants them.
func GoBuildInMutated(
	test testing.TB,
	module, output, packagePath string,
	arguments []string,
	mutations []Mutation,
	environment ...string,
) string {
	test.Helper()
	return goProduct(test, goRequest{
		verb:        "build",
		module:      module,
		output:      output,
		packagePath: packagePath,
		arguments:   arguments,
		mutations:   mutations,
		environment: environment,
	})
}

// GoBuildInInputs is GoBuildInMutated's key (GoBuildIn's when mutations is nil), computed without building: for a
// product that records or runs the binary, which can be keyed by the binary's key rather than its bytes. The arguments
// are made reproducible as the product's own are, so the key is the product's.
func GoBuildInInputs(
	module, output, packagePath string,
	arguments []string,
	mutations []Mutation,
	environment ...string,
) (Inputs, error) {
	return goRequest{
		verb:        "build",
		module:      module,
		output:      output,
		packagePath: packagePath,
		arguments:   reproducible(arguments),
		mutations:   mutations,
		environment: environment,
	}.inputs()
}

// Adamic is the stage 0 compiler, ./go/command/adamic, as one product every test that runs adamic shares.
func Adamic(test testing.TB) string {
	test.Helper()
	return GoBuild(test, "adamic", "./go/command/adamic", nil)
}

// errorBuiltElsewhere is BuiltElsewhere's build: the one product test that builds the product is its owner.
var errorBuiltElsewhere = errors.New("built by another package's product test")

// AdamicOwner is the one product test that builds Adamic under the trace: every other package's product test that
// reads it waits for it in the tree's product order (go/command/steward/policy/product-order.json), which Loom's
// build-tree reads, so it has finished before they start.
const AdamicOwner = "go/compiler/native TestProduct_WasiCompiler"

// AdamicBuiltElsewhere is Adamic for a product test whose package reads the stage 0 compiler that AdamicOwner, another
// package's product test, builds (BuiltElsewhere), and outside a trace Adamic. Four product tests each building Adamic
// in their own process settled it under four keys, and a unit of one package missed the key another's set gave it
// (chg_35f264p7's void on tree 29b74b3d, Oct 14: go/internal/fuzz, go/command/adamic_test262 and go/tests/oracle
// against go/compiler/native's).
func AdamicBuiltElsewhere(test testing.TB) string {
	test.Helper()
	if traceDirectory() == "" {
		return Adamic(test)
	}
	request := goRequest{verb: "build", output: "adamic", packagePath: "./go/command/adamic"}
	request.arguments = reproducible(request.arguments)
	inputs, inputsError := request.inputs()
	if inputsError != nil {
		test.Fatalf("go build ./go/command/adamic: %v", inputsError)
	}
	return filepath.Join(BuiltElsewhere(
		test,
		"the stage 0 compiler",
		inputs,
		AdamicOwner,
		func(string) error { return errorBuiltElsewhere },
	), request.output)
}

// BuiltElsewhere is a product, what, that another package's product test, owner, builds and settles, for a product
// test whose package reads it: found by its name key and never built here, so the tree holds one settlement under one
// key, and its unit fetches that one. Two packages' product tests that each build one name key settle it twice, and the
// tree's read sets keep only the newest, so the other package's units value to a key only the first ships: oracle's
// and go/tests/typescript/fixtures' runtime archives voided 3 of oracle's 11 units on tree b89a9632 (#43k99f8). The
// tree's product order starts this test only once owner has finished, so under the trace it looks once, and a product
// that isn't there fails it at once, naming the owner: never a wait. Outside a trace (a developer's run, the tree's
// untraced fallback) it is Product, with build, since nothing else will build it.
func BuiltElsewhere(
	test testing.TB,
	what string,
	inputs Inputs,
	owner string,
	build func(directory string) error,
) string {
	test.Helper()
	if traceDirectory() == "" {
		return Product(test, inputs, build)
	}
	directory, getError := Get(inputs, func(string) error { return errorBuiltElsewhere })
	if errors.Is(getError, errorBuiltElsewhere) {
		getError = missedBecause(inputs, getError)
	}
	if getError != nil {
		test.Fatalf(
			"%s is %s's to build, and it isn't here: is this test in the tree's product order after it? %v",
			what,
			owner,
			getError,
		)
	}
	return directory
}

// GoExports is the product of 'go list -export -deps -test -json <packages>' at the repository root, for a test that
// type-checks against the compiler's export data (go/importer) without running go: listing.json holds one
// ListedPackage per package go list reported, in its order, each Export a file the product holds and each
// Directory relative to the repository. Its key is GoTest's for the same packages: every file they compile, their
// tests included.
func GoExports(test testing.TB, packages ...string) string {
	test.Helper()
	request := goRequest{verb: "list -export", output: "listing.json", packagePath: strings.Join(packages, " ")}
	// -buildvcs=false: a test main is package main, and go stamps the commit into every one it compiles, so without it
	// the export data of each test main differs at every commit under the same key (landable-8: go/compiler/ir's
	// product).
	request.arguments = []string{"-trimpath", "-buildvcs=false"}
	inputs, inputsError := request.inputs()
	if inputsError != nil {
		test.Fatalf("go list -export %s: %v", request.packagePath, inputsError)
	}
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatalf("go list -export %s: %v", request.packagePath, repositoryRootError)
	}
	return Product(
		test,
		inputs,
		func(directory string) error { return goExports(root, packages, request.output, directory, false) },
	)
}

// GoDirectExports is GoExports holding only what go/importer opens to type-check packages and their tests: the export
// data of packages themselves (each test variant and external test package too) and of every package they import
// directly, never the rest of -deps (#mtvmz1w). Export data carries what it references, so a type reached only through
// a direct import's signature resolves from that import's file alone. For go/compiler/ir's call-target guard that
// leaves out 1.3 GB of the TypeScript port's tsc packages, which a direct import's signature only reaches. Its key is
// GoExports' files, every file the packages compile, tests included, under a verb of its own, so its product never
// shares a key with GoExports' whole one.
func GoDirectExports(test testing.TB, packages ...string) string {
	test.Helper()
	request := goRequest{verb: "list -export direct", output: "listing.json", packagePath: strings.Join(packages, " ")}
	request.arguments = []string{"-trimpath", "-buildvcs=false"}
	inputs, inputsError := request.inputs()
	if inputsError != nil {
		test.Fatalf("go list -export %s: %v", request.packagePath, inputsError)
	}
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatalf("go list -export %s: %v", request.packagePath, repositoryRootError)
	}
	return Product(
		test,
		inputs,
		func(directory string) error { return goExports(root, packages, request.output, directory, true) },
	)
}

func goProduct(test testing.TB, request goRequest) string {
	test.Helper()
	request.arguments = reproducible(request.arguments)
	inputs, inputsError := request.inputs()
	if inputsError != nil {
		test.Fatalf("go %s %s: %v", request.verb, request.packagePath, inputsError)
	}
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatalf("go %s %s: %v", request.verb, request.packagePath, repositoryRootError)
	}
	// Lean: go builds from the files its key names, in a process of its own, by a plan made before the window opens.
	// leanBuildOf, never a lean build made here, so Loom's switch reaches it: a go build settled lean under
	// ADAMIC_BUILD_LEAN=off is a set no lookup matches, and every test reading it, its own included, refuses it (tree
	// 62e5604f, Oct 17: go/compiler/native's Adamic settled lean under the switch, and 64 product tests fell back).
	directory := product(test, inputs, request.plan(root, inputs).Run, leanBuildOf(buildcachePackage))
	return filepath.Join(directory, request.output)
}

// planParts are what go_plan.New takes, as planned makes them.
type planParts struct {
	command go_plan.Command
	replace map[string]string
	headers []go_plan.Header
	mutated []go_plan.Mutation
}

// outsideHeaders begins the flag a key carries for each package that reads a header through `#cgo CFLAGS: -I` outside
// its own directory, followed by an outsideHeaderPackage as JSON. Go's build cache keys a package by its own
// directory's files, so after such a header changes, go build alone links the object compiled from the old one
// (measured Oct 9 by TestProductIdentityAfterAHeaderOutsideThePackageChanges): the key moved, the product didn't.
// GoBuild built such a product with -a, which compiled the standard library again too, 20.8 s of that test on Cloud and
// the floor of this package's unit (#dzpzyme, #hqxje9h). It now lays a header into the package instead
// (outsideHeaderPlan), which moves that package alone in go's cache.
const outsideHeaders = "cgo headers outside the package: "

// An outsideHeaderPackage is a package directory and the include directories outside it its cgo reads, each relative
// to the repository.
type outsideHeaderPackage struct {
	Package  string   `json:"package"`
	Includes []string `json:"includes"`
}

// outsideHeaderName is the header outsideHeaderPlan lays into a package: read by nothing, so the product's bytes are
// a plain build's (measured on Linux, go1.27.1: byte-identical to a fresh build, as -a's were).
const outsideHeaderName = "zz_buildcache_outside_headers.h"

// outsideHeaderPlan is the header the build lays into each package its key names as reading headers outside itself:
// one holding Key over its include directories, so go's cache, which hashes a cgo package's own headers, compiles that
// package again exactly when one of those directories changes.
func outsideHeaderPlan(root string, inputs Inputs) ([]go_plan.Header, error) {
	var headers []go_plan.Header
	for _, flag := range inputs.Flags {
		encoded, found := strings.CutPrefix(flag, outsideHeaders)
		if !found {
			continue
		}
		var listed outsideHeaderPackage
		if decodeError := json.Unmarshal([]byte(encoded), &listed); decodeError != nil {
			return nil, fmt.Errorf("%s: %w", flag, decodeError)
		}
		var digest string
		var keyError error
		keying(
			func() {
				digest, keyError = Key(root, Inputs{Name: outsideHeaders + listed.Package, Files: listed.Includes})
			},
		)
		if keyError != nil {
			return nil, keyError
		}
		headers = append(headers, go_plan.Header{
			Target:  filepath.Join(root, filepath.FromSlash(listed.Package), outsideHeaderName),
			Content: []byte("/* build_cache: the headers outside this package are " + digest + " */\n"),
		})
	}
	return headers, nil
}

// goSettings runs go env for names in directory (the working directory when empty) with environment, the whole
// environment go runs with (toolchain.Environment for a product, this process's own for Tool), and returns each
// variable as goSetting keys it, in the order asked, with the values go reported. -json among names is ignored: the
// report is the same either way.
func goSettings(
	directory string,
	environment, names []string,
) (settings []string, values map[string]string, goSettingsError error) {
	keying(func() { settings, values, goSettingsError = goSettingsKeyed(directory, environment, names) })
	return settings, values, goSettingsError
}

func goSettingsKeyed(directory string, environment, names []string) ([]string, map[string]string, error) {
	var asked []string
	for _, name := range names {
		if name != "-json" {
			asked = append(asked, name)
		}
	}
	command := toolchain.Command("go", append([]string{"env", "-json", "GOVERSION"}, asked...)...)
	command.Dir = directory
	command.Env = environment
	output, outputError := command.Output()
	if outputError != nil {
		var exit *exec.ExitError
		if errors.As(outputError, &exit) {
			return nil, nil, fmt.Errorf("go env: %w\n%s", outputError, exit.Stderr)
		}
		return nil, nil, outputError
	}
	values := map[string]string{}
	if decodeError := json.Unmarshal(output, &values); decodeError != nil {
		return nil, nil, fmt.Errorf("go env: %w", decodeError)
	}
	settings := make([]string, 0, len(asked))
	for _, name := range asked {
		settings = append(settings, goSetting(name, values[name], values["GOVERSION"]))
	}
	return settings, values, nil
}

// goLocations say where go keeps or fetches things, not what it builds: the release is keyed by `GOVERSION`, modules by
// go.sum, so two machines with their caches, module downloads and configuration files in different homes build the
// same bytes.
var goLocations = []string{
	"GOPATH",
	"GOENV",
	"GOCACHE",
	"GOMODCACHE",
	"GOTMPDIR",
	"GOBIN",
	"GOCACHEPROG",
	"GOPROXY",
	"GOSUMDB",
	"GOPRIVATE",
	"GONOPROXY",
	"GONOSUMDB",
	"GOINSECURE",
	"GOAUTH",
	"GOVCS",
}

// goSetting is one go env variable as a key names it (#t37sw0f). `GOTOOLCHAIN` is a policy (auto on the cloud boxes,
// local elsewhere) and `GOROOT` and `GOTOOLDIR` are where a release sits; what changes a product is the release itself,
// so all three name it. The workspace is goWorkspace's. A location is named as one and never valued. Everything else is
// its value, which Key makes portable.
func goSetting(name, value, release string) string {
	switch {
	case name == "GOTOOLCHAIN":
		return "GOTOOLCHAIN selects " + release
	case name == "GOROOT" || name == "GOTOOLDIR":
		return name + " holds " + release
	case name == "GOWORK":
		return goWorkspace(value)
	case slices.Contains(goLocations, name):
		return name + " is a location, not keyed"
	}
	return name + "=" + value
}

// goWorkspace keys the workspace a build reads by what it says, never by which file said it (#t37sw0f): none
// (`GOWORK=off` and no go.work found are the same build), or the file as go reads it (go work edit -json), with each
// local path in it (a use, a replacement's directory) resolved against the file's own directory and made portable.
// So the tree's own go.work, found from two checkouts, and a go.work outside the tree that uses the same directories
// are one workspace; another go line, toolchain, use or replacement is another.
func goWorkspace(path string) string {
	if path == "" || path == "off" {
		return "GOWORK=off"
	}
	output, outputError := toolchain.Command("go", "work", "edit", "-json", path).Output()
	if outputError != nil {
		return "GOWORK unreadable: " + outputError.Error()
	}
	var workspace struct {
		Go, Toolchain string
		Godebug       []struct{ Key, Value string }
		Use           []struct{ DiskPath, ModulePath string }
		Replace       []struct {
			Old, New struct{ Path, Version string }
		}
	}
	if decodeError := json.Unmarshal(output, &workspace); decodeError != nil {
		return "GOWORK unreadable: " + decodeError.Error()
	}
	// A workspace's local paths are made portable against the repository, so a repository that can't be found leaves
	// the workspace unreadable, as a file go can't read does.
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		return "GOWORK unreadable: " + repositoryRootError.Error()
	}
	local := func(name string) string {
		absolute := name
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(filepath.Dir(path), name)
		}
		return portable(root, filepath.Clean(absolute))
	}
	for index := range workspace.Use {
		workspace.Use[index].DiskPath = local(workspace.Use[index].DiskPath)
	}
	for index := range workspace.Replace {
		if workspace.Replace[index].New.Version == "" {
			workspace.Replace[index].New.Path = local(workspace.Replace[index].New.Path)
		}
	}
	canonical, encodeError := json.Marshal(workspace)
	if encodeError != nil {
		return "GOWORK unreadable: " + encodeError.Error()
	}
	return "GOWORK " + string(canonical)
}

// GoInputs is GoBuild's key: what go list says the build compiles, with everything that can change its output.
func GoInputs(output, packagePath string, arguments []string, environment []string) (Inputs, error) {
	return goRequest{
		verb:        "build",
		output:      output,
		packagePath: packagePath,
		arguments:   arguments,
		environment: environment,
	}.inputs()
}

// GoTestInputs is GoTestMutated's key (GoTest's, with no mutations), computed without building: for a product made by
// running the test binary, which can be keyed by the binary's key rather than its bytes, so a reader keys it without
// holding the binary (#4ycgm2n: typescript_printer's mutant oracle corpora). The arguments are made reproducible as the
// product's own are, so the key is the product's.
func GoTestInputs(
	module, output, packagePath string,
	arguments []string,
	mutations []Mutation,
	environment ...string,
) (Inputs, error) {
	return goRequest{
		verb:        "test -c",
		module:      module,
		output:      output,
		packagePath: packagePath,
		arguments:   reproducible(arguments),
		mutations:   mutations,
		environment: environment,
	}.inputs()
}

// computedInputs holds each request this process keyed, by identity, as a keyedRequest.
var computedInputs sync.Map

// A keyedRequest is one request's key, computed once however many tests ask for it at the same time.
type keyedRequest struct {
	once     sync.Once
	inputs   Inputs
	keyError error
}

// The planner's index of go requests' keys (#pc0jvv4): ADAMIC_BUILD_INPUTS names a file of JSON lines, each a request's
// identity and its Inputs, so a unit reading products runs no go to key them. A tree build writes those lines as it
// keys (ADAMIC_BUILD_INPUTS_RECORD, appended one line per request), and a planner hands the file on. A request the
// index doesn't hold is keyed here, as before.
type indexedInputs struct {
	Request string `json:"request"`
	Inputs  Inputs `json:"inputs"`
}

// indexes holds each index precomputed read, by the path ADAMIC_BUILD_INPUTS named.
var indexes sync.Map

// precomputed is the index ADAMIC_BUILD_INPUTS names, read once per file.
func precomputed() map[string]Inputs {
	path := os.Getenv("ADAMIC_BUILD_INPUTS")
	if path == "" {
		return nil
	}
	if stored, ok := indexes.Load(path); ok {
		index, isIndex := stored.(map[string]Inputs)
		if !isIndex {
			// Invariant: indexes holds only the map[string]Inputs this function stores.
			panic(fmt.Sprintf("build_cache: indexes holds %T for %s", stored, path))
		}
		return index
	}
	index := map[string]Inputs{}
	content, readError := os.ReadFile(path)
	if readError != nil {
		note("build inputs index %s: %v", path, readError)
		return index
	}
	decoder := json.NewDecoder(strings.NewReader(string(content)))
	for {
		var line indexedInputs
		if decodeError := decoder.Decode(&line); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			note("build inputs index %s: %v", path, decodeError)
			return map[string]Inputs{}
		}
		index[line.Request] = line.Inputs
	}
	indexes.Store(path, index)
	return index
}

func recordInputs(identity string, inputs Inputs) {
	path := os.Getenv("ADAMIC_BUILD_INPUTS_RECORD")
	if path == "" {
		return
	}
	line, encodeError := json.Marshal(indexedInputs{Request: identity, Inputs: inputs})
	if encodeError != nil {
		return
	}
	file, openError := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if openError != nil {
		note("build inputs record %s: %v", path, openError)
		return
	}
	// A record is a planner's shortcut, never what keys a product, so a line that didn't land costs the planner a go
	// list and is noted, as a record that couldn't be opened is.
	if _, writeError := file.Write(append(line, '\n')); writeError != nil {
		note("build inputs record %s: %v", path, writeError)
	}
	if closeError := file.Close(); closeError != nil {
		note("build inputs record %s: %v", path, closeError)
	}
}

// overlayKey is what an -overlay adds to a key: one flag per replaced path (the map, as go reads it, made relative to
// the repository) and the replacement files, whose content the key hashes like any other input file.
type overlayKey struct {
	flags, files []string
	// originals are the paths the overlay replaces or adds, relative to the repository; path is the overlay file the
	// request names and arguments the request's other arguments.
	originals, arguments []string
	path                 string
}

func overlayInputs(root, path string) (overlayKey, error) {
	if path == "" {
		return overlayKey{}, nil
	}
	overlayFile := path
	if !filepath.IsAbs(overlayFile) {
		overlayFile = filepath.Join(root, path)
	}
	content, readError := os.ReadFile(overlayFile)
	if readError != nil {
		return overlayKey{}, fmt.Errorf("overlay %s: %w", overlayFile, readError)
	}
	var declared struct{ Replace map[string]string }
	if decodeError := json.Unmarshal(content, &declared); decodeError != nil {
		return overlayKey{}, fmt.Errorf("overlay %s: %w", overlayFile, decodeError)
	}
	relative := func(name string) string {
		absolute := name
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, name)
		}
		if inside(root, absolute) {
			return filepath.ToSlash(mustRelative(root, absolute))
		}
		return absolute
	}
	var key overlayKey
	for original, replacement := range declared.Replace {
		key.originals = append(key.originals, relative(original))
		if replacement == "" {
			key.flags = append(key.flags, "overlay "+relative(original)+" deleted")
			continue
		}
		absolute := replacement
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, absolute)
		}
		if !inside(root, absolute) {
			return overlayKey{}, fmt.Errorf(
				"overlay %s replaces %s with %s, outside the repository, so it can't be keyed",
				overlayFile,
				original,
				replacement,
			)
		}
		if _, statError := os.Stat(absolute); statError != nil {
			return overlayKey{}, fmt.Errorf("overlay %s: %w", overlayFile, statError)
		}
		key.flags = append(key.flags, "overlay "+relative(original)+" = "+relative(absolute))
		key.files = append(key.files, relative(absolute))
	}
	sort.Strings(key.flags)
	return key, nil
}

// listArguments are the build arguments that change which files go list reports: tags and build modes.
func listArguments(arguments []string) []string {
	var kept []string
	for index, argument := range arguments {
		switch {
		case strings.HasPrefix(argument, "-tags=") ||
			strings.HasPrefix(argument, "-buildmode=") ||
			strings.HasPrefix(argument, "-mod="):
			kept = append(kept, argument)
		case (argument == "-tags" || argument == "-mod") && index+1 < len(arguments):
			kept = append(kept, argument, arguments[index+1])
		}
	}
	return kept
}

func existing(directory string, names ...string) []string {
	var found []string
	for _, name := range names {
		if _, statError := os.Stat(filepath.Join(directory, name)); statError == nil {
			found = append(found, name)
		}
	}
	return found
}
