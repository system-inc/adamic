package estree

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/estree/oracles"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/toolchain"
)

// All paths passed to Product are repository-relative. Go dependencies include
// embedded inputs and local module files; mutant content lives in Flags because
// its private source directory is deliberately outside the repository.
func recoveryCacheInputs(test *testing.T, path string) build_cache.Inputs {
	test.Helper()
	repo := root(test)
	sources := recoveryDependencies(test, repo)
	names := append([]string(nil), sources.names...)
	external := append([]string(nil), sources.external...)
	sourceFiles, globError := filepath.Glob(filepath.Join(filepath.Dir(path), "*.ts"))
	if globError != nil {
		test.Fatal(globError)
	}
	flags := []string{"load.Load", "lower.Lower", "native.C", "javascript.JavaScript"}
	for _, file := range sourceFiles {
		source, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		normalized := strings.ReplaceAll(
			string(source),
			filepath.ToSlash(filepath.Join(repo, "stage1/typescript")),
			"../../typescript",
		)
		flags = append(flags, filepath.Base(file)+":"+fmt.Sprintf("%x", sha256.Sum256([]byte(normalized))))
	}
	flags = append(flags, external...)
	flags = append(flags, build_cache.Tool(
		"go",
		"env",
		"-json",
		"GOOS",
		"GOARCH",
		"GOAMD64",
		"GOARM64",
		"GOEXPERIMENT",
		"GOFLAGS",
		"GOWORK",
		"CGO_ENABLED",
		"CC",
		"CXX",
		"CGO_CFLAGS",
		"CGO_CPPFLAGS",
		"CGO_CXXFLAGS",
		"CGO_LDFLAGS",
		"GOTOOLCHAIN",
	))
	return build_cache.Inputs{
		Name:      "estree-lowered-program",
		Files:     names,
		Flags:     flags,
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}
}

// recoverySources is the part of every lowered program's key that doesn't depend on the program: the compiler's
// repository files (with stage1/typescript), sorted, and its module-cache sources as named content fingerprints.
type recoverySources struct{ names, external []string }

var recoveryDiscovered struct {
	sync.Mutex
	sources map[string]recoverySources
}

// recoveryDependencies discovers the compiler's sources with go list, once per process for each repository, since
// every recovery build keys by them. Parallel builds wait on the first discovery; a failed one isn't remembered.
// Callers copy the slices.
func recoveryDependencies(test *testing.T, repo string) recoverySources {
	test.Helper()
	recoveryDiscovered.Lock()
	defer recoveryDiscovered.Unlock()
	if sources, ok := recoveryDiscovered.sources[repo]; ok {
		return sources
	}
	command := toolchain.CommandIn(
		repo,
		"go",
		"list",
		"-deps",
		"-json",
		"./internal/load",
		"./internal/lower",
		"./internal/native",
		"./internal/javascript",
	)
	output, outputError := command.Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	decoder := json.NewDecoder(strings.NewReader(string(output)))
	files := map[string]bool{}
	var external []string
	add := func(path string) {
		relative, relativePathError := filepath.Rel(repo, path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			content, readError := os.ReadFile(path)
			if readError != nil {
				test.Fatal(readError)
			}
			external = append(external, filepath.Base(path)+":"+fmt.Sprintf("%x", sha256.Sum256(content)))
			return
		}
		files[filepath.ToSlash(relative)] = true
	}
	for {
		var listedPackage struct {
			Standard                                                         bool
			Directory                                                        string `json:"Dir"`
			GoFiles, CgoFiles, CFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
			CxxFiles                                                         []string `json:"CXXFiles"`
			Module                                                           *struct{ GoMod string }
		}
		if decodeError := decoder.Decode(&listedPackage); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			test.Fatal(decodeError)
		}
		if listedPackage.Standard {
			continue
		}
		for _, group := range [][]string{
			listedPackage.GoFiles,
			listedPackage.CgoFiles,
			listedPackage.CFiles,
			listedPackage.CxxFiles,
			listedPackage.HFiles,
			listedPackage.SFiles,
			listedPackage.SysoFiles,
			listedPackage.EmbedFiles,
		} {
			for _, name := range group {
				add(filepath.Join(listedPackage.Directory, name))
			}
		}
		if listedPackage.Module != nil && listedPackage.Module.GoMod != "" {
			add(listedPackage.Module.GoMod)
			if _, statError := os.Stat(
				filepath.Join(filepath.Dir(listedPackage.Module.GoMod), "go.sum"),
			); statError == nil {
				add(filepath.Join(filepath.Dir(listedPackage.Module.GoMod), "go.sum"))
			}
		}
	}
	add(filepath.Join(repo, "go.mod"))
	if _, statError := os.Stat(filepath.Join(repo, "go.sum")); statError == nil {
		add(filepath.Join(repo, "go.sum"))
	}
	// This file is part of the builder recipe, including compiler feature selection.
	add(filepath.Join(repo, "stage1/cohere/estree/recovery_cache_test.go"))
	add(filepath.Join(repo, "stage1/cohere/estree/recovery_shards_test.go"))
	names := []string{"stage1/typescript"}
	for file := range files {
		names = append(names, file)
	}
	sort.Strings(names)
	sort.Strings(external)
	sources := recoverySources{names: names, external: external}
	if recoveryDiscovered.sources == nil {
		recoveryDiscovered.sources = map[string]recoverySources{}
	}
	recoveryDiscovered.sources[repo] = sources
	return sources
}

// native.Build embeds its random scratch path in sanitizer metadata. This local
// recipe compiles precisely the same runtime units and sanitizer flags using
// relative names, and maps debug paths to a fixed directory. It can therefore
// survive Product's byte-for-byte audit on another machine.
func recoveryStableNative(repo, directory, source string) (buildError error) {
	work := filepath.Join(directory, "compile")
	if createDirectoryError := os.MkdirAll(filepath.Join(work, "runtime"), 0o755); createDirectoryError != nil {
		return createDirectoryError
	}
	// The work directory sits inside the product being built, so one left behind would be kept in the product.
	defer func() {
		if removeAllError := os.RemoveAll(work); removeAllError != nil {
			buildError = errors.Join(buildError, fmt.Errorf("removing the build's work directory: %w", removeAllError))
		}
	}()
	if writeError := os.WriteFile(
		filepath.Join(work, "port.c"),
		[]byte("#line 1 \"/adamic-estree/port.c\"\n"+source),
		0o644,
	); writeError != nil {
		return writeError
	}
	var features []string
	enabled := map[string]bool{}
	for _, feature := range []string{
		"ADAMIC_CLOSURE_CONVENTION",
		"ADAMIC_CANONICAL_CLOSURES",
		"ADAMIC_CLOSURE_RECEIVERS",
		"ADAMIC_REGEXP_REPLACE_CALLBACK",
		"ADAMIC_NODE_HOST",
		"ADAMIC_CLOSURE_DISCARDS",
	} {
		if strings.Contains(source, "#define "+feature+" 1\n") {
			features = append(features, "-D"+feature+"=1")
			enabled[feature] = true
		}
	}
	inputs, globError := filepath.Glob(filepath.Join(repo, "internal/native_runtime/c/*"))
	if globError != nil {
		return globError
	}
	var units []string
	for _, input := range inputs {
		name := filepath.Base(input)
		if !strings.HasSuffix(name, ".c") && !strings.HasSuffix(name, ".h") {
			continue
		}
		if name == "regexp_replace.c" && !enabled["ADAMIC_REGEXP_REPLACE_CALLBACK"] {
			continue
		}
		if name == "node_host.c" && !enabled["ADAMIC_NODE_HOST"] {
			continue
		}
		content, readError := os.ReadFile(input)
		if readError != nil {
			return readError
		}
		if writeError := os.WriteFile(filepath.Join(work, "runtime", name), content, 0o644); writeError != nil {
			return writeError
		}
		if strings.HasSuffix(name, ".c") {
			units = append(units, filepath.Join("runtime", name))
		}
	}
	arguments := native_runtime.Flags(native_runtime.Options{Sanitize: true})
	arguments = append(arguments, features...)
	arguments = append(
		arguments,
		"-ffile-prefix-map="+work+"=/adamic-estree",
		"-fdebug-prefix-map="+work+"=/adamic-estree",
		"-I",
		"runtime",
		"port.c",
	)
	arguments = append(arguments, units...)
	arguments = append(arguments, "-o", filepath.Join(directory, "port"), "-lm")
	command := recoveryClang(work, arguments...)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		return fmt.Errorf("sanitized native build: %w: %s", combinedOutputError, output)
	}
	return nil
}

// recoveryClang is the sanitized port build's clang, run in its work directory through native_runtime.ClangIn: the
// build's own flags map the work directory, and ClangIn's maps take out where clang is installed. A bare
// toolchain.CommandIn here mapped the work directory alone, so two boxes whose tools sit apart could build two ports
// for one key (#dc483fc).
func recoveryClang(work string, arguments ...string) *exec.Cmd {
	return native_runtime.ClangIn(work, "clang", arguments...)
}

// Oracle answers are build products too. Use stable relative input names so an
// audit's path fields and diagnostics do not depend on test.TempDir or the checkout.
func recoveryAnswer(test *testing.T, oracle, list, mode string) []byte {
	return oracles.CachedRecoveryAnswer(test, oracle, list, mode)
}

const testRecoveryNativeRecipeShards = 4

// recoveryNativeRecipeSource is the fixture the native recipe proof compiles: clean, then each sanitizer's catch.
const recoveryNativeRecipeSource = `#include "adamic.h"
#include <limits.h>
#include <stdlib.h>
static void * volatile lost;
__attribute__((noinline)) static void leak(void) {
 void *p=malloc(123); *(volatile char *)p=1; lost=p; lost=NULL;
}
int main(int argc,char **argv) {
 if(argc<2) return 0;
 if(argv[1][0]=='a') {char *p=malloc(4);volatile int offset=argc+8;p[offset]=1;free(p);}
 if(argv[1][0]=='u') {volatile int x=INT_MAX;return x+argc;}
 if(argv[1][0]=='l') leak();
 return 0;
}
`

// recoveryNativeRecipe is the fixture built twice from one recipe in two independent build directories, a and b.
func recoveryNativeRecipe(test *testing.T, setup *recoverySetup) (string, string) {
	test.Helper()
	source := recoveryNativeRecipeSource
	inputs := build_cache.Inputs{
		Name: "estree-native-recipe-proof-a",
		Files: []string{
			"internal/native_runtime/c",
			"internal/native_runtime/options.go",
			"internal/native_runtime/library.go",
			"internal/native_runtime/runtime_request.go",
			"stage1/cohere/estree/recovery_cache_test.go",
		},
		Flags: append(native_runtime.Flags(native_runtime.Options{Sanitize: true}), source),
		Toolchain: []string{
			runtime.GOOS,
			runtime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("getconf", "GNU_LIBC_VERSION"),
		},
	}
	first := setup.recoveryProduct(
		test,
		inputs,
		func(dir string) error { return recoveryStableNative(root(test), dir, source) },
	)
	inputs.Name = "estree-native-recipe-proof-b"
	second := setup.recoveryProduct(
		test,
		inputs,
		func(dir string) error { return recoveryStableNative(root(test), dir, source) },
	)
	return first, second
}

// ADAMIC_TEST_SHARD=i/n selects shards by index modulo n; unset runs all.
// The fixture checks the compiler recipe, including leak detection, rather than
// merely checking that its command line still contains sanitizer switches.
func TestRecoveryNativeRecipe(test *testing.T) {
	test.Parallel()
	setup := beginRecoverySetup(test)
	defer setup.report(test)
	first, second := recoveryNativeRecipe(test, setup)
	firstPort, readError := os.ReadFile(filepath.Join(first, "port"))
	if readError != nil {
		test.Fatal(readError)
	}
	secondPort, readError := os.ReadFile(filepath.Join(second, "port"))
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(firstPort, secondPort) {
		test.Fatal("native products differ across independent build directories")
	}
	cases := recoveryCases("native-recipe", []string{"normal", "address", "undefined", "leak"})
	shards := partitionRecovery(test, cases, testRecoveryNativeRecipeShards)
	runRecoveryShards(test, shards, func(test *testing.T, _ int, cases []recoveryCase) {
		for _, recoveryCase := range cases {
			var arguments []string
			if recoveryCase.source != "normal" {
				arguments = []string{recoveryCase.source[:1]}
			}
			command := exec.Command(filepath.Join(first, "port"), arguments...)
			command.Env = append(
				os.Environ(),
				"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1",
				"LSAN_OPTIONS=exitcode=23",
				"UBSAN_OPTIONS=halt_on_error=1",
			)
			output, combinedOutputError := command.CombinedOutput()
			if recoveryCase.source == "normal" {
				if combinedOutputError != nil || len(output) != 0 {
					test.Fatalf("positive fixture: %v: %s", combinedOutputError, output)
				}
				continue
			}
			diagnostic := map[string]string{
				"address":   "AddressSanitizer: heap-buffer-overflow",
				"undefined": "runtime error: signed integer overflow",
				"leak":      "LeakSanitizer: detected memory leaks",
			}[recoveryCase.source]
			if combinedOutputError == nil || !strings.Contains(string(output), diagnostic) {
				test.Fatalf(
					"%s sanitizer failed to catch fixture: %v: %s",
					recoveryCase.source,
					combinedOutputError,
					output,
				)
			}
		}
	})
}
