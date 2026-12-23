package typescript_go_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

var bridgeProductNames = []string{
	"tsgo.a",
	"tsgo-asan.a",
	"length.a",
	"stale.a",
	"wrong.a",
	"leak.a",
	"stage0",
	"oracle",
	"api",
	"length-driver",
	"stale-driver",
	"leak-driver",
	"native-asan",
	"native",
	"wrong-native",
	"healthy-region",
	"region-stage0",
	"region-native",
	"linkage.test",
}

// The same recipe is called by the product unit and every consumer. Dependency
// discovery does not compile: Files retain the source and embed content, including
// local module replacements, rather than an exported package's build ID.
func bridgeProductInputs(test testing.TB, repository, name string) build_cache.Inputs {
	test.Helper()
	sources := bridgeDependencies(test, repository)
	reproducible := strings.Join(build_cache.ReproducibleGoFlags(), " ")
	inputs := build_cache.Inputs{Name: "bridge-test-" + name, Flags: []string{
		"product=" + name,
		"go build " +
			reproducible +
			" -buildmode=c-archive; go build " +
			reproducible +
			"; go test -c " +
			reproducible +
			"; -overlay; -o=<product>",
		"asan: CC=clang CGO_CFLAGS=-O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all",
		"clang -std=c11 -Wall -Wextra -Werror -pedantic -O1 -g -fsanitize=address,undefined -ffile-compilation-dir=. -I go/compiler/bridge/typescript_go -lpthread -ldl -lm, by relative names from <repository>",
		"native build --tsgo <archive>; --sanitize; --count",
		"repository=" + repository,
	}, Toolchain: []string{runtime.Version(), build_cache.Tool("go", "version"), build_cache.CompilerReport("clang")}}
	inputs.Files = append(inputs.Files, sources.files...)
	inputs.Flags = append(inputs.Flags, sources.external...)
	inputs.Modules = sources.modules

	// Go reports effective values, including settings loaded from `GOENV`. Runtime
	// cache locations and logging switches do not change the compiled product.
	inputs.Flags = append(inputs.Flags, build_cache.Tool(
		"go",
		"env",
		"GOOS",
		"GOARCH",
		"GOAMD64",
		"GOARM",
		"GOARM64",
		"GO386",
		"GOMIPS",
		"GOMIPS64",
		"GOPPC64",
		"GORISCV64",
		"GOWASM",
		"CGO_ENABLED",
		"CGO_CFLAGS",
		"CGO_CPPFLAGS",
		"CGO_CXXFLAGS",
		"CGO_FFLAGS",
		"CGO_LDFLAGS",
		"GOFLAGS",
		"GOEXPERIMENT",
		"GOTOOLCHAIN",
		"GOENV",
		"GOROOT",
		"GOPATH",
		"GOWORK",
		"CC",
		"CXX",
		"AR",
		"PKG_CONFIG",
		"GODEBUG",
		"GOFIPS140",
	))
	for _, variable := range []string{
		"ADAMIC_NATIVE_SPLIT",
		"CPATH",
		"C_INCLUDE_PATH",
		"CPLUS_INCLUDE_PATH",
		"LIBRARY_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
		"CGO_CFLAGS_ALLOW",
		"CGO_CFLAGS_DISALLOW",
		"CGO_LDFLAGS_ALLOW",
		"CGO_LDFLAGS_DISALLOW",
	} {
		inputs.Flags = append(inputs.Flags, variable+"="+os.Getenv(variable))
	}
	inputs.Toolchain = append(inputs.Toolchain, build_cache.Tool("go", "env", "GOVERSION", "GOTOOLDIR"))
	for _, options := range []native_runtime.Options{{}, {Sanitize: true}, {Sanitize: true, Count: true}} {
		inputs.Flags = append(inputs.Flags, native_runtime.Flags(options)...)
	}
	for _, variable := range []string{"CC", "CXX", "AR", "PKG_CONFIG"} {
		fields := strings.Fields(
			strings.TrimPrefix(build_cache.Tool("go", "env", variable), "go env "+variable+": "+variable+"="),
		)
		// By every word, as go runs it: CC's and CXX's name the build's triple, which picks clang's config files
		// (#5xsd2ha).
		if len(fields) != 0 {
			inputs.Toolchain = append(inputs.Toolchain, build_cache.Tool(fields[0], append(fields[1:], "--version")...))
		}
	}
	// "repository=" names the checkout by role: Key spells its path <repository> (#t37sw0f), so a checkout at any path
	// asks for what Workshop built. Every go build here passes -trimpath itself rather than trusting `GOFLAGS` for it
	// (Loom's tree builder sets only -buildvcs=false), so stage 0, the oracle and the archives name no checkout: go
	// then maps the module's directory out of cgo's C compiles too (-ffile-prefix-map), and the drivers and natives
	// linking an archive carry none of its paths (#ax8mr31: tsgo-asan.a gave bridge-test-api 689).
	return inputs
}

// bridgeSources is the part of every bridge product's key that doesn't depend on its name: the repository's files
// the products compile, sorted, each module-cache source as a named content fingerprint, and the modules the products
// reach, by their entries (build_cache.ListedModules), or, when those can't stand for what go builds with, nil and
// each module's go.mod and go.sum among the files and fingerprints.
type bridgeSources struct {
	files, external []string
	modules         *build_cache.ModuleInputs
}

var bridgeDiscovered struct {
	sync.Mutex
	sources map[string]bridgeSources
}

// bridgeDependencies discovers the bridge's sources with go list, once per process for each repository: every
// product a unit asks for keys by them, and they ran go list about 86 times a run. Parallel units wait on the
// first discovery; a failed one isn't remembered. Callers copy the slices into Inputs of their own.
func bridgeDependencies(test testing.TB, repository string) bridgeSources {
	test.Helper()
	bridgeDiscovered.Lock()
	defer bridgeDiscovered.Unlock()
	if sources, ok := bridgeDiscovered.sources[repository]; ok {
		return sources
	}
	command := toolchain.CommandIn(
		repository,
		"go",
		"list",
		"-deps",
		"-test",
		"-json",
		"./go/compiler/bridge/typescript_go",
		"./go/compiler/bridge/typescript_go/archive",
		"./go/compiler/bridge/typescript_go/oracle",
		"./go/command/adamic",
	)
	data, outputError := command.Output()
	if outputError != nil {
		test.Fatalf("product dependencies: %v", outputError)
	}
	var reached []module_graph.Module
	listing := json.NewDecoder(bytes.NewReader(data))
	for {
		var dependency struct{ Module *module_graph.Module }
		if decodeError := listing.Decode(&dependency); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			test.Fatal(decodeError)
		}
		if dependency.Module != nil {
			reached = append(reached, *dependency.Module)
		}
	}
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	modules, listedModulesError := build_cache.ListedModules("bridge-test sources", repository, reached)
	if listedModulesError != nil {
		test.Fatalf("product dependencies' modules: %v", listedModulesError)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	external := map[string]string{}
	files := map[string]bool{
		"go.work": true,
		"go/compiler/bridge/typescript_go/products_test.go":   true,
		"go/compiler/bridge/typescript_go/testdata/api.c":     true,
		"go/compiler/bridge/typescript_go/testdata/queries.a": true,
		"go/compiler/bridge/typescript_go/testdata/region.a":  true,
		"go/compiler/bridge/typescript_go/tsgo.h":             true,
	}
	for {
		var dependency struct {
			Directory                                                        string `json:"Dir"`
			GoFiles, CgoFiles, CFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
			CxxFiles                                                         []string `json:"CXXFiles"`
			Module                                                           *struct {
				Path, Version, GoMod string
				Directory            string `json:"Dir"`
			}
		}
		if decodeError := decoder.Decode(&dependency); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			test.Fatal(decodeError)
		}
		add := func(path string) {
			relative, relativePathError := filepath.Rel(repository, path)
			if relativePathError == nil &&
				relative != ".." &&
				!strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				files[filepath.ToSlash(relative)] = true
				return
			}
			// Module-cache sources cannot be repository-relative Files. Include
			// their content fingerprints as named flags, without copying them.
			// `GOROOT` belongs to Toolchain; generated test mains are not sources.
			if dependency.Module != nil {
				module, relativePathError := filepath.Rel(repository, dependency.Module.Directory)
				if relativePathError == nil &&
					(module == ".." || strings.HasPrefix(module, ".."+string(filepath.Separator))) {
					content, readError := os.ReadFile(path)
					if readError != nil {
						test.Fatal(readError)
					}
					// Named by module, version and the file's path inside the module, never by where this machine's
					// module cache sits: a Loom runner's is /tmp/loom-sources/<blob>-modcache, and an absolute path
					// keyed every bridge product apart from Workshop's (landable-10's run, 35 go builds on Cloud).
					inside, relativePathError := filepath.Rel(dependency.Module.Directory, path)
					if relativePathError != nil {
						test.Fatal(relativePathError)
					}
					external[dependency.Module.Path+
						"@"+
						dependency.Module.Version+
						"/"+
						filepath.ToSlash(inside)] = fmt.Sprintf("%x", sha256.Sum256(content))
				}
			}
		}
		for _, list := range [][]string{
			dependency.GoFiles,
			dependency.CgoFiles,
			dependency.CFiles,
			dependency.CxxFiles,
			dependency.HFiles,
			dependency.SFiles,
			dependency.SysoFiles,
			dependency.EmbedFiles,
		} {
			for _, file := range list {
				if filepath.IsAbs(file) {
					add(file)
				} else {
					add(filepath.Join(dependency.Directory, file))
				}
			}
		}
		if dependency.Module != nil && modules == nil {
			add(dependency.Module.GoMod)
			sum := filepath.Join(filepath.Dir(dependency.Module.GoMod), "go.sum")
			if _, statError := os.Stat(sum); statError == nil {
				add(sum)
			}
		}
	}
	if modules == nil {
		files["go.mod"] = true
		for _, optional := range []string{"go.sum", "go.work.sum"} {
			if _, statError := os.Stat(filepath.Join(repository, optional)); statError == nil {
				files[optional] = true
			}
		}
	}
	sources := bridgeSources{modules: modules}
	for file := range files {
		sources.files = append(sources.files, file)
	}
	sort.Strings(sources.files)
	var externalNames []string
	for path := range external {
		externalNames = append(externalNames, path)
	}
	sort.Strings(externalNames)
	for _, path := range externalNames {
		sources.external = append(sources.external, "external-source:"+path+"="+external[path])
	}
	if bridgeDiscovered.sources == nil {
		bridgeDiscovered.sources = map[string]bridgeSources{}
	}
	bridgeDiscovered.sources[repository] = sources
	return sources
}

var bridgeProducts sync.Map

// bridgeProduct is the product name of the bridge recipe, built ahead. Its path is remembered for the process, since
// a unit fetches each product more than once and every fetch hashes all of go/command/adamic's sources again.
func bridgeProduct(test testing.TB, repository, name string) string {
	test.Helper()
	if stored, ok := bridgeProducts.Load(repository + "\x00" + name); ok {
		path, isPath := stored.(string)
		if !isPath {
			test.Fatalf("product %s: the remembered path is a %T, not a string", name, stored)
		}
		return path
	}
	path := fetchBridgeProduct(test, repository, name)
	bridgeProducts.Store(repository+"\x00"+name, path)
	return path
}

// bridgeDrivers are the C drivers, each with the archive it links.
var bridgeDrivers = map[string]string{
	"api":           "tsgo-asan.a",
	"length-driver": "length.a",
	"stale-driver":  "stale.a",
	"leak-driver":   "leak.a",
}

// A bridgeBinary is a program stage 0 builds: the compiler that builds it, its fixture and the archive it links.
type bridgeBinary struct {
	compiler, fixture, archive string
	sanitized, counted         bool
}

var bridgeBinaries = map[string]bridgeBinary{
	"native-asan":    {"stage0", "queries.a", "tsgo-asan.a", true, false},
	"native":         {"stage0", "queries.a", "tsgo.a", false, false},
	"wrong-native":   {"stage0", "queries.a", "wrong.a", true, false},
	"healthy-region": {"stage0", "region.a", "tsgo-asan.a", true, true},
	"region-native":  {"region-stage0", "region.a", "tsgo.a", true, false},
}

// bridgeProductReads are the products the build of the one named name reads, none of which reads another.
func bridgeProductReads(name string) []string {
	if archive, isDriver := bridgeDrivers[name]; isDriver {
		return []string{archive}
	}
	if binary, isBinary := bridgeBinaries[name]; isBinary {
		return []string{binary.compiler, binary.archive}
	}
	return nil
}

func fetchBridgeProduct(test testing.TB, repository, name string) string {
	test.Helper()
	// Its own inputs, then those of what it reads, all from one call: the build floor follows one listing a function.
	var each []build_cache.Inputs
	for _, product := range append([]string{name}, bridgeProductReads(name)...) {
		each = append(each, bridgeProductInputs(test, repository, product))
	}
	inputs, holdingError := build_cache.HoldingProducts(repository, each[0], each[1:]...)
	if holdingError != nil {
		test.Fatal(holdingError)
	}
	directory := build_cache.Product(test, inputs, func(directory string) error {
		if buildBridgeProductError := buildBridgeProduct(
			test,
			repository,
			directory,
			name,
		); buildBridgeProductError != nil {
			return buildBridgeProductError
		}
		data, readError := os.ReadFile(filepath.Join(directory, name))
		if readError != nil {
			return readError
		}
		return os.WriteFile(filepath.Join(directory, "sha256"), []byte(fmt.Sprintf("%x", sha256.Sum256(data))), 0o644)
	})
	data, readError := os.ReadFile(filepath.Join(directory, name))
	if readError != nil {
		test.Fatal(readError)
	}
	digest, readError := os.ReadFile(filepath.Join(directory, "sha256"))
	if readError != nil {
		test.Fatal(readError)
	}
	if string(digest) != fmt.Sprintf("%x", sha256.Sum256(data)) {
		test.Fatalf("product digest: %s", name)
	}
	return filepath.Join(directory, name)
}

// bridgeProductDeadline is when a product build stops: the test's own deadline (go test's -timeout, whose default of
// 10 minutes is how loom build-tree runs a product test, and a product unit's 600 s ceiling), less a margin to record
// the build's log. A fixed budget only turned slow into
// failed: measured on Workshop Oct 10, one cold c-archive of the checker took 259 to 270 s at 8 jobs, and in the
// combined proof's -p=12 build the six archives, building at once, were all still running when 5 minutes killed them
// (and every native waiting on them failed at 456 to 469 s). With no test deadline (go test -timeout=0), the build
// is bounded only by the run's, as Loom's unit ceiling bounds it.
func bridgeProductDeadline(test testing.TB) (context.Context, context.CancelFunc) {
	if timed, ok := test.(interface{ Deadline() (time.Time, bool) }); ok {
		if deadline, ok := timed.Deadline(); ok {
			return context.WithDeadline(context.Background(), deadline.Add(-10*time.Second))
		}
	}
	return context.WithCancel(context.Background())
}

func buildBridgeProduct(test testing.TB, repository, directory, name string) error {
	buildContext, cancel := bridgeProductDeadline(test)
	defer cancel()
	run := func(command *exec.Cmd) error {
		command.Dir = repository
		if command.Env != nil {
			// exec.Cmd sets PWD only for a command with no Env of its own; toolchain's have one.
			command.Env = append(command.Env, "PWD="+repository)
		}
		output, combinedOutputError := command.CombinedOutput()
		if write := os.WriteFile(filepath.Join(directory, "build.log"), output, 0o644); write != nil {
			return write
		}
		if combinedOutputError != nil {
			return fmt.Errorf("%s: %w\n%s", name, combinedOutputError, output)
		}
		return nil
	}
	overlay := func(path, before, after string) (string, error) {
		original := filepath.Join(repository, path)
		text, readError := os.ReadFile(original)
		if readError != nil {
			return "", readError
		}
		if strings.Count(string(text), before) != 1 {
			return "", fmt.Errorf("mutant %s has no unique target", name)
		}
		replacement := filepath.Join(directory, "mutant"+filepath.Ext(path))
		if writeError := os.WriteFile(
			replacement,
			[]byte(strings.Replace(string(text), before, after, 1)),
			0o644,
		); writeError != nil {
			return "", writeError
		}
		data, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{original: replacement}})
		if encodeError != nil {
			return "", encodeError
		}
		// The overlay names this checkout's paths: it builds the product and is never part of it (#tqrqx60).
		output := filepath.Join(test.TempDir(), "overlay.json")
		return output, os.WriteFile(output, data, 0o644)
	}
	destination := filepath.Join(directory, name)
	// A tool named bare (go, clang) is toolchain's program, under toolchain's environment; stage 0, named by its
	// path, runs as itself.
	command := func(tool string, arguments ...string) *exec.Cmd {
		command := exec.CommandContext(buildContext, tool, arguments...)
		if !strings.ContainsRune(tool, filepath.Separator) {
			resolved := toolchain.Command(tool, arguments...)
			command.Path, command.Err, command.Env = resolved.Path, resolved.Err, resolved.Env
		}
		return command
	}
	if strings.HasSuffix(name, ".a") {
		arguments := append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-buildmode=c-archive",
			"-o",
			destination,
		)
		// Reads: go/compiler/bridge/typescript_go/archive/boundary.c
		mutants := map[string][3]string{
			"length.a": {
				"go/compiler/bridge/typescript_go/archive/main.go",
				"result._type = buffer(answer.Type)",
				"result._type = buffer(answer.Type)\n\tresult._type.length++",
			},
			"stale.a": {
				"go/compiler/bridge/typescript_go/archive/main.go",
				"delete(programs.live, uint64(handle))",
				"// Mutant: retain the released program in the live registry.",
			},
			"wrong.a": {
				"go/compiler/bridge/typescript_go/checker/program.go",
				"Type: typeChecker.TypeToString(typeChecker.GetTypeAtLocation(node))",
				"Type: typeChecker.TypeToString(typeChecker.GetTypeAtLocation(source.AsNode()))",
			},
			"leak.a": {
				"go/compiler/bridge/typescript_go/archive/boundary.c",
				"free(buffer->data);",
				"/* Mutant: abandon the C output allocation. */",
			},
		}
		if mutant, ok := mutants[name]; ok {
			replacement, overlayError := overlay(mutant[0], mutant[1], mutant[2])
			if overlayError != nil {
				return overlayError
			}
			arguments = append(arguments, "-overlay", replacement)
		} else if name != "tsgo.a" && name != "tsgo-asan.a" {
			return fmt.Errorf("unknown archive: %s", name)
		}
		osCommand := command("go", append(arguments, "./go/compiler/bridge/typescript_go/archive")...)
		if name == "tsgo-asan.a" {
			osCommand.Env = append(
				osCommand.Env,
				"CC=clang",
				"CGO_CFLAGS=-O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all",
			)
		}
		return run(osCommand)
	}
	if name == "stage0" || name == "oracle" {
		packagePath := "./go/command/adamic"
		if name == "oracle" {
			packagePath = "./go/compiler/bridge/typescript_go/oracle"
		}
		return run(command(
			"go",
			append(append([]string{"build"}, build_cache.ReproducibleGoFlags()...), "-o", destination, packagePath)...,
		))
	}
	if name == "region-stage0" || name == "linkage.test" {
		// Reads: go/compiler/native_runtime/c/tsgo.c
		path, before, after := "go/compiler/native_runtime/c/tsgo.c",
			"adamic_object_new_in(region, &shape)", "adamic_object_new(&shape)"
		if name == "linkage.test" {
			// Reads: go/compiler/lower/lowering_tsgo.go
			path, before, after = "go/compiler/lower/lowering_tsgo.go",
				"if !lowering.program.TsGoEnabled() {", "if false {"
		}
		replacement, overlayError := overlay(path, before, after)
		if overlayError != nil {
			return overlayError
		}
		if name == "linkage.test" {
			return run(command("go", append(
				append([]string{"test"}, build_cache.ReproducibleGoFlags()...),
				"-c",
				"-overlay",
				replacement,
				"-o",
				destination,
				"./go/compiler/bridge/typescript_go",
			)...))
		}
		return run(command("go", append(
			append([]string{"build"}, build_cache.ReproducibleGoFlags()...),
			"-overlay",
			replacement,
			"-o",
			destination,
			"./go/command/adamic",
		)...))
	}
	if archiveName, ok := bridgeDrivers[name]; ok {
		archive := bridgeProduct(test, repository, archiveName)
		// The driver compiles from the repository (run's directory) by relative names, with its compilation directory
		// named ".", so the sanitized binary's globals and debug info name no checkout (#rmmw95x).
		return run(command(
			"clang",
			"-std=c11",
			"-Wall",
			"-Wextra",
			"-Werror",
			"-pedantic",
			"-O1",
			"-g",
			"-fsanitize=address,undefined",
			"-ffile-compilation-dir=.",
			"-I",
			"go/compiler/bridge/typescript_go",
			"go/compiler/bridge/typescript_go/testdata/api.c",
			archive,
			"-lpthread",
			"-ldl",
			"-lm",
			"-o",
			destination,
		))
	}
	binary, ok := bridgeBinaries[name]
	if !ok {
		return fmt.Errorf("unknown bridge product: %s", name)
	}
	compiler := bridgeProduct(test, repository, binary.compiler)
	archive := bridgeProduct(test, repository, binary.archive)
	arguments := []string{
		"build",
		filepath.Join(repository, "go/compiler/bridge/typescript_go/testdata", binary.fixture),
		"-o",
		destination,
		"--tsgo",
		archive,
	}
	if binary.sanitized {
		arguments = append(arguments, "--sanitize")
	}
	if binary.counted {
		arguments = append(arguments, "--count")
	}
	return run(command(compiler, arguments...))
}
