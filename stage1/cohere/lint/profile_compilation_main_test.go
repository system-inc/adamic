package lint

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/executable"
	"github.com/system-inc/adamic/stage1/cohere/lint/oracles"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/toolchain"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
)

const testProfileCompilationShards = 1

func compilationCase(test *testing.T) string {
	test.Helper()
	paths, witnessesError := registry.Witnesses("rules/no-var")
	if witnessesError != nil {
		test.Fatal(witnessesError)
	}
	if len(paths) == 0 {
		test.Fatal("profile witness corpus is empty")
	}
	return filepath.ToSlash(filepath.Join("stage1/cohere/lint", paths[0])) + "\tno-var"
}

func compilationShard(key string) int {
	hash64 := fnv.New64a()
	hash64.Write([]byte(key))
	return int(hash64.Sum64() % testProfileCompilationShards)
}

func TestProfileCompilationUnion(test *testing.T) {
	test.Parallel()
	cases := []string{compilationCase(test)}
	assignments := make([][]string, testProfileCompilationShards)
	for _, key := range cases {
		assignments[compilationShard(key)] = append(assignments[compilationShard(key)], key)
	}
	// This table is the top-level functions go test -list exposes.
	enumerated := []func(*testing.T){TestProfileCompilation_000}
	if len(enumerated) != testProfileCompilationShards {
		test.Fatal("top-level shard count differs from const")
	}
	want := map[string]bool{}
	seen := map[string]bool{}
	total := 0
	for _, key := range cases {
		if want[key] {
			test.Fatal("duplicate corpus case", key)
		}
		want[key] = true
	}
	for _, part := range assignments {
		for _, key := range part {
			if !want[key] || seen[key] {
				test.Fatal("unknown or repeated case", key)
			}
			seen[key] = true
			total++
		}
	}
	if total != len(cases) || len(seen) != len(want) {
		test.Fatal("missing corpus case")
	}
	test.Logf("union: %d live cases, each exactly once", total)
}

func compilationSelected(test *testing.T) {
	test.Helper()
	if value := os.Getenv("ADAMIC_TEST_SHARD"); value != "" && value != "0/1" {
		test.Fatalf("invalid ADAMIC_TEST_SHARD %q for one fixed shard", value)
	}
}

func compilationBudget(test *testing.T) func() {
	started := time.Now()
	return func() {
		elapsed := time.Since(started)
		cooked := elapsed > 60*time.Second
		test.Logf("wall=%s cooked=%t", elapsed, cooked)
		if cooked {
			test.Errorf("cooked: exceeded 60s budget")
		}
	}
}

// These are inputs to the non-Go lowering pipeline, not a hand-keyed Go build.
// go list enumerates the compiler implementation, embeds and module pins.
func compilationInputs(test *testing.T) build_cache.Inputs {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	command := toolchain.CommandIn(
		root,
		"go",
		"list",
		"-deps",
		"-json",
		"./internal/load",
		"./internal/lower",
		"./internal/native",
		"./internal/javascript",
		"./stage1/cohere/lint/registry",
	)
	output, outputError := command.Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	files := map[string]bool{}
	add := func(path string) {
		rel, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if !strings.HasPrefix(rel, "../") {
			files[filepath.ToSlash(rel)] = true
		}
	}
	for {
		var listedPackage struct {
			Directory                                             string `json:"Dir"`
			GoFiles, CgoFiles, CFiles, HFiles, SFiles, EmbedFiles []string
			CxxFiles                                              []string `json:"CXXFiles"`
			Module                                                *struct{ GoMod string }
		}
		decodeError := decoder.Decode(&listedPackage)
		if decodeError == io.EOF {
			break
		}
		if decodeError != nil {
			test.Fatal(decodeError)
		}
		for _, names := range [][]string{
			listedPackage.GoFiles,
			listedPackage.CgoFiles,
			listedPackage.CFiles,
			listedPackage.CxxFiles,
			listedPackage.HFiles,
			listedPackage.SFiles,
			listedPackage.EmbedFiles,
		} {
			for _, name := range names {
				add(filepath.Join(listedPackage.Directory, name))
			}
		}
		if listedPackage.Module != nil && listedPackage.Module.GoMod != "" {
			add(listedPackage.Module.GoMod)
			sum := filepath.Join(filepath.Dir(listedPackage.Module.GoMod), "go.sum")
			if _, statError := os.Stat(sum); statError == nil {
				add(sum)
			}
		}
	}
	for _, path := range portFiles(test) {
		files[filepath.ToSlash(filepath.Join("stage1/cohere/lint", path))] = true
	}
	for _, path := range []string{
		"go.work",
		"stage1/cohere/lint/profile_compilation_main_test.go",
		"stage1/cohere/lint/profile_compilation_ir_test.go",
		"stage1/cohere/lint/profile_test.go",
		"stage1/cohere/lint/lint_setup_clock_remaining_test.go",
	} {
		files[path] = true
	}
	var paths []string
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return build_cache.Inputs{
		Name:      "lint-profile-lowered",
		Files:     paths,
		Flags:     []string{"source-root=" + packageDirectory},
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}
}

// profiledCompilationDirectory is where the profiled build's debug info says it was compiled, whatever the box.
const profiledCompilationDirectory = "/adamic-lint-profile"

// profiledClang is the profiled build's clang, compiler run through native_runtime.ClangIn in this package's directory:
// its flags map the product's directory and name the compilation directory, and ClangIn's maps take out where clang is
// installed, which the debug info names among its include directories (#8wgk65j). A bare toolchain.Command here left
// that path in the bytes, so two boxes whose tools sit apart built two profiled binaries for one key (#dc483fc).
func profiledClang(compiler string, flags ...string) *exec.Cmd {
	return native_runtime.ClangIn("", compiler, flags...)
}

func compilationProducts(test *testing.T) string {
	return compilationProductKinds(test, []string{"scanner", "counted", "profiled"})
}

func compilationProductKinds(test *testing.T, kinds []string) string {
	test.Helper()
	inputs := compilationInputs(test)
	cdir := compilationEmission(test, inputs, "c")
	jsdir := compilationEmission(test, inputs, "javascript")
	source, readError := os.ReadFile(filepath.Join(cdir, "main.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	inputs.Flags = append(inputs.Flags, fmt.Sprintf("lowered-sha256=%x", sha256.Sum256(source)))
	inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
	directory := test.TempDir()
	var group sync.WaitGroup
	for _, kind := range kinds {
		kind := kind
		variant := inputs
		variant.Name = "lint-profile-" + kind
		options := native_runtime.Options{Count: kind == "counted", Jobs: 1}
		variant.Flags = append(append([]string{}, inputs.Flags...), native_runtime.Flags(options)...)
		// native.Build splits by ADAMIC_NATIVE_SPLIT when its options don't, so the switch is an input.
		variant.Flags = append(variant.Flags, "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
		if kind == "profiled" {
			variant.Flags = append(variant.Flags, "-g", "-ffile-compilation-dir="+profiledCompilationDirectory, "-lm")
		}
		group.Add(1)
		go func() {
			defer group.Done()
			product := build_cache.Product(test, variant, func(dir string) error {
				if kind != "profiled" {
					return native.Build(string(source), filepath.Join(dir, kind), options)
				}
				if writeError := os.WriteFile(filepath.Join(dir, "main.c"), source, 0o644); writeError != nil {
					return writeError
				}
				// Reads: internal/native_runtime/c/*.[ch]
				entries, readDirectoryError := os.ReadDir(filepath.Join(repository, "internal/native_runtime/c"))
				if readDirectoryError != nil {
					return readDirectoryError
				}
				units := []string{filepath.Join(dir, "main.c")}
				for _, entry := range entries {
					if !strings.HasSuffix(entry.Name(), ".c") && !strings.HasSuffix(entry.Name(), ".h") {
						continue
					}
					data, readError := os.ReadFile(filepath.Join(repository, "internal/native_runtime/c", entry.Name()))
					if readError != nil {
						return readError
					}
					path := filepath.Join(dir, entry.Name())
					if writeError := os.WriteFile(path, data, 0o644); writeError != nil {
						return writeError
					}
					if strings.HasSuffix(path, ".c") {
						units = append(units, path)
					}
				}
				// Debug info names where it was compiled: the build's own directory, random per build, maps to one
				// name, so the same key makes the same bytes (landable-11: a stored profiled held its
				// .building-<random> path). clang runs in this package's directory, which each unit's comp_dir named,
				// so a builder's checkout path reached the bytes until the compilation directory was named too
				// (#dhm3wav: Workshop's profiled 8 bytes off Adam's). The runtime's units are compiled with the
				// program's features (its leading #defines) as flags, or their closures' layout isn't the program's.
				flags := append(
					native_runtime.SourceFlags(string(source), options),
					"-g",
					"-ffile-prefix-map="+dir+"="+profiledCompilationDirectory,
					"-ffile-compilation-dir="+profiledCompilationDirectory,
					"-o",
					filepath.Join(dir, kind),
				)
				flags = append(flags, units...)
				flags = append(flags, "-lm")
				command := profiledClang("clang", flags...)
				if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
					return fmt.Errorf("profile clang: %w\n%s", combinedOutputError, output)
				}
				return nil
			})
			data, readError := os.ReadFile(filepath.Join(product, kind))
			if readError != nil {
				test.Error(readError)
				return
			}
			if writeError := executable.Write(filepath.Join(directory, kind), data); writeError != nil {
				test.Error(writeError)
			}
		}()
	}
	group.Wait()
	if test.Failed() {
		test.FailNow()
	}
	module, readError := os.ReadFile(filepath.Join(jsdir, "lint.mjs"))
	if readError != nil {
		test.Fatal(readError)
	}
	if writeError := os.WriteFile(filepath.Join(directory, "lint.mjs"), module, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return directory
}

func compilationOracleOutputs(test *testing.T, oracle, manifestPath string) ([]byte, []byte) {
	test.Helper()
	return oracles.ProfileOracleOutputs(test, oracle, manifestPath)
}

func compilationLowered(test *testing.T, inputs build_cache.Inputs) string {
	return build_cache.Product(test, inputs, func(dir string) error {
		// Named placelessly: the IR's positions would otherwise carry this checkout's path (#tqrqx60).
		program, loadDisplayedError := load.LoadDisplayed(
			[]string{filepath.Join(packageDirectory, "main.ts")},
			build_cache.Relative,
		)
		if loadDisplayedError != nil {
			return loadDisplayedError
		}
		value, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		file, createError := os.Create(filepath.Join(dir, "program.gob"))
		if createError != nil {
			return createError
		}
		encodeError := gob.NewEncoder(file).Encode(value)
		closeError := file.Close()
		if encodeError != nil {
			return encodeError
		}
		return closeError
	})
}

func compilationEmission(test *testing.T, inputs build_cache.Inputs, kind string) string {
	lowered := compilationLowered(test, inputs)
	data, readError := os.ReadFile(filepath.Join(lowered, "program.gob"))
	if readError != nil {
		test.Fatal(readError)
	}
	inputs.Name = "lint-profile-emit-" + kind
	inputs.Flags = append(append([]string{}, inputs.Flags...), fmt.Sprintf("ir-sha256=%x", sha256.Sum256(data)))
	return build_cache.Product(test, inputs, func(dir string) error {
		var value ir.Program
		if decodeError := gob.NewDecoder(bytes.NewReader(data)).Decode(&value); decodeError != nil {
			return decodeError
		}
		if kind == "c" {
			return os.WriteFile(filepath.Join(dir, "main.c"), []byte(native.C(&value)), 0o644)
		}
		return os.WriteFile(filepath.Join(dir, "lint.mjs"), []byte(javascript.JavaScript(&value)), 0o644)
	})
}

// Build products are individually enumerable so cold work never waits behind
// a monolithic lowering-plus-emission build. The build phase owns their ceiling.

// Bound child commands without requiring an external timeout executable. Kill
// the entire process group so compiler descendants cannot outlive the deadline.
// No WaitDelay: its caller writes both streams to files, so exec copies nothing
// and Wait returns when the child does; the group kill is the whole bound.
func compilationCommand(test *testing.T, name string, arguments ...string) *exec.Cmd {
	test.Helper()
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	test.Cleanup(cancel)
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if killError == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return killError
	}
	return command
}

// Setup has no test-side clock; runtime shards start their clock after preparation.

func compilationPrepare(test *testing.T) (string, string, string, []byte, []byte) {
	test.Helper()
	compilationCase(test)
	directory := test.TempDir()
	copyPort(test, directory, "", "")
	prepareRegistry(test, directory)
	products := compilationProducts(test)
	path := manifest(test, []string{ownedWitnesses(test, directory, "no-var")[0] + "\tno-var"})
	oracle := lintGoOracleProduct(test)
	want, countedWant := compilationOracleOutputs(test, oracle, path)
	return directory, products, path, want, countedWant
}
