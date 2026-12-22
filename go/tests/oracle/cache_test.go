package oracle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A result is evidence, not a saved verdict: ordinary fixture comparisons and counts still run.
// The specialized stream/permission probes also retain a successful check, keyed by their whole
// harness, source, generated C/JavaScript and toolchains, to avoid repeating their timed protocols.
type recordedRun struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

func record(result run) recordedRun {
	return recordedRun{result.stdout, result.stderr, result.exitCode}
}
func (result recordedRun) run() run { return run{result.Stdout, result.Stderr, result.ExitCode} }

type nativeResult struct {
	Run        recordedRun
	LeakReport []byte
}

type resultEnvelope struct {
	Key    string
	Digest string
	Value  json.RawMessage
}

type resultCache struct {
	directory string
	locks     sync.Map
	hits      [3]atomic.Int64
	misses    [3]atomic.Int64
}

const (
	nativeResults = iota
	nodeResults
	checkedProbes
)

var resultKinds = [3]string{"native", "node", "probe"}

// cacheKey length-prefixes every input, preserving arbitrary bytes, boundaries and ordering.
func cacheKey(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(hash, "%d:", len(part))
		hash.Write([]byte(part))
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func nativeResultKey(code, runtimeKey, nodeVersion, context string) string {
	return cacheKey("adamic-native-result-v1", ir.TypeTagFingerprint(), code, runtimeKey, nodeVersion, context)
}

func nodeResultKey(source, javascript, nodeVersion, context string) string {
	return cacheKey("adamic-node-result-v1", ir.TypeTagFingerprint(), source, javascript, nodeVersion, context)
}

func readCachedResult[T any](cache *resultCache, key string, value *T) bool {
	contents, readError := os.ReadFile(filepath.Join(cache.directory, key+".json"))
	if readError != nil {
		return false
	}
	var envelope resultEnvelope
	if json.Unmarshal(contents, &envelope) != nil ||
		envelope.Key != key ||
		envelope.Digest != cacheKey(string(envelope.Value)) {
		return false
	}
	return json.Unmarshal(envelope.Value, value) == nil
}

func writeCachedResult[T any](test *testing.T, cache *resultCache, key string, value T) {
	test.Helper()
	encoded, encodeError := json.Marshal(value)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	contents, encodeError := json.Marshal(resultEnvelope{key, cacheKey(string(encoded)), encoded})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if createDirectoryError := os.MkdirAll(cache.directory, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	temporary, temporaryFileError := os.CreateTemp(cache.directory, ".result-")
	if temporaryFileError != nil {
		test.Fatal(temporaryFileError)
	}
	// Ignored: after the rename the temporary name is gone, so this fails by design; otherwise a failed remove leaves
	// only a stray dot file that no lookup reads.
	defer os.Remove(temporary.Name())
	if _, writeError := temporary.Write(contents); writeError != nil {
		test.Fatal(errors.Join(writeError, temporary.Close()))
	}
	if closeError := temporary.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	if renameError := os.Rename(temporary.Name(), filepath.Join(cache.directory, key+".json")); renameError != nil {
		test.Fatal(renameError)
	}
}

func cachedResult[T any](test *testing.T, cache *resultCache, kind int, key string, execute func() T) T {
	test.Helper()
	// Check dynamically so a forced integration run bypasses both reads and writes, including probes.
	if os.Getenv("ADAMIC_GATE_UNCACHED") == "1" {
		cache.misses[kind].Add(1)
		return execute()
	}
	return reusableResult(test, cache, kind, key, execute)
}

// The primitive is tested with isolated directories even during an uncached integration gate.
// Fixture callers always go through cachedResult, which owns the environment bypass.
func reusableResult[T any](test *testing.T, cache *resultCache, kind int, key string, execute func() T) T {
	test.Helper()
	value, _ := cache.locks.LoadOrStore(key, &sync.Mutex{})
	lock, isMutex := value.(*sync.Mutex)
	if !isMutex {
		// Invariant: locks holds only what the LoadOrStore above stores, a *sync.Mutex for every key. This can run
		// on a worker goroutine (TestGateCacheAtomicEvidence), where test.Fatal may not be called.
		panic(fmt.Sprintf("cache lock for %s is a %T", key, value))
	}
	lock.Lock()
	defer lock.Unlock()
	var result T
	if readCachedResult(cache, key, &result) {
		cache.hits[kind].Add(1)
		test.Logf("gate cache %s hit", resultKinds[kind])
		return result
	}
	cache.misses[kind].Add(1)
	test.Logf("gate cache %s miss", resultKinds[kind])
	result = execute()
	// Never publish a result after a harness failure. Failed observations may still be compared by
	// the caller; they remain evidence, and every cached observation is compared again on a hit.
	if !test.Failed() {
		writeCachedResult(test, cache, key, result)
	}
	return result
}

type gateIdentity struct {
	cache       *resultCache
	context     string
	nodeVersion string
	libraries   [3]string // sanitized, release, counted
}

var gateOnce sync.Once
var gate gateIdentity
var gateError error

func identity(test *testing.T) gateIdentity {
	test.Helper()
	gateOnce.Do(func() {
		directory, cacheDirectoryError := os.UserCacheDir()
		if cacheDirectoryError != nil {
			gateError = cacheDirectoryError
			return
		}
		gate.cache = &resultCache{directory: filepath.Join(directory, "adamic", "gate")}
		version, combinedOutputError := toolchain.Command("node", "--version").CombinedOutput()
		if combinedOutputError != nil {
			gateError = fmt.Errorf("node --version: %w: %s", combinedOutputError, version)
			return
		}
		gate.nodeVersion = string(version)
		for index, options := range []native_runtime.Options{{Sanitize: true}, {}, {Count: true}} {
			library, runtimeLibraryError := native_runtime.RuntimeLibrary("", options)
			if runtimeLibraryError != nil {
				gateError = runtimeLibraryError
				return
			}
			gate.libraries[index] = filepath.Base(filepath.Dir(library))
		}
		// The cache holds what these exact checks observed. Editing a harness or oracle runner must
		// invalidate it even when a fixture's generated code happens to remain identical.
		// This lists the whole folder, so a file added or removed there moves the key.
		// Reads paths: go/tests/oracle/*
		files, globError := filepath.Glob("*.go")
		if globError != nil {
			gateError = globError
			return
		}
		files = append(
			files,
			repository+"/go/tests/oracle/node/node.mjs",
			repository+"/go/tests/oracle/node/adamic.mjs",
			repository+"/go/tests/oracle/node/json_decode.mjs",
			repository+"/go/tests/oracle/node/json_encode.mjs",
			repository+"/go/tests/oracle/node/json_types.go",
			repository+"/go/compiler/native/native.go",
			repository+"/go/compiler/native_runtime/library.go",
			repository+"/go/compiler/native_runtime/runtime_request.go",
			repository+"/go/compiler/native_runtime/options.go",
			repository+"/go/internal/leak_check/leakcheck.go",
		)
		parts := []string{"gate-context-v1", runtime.GOOS, runtime.GOARCH, fmt.Sprint(os.Geteuid())}
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			gateError = absolutePathError
			return
		}
		parts = append(parts, root)
		var stack syscall.Rlimit
		if getrlimitError := syscall.Getrlimit(syscall.RLIMIT_STACK, &stack); getrlimitError != nil {
			gateError = getrlimitError
			return
		}
		parts = append(parts, fmt.Sprint(stack.Cur, stack.Max))
		environment := os.Environ()
		sort.Strings(environment)
		for _, variable := range environment {
			if !strings.HasPrefix(variable, "ADAMIC_GATE_UNCACHED=") {
				parts = append(parts, variable)
			}
		}
		for _, file := range files {
			contents, readError := os.ReadFile(file)
			if readError != nil {
				gateError = readError
				return
			}
			parts = append(parts, file, string(contents))
		}
		gate.context = cacheKey(parts...)
	})
	if gateError != nil {
		test.Fatal(gateError)
	}
	return gate
}

// Reuse import declarations already parsed by lowered, keyed by the current source bytes. This
// saves a second type-check solely to discover dependencies; edits still read and hash fresh bytes.
var sourceImports sync.Map

func rememberImports(path string, text string, program *load.Program) []string {
	var imports []string
	for _, file := range program.Files() {
		for _, statement := range file.Statements.Nodes {
			if statement.Kind != ast.KindImportDeclaration && statement.Kind != ast.KindExportDeclaration {
				continue
			}
			specifier := statement.ModuleSpecifier()
			if specifier != nil && strings.HasPrefix(specifier.Text(), ".") {
				imports = append(imports, specifier.Text())
			}
		}
	}
	sourceImports.Store(cacheKey(path, text), imports)
	return imports
}

// sourceIdentity follows the checker's actual import declarations, not a regex over comments or
// strings. All module bytes and relative names participate. Temporary generated entry paths do
// not, so the counter sweep can reuse its observations across test processes.
func sourceIdentity(test *testing.T, path string) string {
	test.Helper()
	root := filepath.Dir(path)
	visited := map[string]bool{}
	var parts []string
	var visit func(string)
	visit = func(path string) {
		absolute, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		if visited[absolute] {
			return
		}
		visited[absolute] = true
		contents, readError := os.ReadFile(absolute)
		if readError != nil {
			test.Fatal(readError)
		}
		relative, relativePathError := filepath.Rel(root, absolute)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		parts = append(parts, relative, string(contents))
		if filepath.Ext(absolute) == ".mjs" {
			return
		}
		value, ok := sourceImports.Load(cacheKey(absolute, string(contents)))
		var imports []string
		if ok {
			remembered, isImports := value.([]string)
			if !isImports {
				test.Fatalf("sourceImports holds a %T for %s, where rememberImports stores []string", value, absolute)
			}
			imports = remembered
		} else {
			program, loadError := load.Load([]string{absolute})
			if loadError != nil {
				test.Fatal(loadError)
			}
			imports = rememberImports(absolute, string(contents), program)
		}
		for _, specifier := range imports {
			visit(filepath.Join(filepath.Dir(absolute), specifier))
		}

	}
	visit(path)
	return cacheKey(parts...)
}

func cachedNode(test *testing.T, path string, execute func() run) run {
	test.Helper()
	given := identity(test)
	source, javascript := "", ""
	if filepath.Ext(path) == ".mjs" {
		contents, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		javascript = string(contents)
	} else {
		source = sourceIdentity(test, path)
	}
	key := nodeResultKey(source, javascript, given.nodeVersion, given.context)
	return cachedResult(test, given.cache, nodeResults, key, func() recordedRun { return record(execute()) }).run()
}

func cachedNative(test *testing.T, program *ir.Program, release bool) nativeResult {
	test.Helper()
	given := identity(test)
	variant := 0
	if release {
		variant = 1
	}
	code := native.C(program)
	key := nativeResultKey(
		code,
		given.libraries[variant],
		given.nodeVersion,
		cacheKey(given.context, fmt.Sprint(variant)),
	)
	return cachedResult(test, given.cache, nativeResults, key, func() nativeResult {
		if release {
			return nativeResult{Run: record(releasedUncached(test, program))}
		}
		result, binary := nativelyUncached(test, program)
		leak := ""
		if result.exitCode == 0 {
			leak = leaksUncached(test, program, binary)
		}
		return nativeResult{record(result), []byte(leak)}
	})
}

// A probe is replayed only after all of its fixture inputs and generated outputs are checked. Its
// callback runs the original protocol, and a failure is never saved as a successful check.
type recordedFile struct {
	Path  []byte
	Value []byte
}

type probeEvidence struct {
	Passed bool
	Runs   []recordedRun
	Leaks  [][]byte
	Files  [][]recordedFile
}

var probeRuns sync.Map // test name -> evidence for input/permission protocols

func rememberRun(test *testing.T, result run) {
	if value, ok := probeRuns.Load(test.Name()); ok {
		evidence, isEvidence := value.(*probeEvidence)
		if !isEvidence {
			test.Fatalf("probeRuns holds a %T for %s, and cacheProbe stores only *probeEvidence", value, test.Name())
		}
		evidence.Runs = append(evidence.Runs, record(result))
	}
}
func rememberLeak(test *testing.T, leak string) {
	if value, ok := probeRuns.Load(test.Name()); ok {
		evidence, isEvidence := value.(*probeEvidence)
		if !isEvidence {
			test.Fatalf("probeRuns holds a %T for %s, and cacheProbe stores only *probeEvidence", value, test.Name())
		}
		evidence.Leaks = append(evidence.Leaks, []byte(leak))
	}
}

// Input fixtures read these directories, as well as their sources. File modes, symlink targets and
// directory names matter as much as contents. Do not hash neighboring .a fixtures: changing one
// unrelated program must not invalidate another fixture's file inputs.
func inputIdentity(test *testing.T) string {
	test.Helper()
	var parts []string
	for _, name := range []string{"reading", "walking"} {
		root := filepath.Join(repository, "go", "tests", "oracle", "testdata", name)
		walkError := filepath.WalkDir(root, func(path string, entry os.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			info, statError := os.Lstat(path)
			if statError != nil {
				return statError
			}
			parts = append(parts, path, fmt.Sprint(info.Mode()))
			if info.Mode()&os.ModeSymlink != 0 {
				target, readLinkError := os.Readlink(path)
				if readLinkError != nil {
					return readLinkError
				}
				parts = append(parts, target)
			} else if !entry.IsDir() {
				contents, readError := os.ReadFile(path)
				if readError != nil {
					return readError
				}
				parts = append(parts, string(contents))
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	return cacheKey(parts...)
}

func cacheProbe(test *testing.T, path string, program *ir.Program, external string, execute func()) {
	test.Helper()
	if os.Getenv("ADAMIC_GATE_UNCACHED") == "1" {
		identity(test).cache.misses[checkedProbes].Add(1)
		execute()
		return
	}
	sourcePath := path
	probedProgram := program
	if probedProgram == nil {
		absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		sourcePath = absolute
		var loweredError error
		probedProgram, loweredError = lowered(test, sourcePath)
		if loweredError != nil {
			test.Fatal(loweredError)
		}
	}
	given := identity(test)
	context := cacheKey(
		given.context,
		test.Name(),
		sourceIdentity(test, sourcePath),
		javascript.JavaScript(probedProgram),
		external,
	)
	key := nativeResultKey(native.C(probedProgram), cacheKey(given.libraries[:]...), given.nodeVersion, context)
	evidence := cachedResult(test, given.cache, checkedProbes, key, func() probeEvidence {
		evidence := &probeEvidence{}
		probeRuns.Store(test.Name(), evidence)
		defer probeRuns.Delete(test.Name())
		execute()
		evidence.Passed = !test.Failed() && !test.Skipped()
		return *evidence
	})
	if !evidence.Passed && !test.Failed() {
		test.Fatal("cached probe did not complete successfully")
	}
}

func TestMain(main *testing.M) {
	status := main.Run()
	// -update-counts' writer: the runtime shards and predicate table measured independent
	// rows; publish their individual files only after every selected test succeeds.
	if *updateCounts && status == 0 {
		if writeCountsError := writeCounts(); writeCountsError != nil {
			// Ignored: status becomes 1 on the next line whatever this print returns, so the run fails either way.
			fmt.Println(writeCountsError)
			status = 1
		}
	}
	if gate.cache != nil {
		for index, kind := range resultKinds {
			// Ignored: the counts are a note for a reader of the log, and the run's status rests on none of them.
			fmt.Printf(
				"gate cache: %s hits=%d misses=%d\n",
				kind,
				gate.cache.hits[index].Load(),
				gate.cache.misses[index].Load(),
			)
		}
	}
	os.Exit(status)
}

// Changing generated C is the lowering-change case: the source and both toolchains stay put.
func TestGateCacheGeneratedC(test *testing.T) {
	test.Parallel()
	cache := &resultCache{directory: test.TempDir()}
	for _, word := range []string{"before", "after"} {
		code := fmt.Sprintf("#include <stdio.h>\nint main(void) { puts(%q); return 0; }\n", word)
		key := nativeResultKey(code, "runtime", "node", "harness")
		result := reusableResult(test, cache, nativeResults, key, func() nativeResult {
			binary := filepath.Join(test.TempDir(), "program")
			if buildError := native.Build(code, binary, native_runtime.Options{}); buildError != nil {
				test.Fatal(buildError)
			}
			return nativeResult{Run: record(execute(test, binary))}
		})
		if string(result.Run.Stdout) != word+"\n" {
			test.Fatalf("changed generated C served stale stdout %q, want %q", result.Run.Stdout, word+"\n")
		}
	}
}

func TestGateCacheToolchains(test *testing.T) {
	test.Parallel()
	for _, dimension := range []string{"runtime", "node", "node runner"} {
		test.Run(dimension, func(test *testing.T) {
			test.Parallel()
			cache := &resultCache{directory: test.TempDir()}
			for _, version := range []string{"old", "new"} {
				library, node := "runtime", "node"
				if dimension == "runtime" {
					library = version
				} else {
					node = version
				}
				key := nativeResultKey("code", library, node, "harness")
				if dimension == "node runner" {
					key = nodeResultKey("source", "javascript", node, "harness")
				}
				result := reusableResult(test, cache, nativeResults, key, func() string { return version })
				if result != version {
					test.Fatalf("%s changed but served %q, want %q", dimension, result, version)
				}
			}
		})
	}
}

func TestGateCacheNodeInputs(test *testing.T) {
	test.Parallel()
	original := nodeResultKey("source", "javascript", "node", "context")
	for _, changed := range []string{
		nodeResultKey("edited", "javascript", "node", "context"),
		nodeResultKey("source", "edited", "node", "context"),
	} {
		if changed == original {
			test.Fatal("Node input change did not invalidate observation")
		}
	}
	directory := test.TempDir()
	entry := filepath.Join(directory, "main.ts")
	dependency := filepath.Join(directory, "part.ts")
	if writeError := os.WriteFile(
		entry,
		[]byte("import { value } from './part.ts';\nconsole.log(value);\n"),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(dependency, []byte("export const value = 'first';\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	before := sourceIdentity(test, entry)
	if writeError := os.WriteFile(dependency, []byte("export const value = 'other';\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if sourceIdentity(test, entry) == before {
		test.Fatal("an imported module changed without invalidating Node's source key")
	}
}

func TestGateCacheAtomicEvidence(test *testing.T) {
	test.Parallel()
	cache := &resultCache{directory: test.TempDir()}
	key := cacheKey("same key")
	want := nativeResult{
		Run:        recordedRun{Stdout: []byte{0, 255, 'x'}, Stderr: []byte{254, 0, 'y'}, ExitCode: 70},
		LeakReport: []byte{255, 0, 'l'},
	}
	var builds atomic.Int64
	var workers sync.WaitGroup
	for range 32 {
		workers.Go(func() {
			got := reusableResult(test, cache, nativeResults, key, func() nativeResult { builds.Add(1); return want })
			if !bytes.Equal(got.Run.Stdout, want.Run.Stdout) ||
				!bytes.Equal(got.Run.Stderr, want.Run.Stderr) ||
				got.Run.ExitCode != 70 ||
				!bytes.Equal(got.LeakReport, want.LeakReport) {
				test.Error("cached evidence lost bytes, exit code or leak report")
			}
		})
	}
	workers.Wait()
	if builds.Load() != 1 {
		test.Fatalf("same key executed %d times, want one", builds.Load())
	}
	// A partial or corrupted entry is a miss, never trusted evidence.
	if writeError := os.WriteFile(
		filepath.Join(cache.directory, key+".json"),
		[]byte(`{"Key":"wrong","Value":null}`),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	reusableResult(test, cache, nativeResults, key, func() nativeResult { builds.Add(1); return want })
	if builds.Load() != 2 {
		test.Fatal("corrupt observation was reused")
	}
	if disagreement(run{stdout: []byte("different")}, want.Run.run()) == "" {
		test.Fatal("replaying evidence suppressed the output comparison")
	}
}

// Not parallel: Setenv changes the process-wide gate bypass.
func TestGateCacheUncached(test *testing.T) {
	test.Setenv("ADAMIC_GATE_UNCACHED", "0")
	cache := &resultCache{directory: test.TempDir()}
	key := cacheKey("forced run")
	cachedResult(test, cache, nativeResults, key, func() string { return "cached" })
	test.Setenv("ADAMIC_GATE_UNCACHED", "1")
	if got := cachedResult(test, cache, nativeResults, key, func() string { return "fresh" }); got != "fresh" {
		test.Fatalf("uncached run reused %q", got)
	}
	test.Setenv("ADAMIC_GATE_UNCACHED", "0")
	if got := cachedResult(
		test,
		cache,
		nativeResults,
		key,
		func() string { test.Fatal("old evidence disappeared"); return "" },
	); got != "cached" {
		test.Fatal("uncached run wrote its results into the cache")
	}
}

func TestGateCacheIncludesTypeTags(test *testing.T) {
	test.Parallel()
	if nativeResultKey(
		"code",
		"runtime",
		"node",
		"context",
	) != cacheKey("adamic-native-result-v1", ir.TypeTagFingerprint(), "code", "runtime", "node", "context") {
		test.Fatal("native result cache omits representation fingerprint")
	}
	if nodeResultKey(
		"source",
		"javascript",
		"node",
		"context",
	) != cacheKey("adamic-node-result-v1", ir.TypeTagFingerprint(), "source", "javascript", "node", "context") {
		test.Fatal("JavaScript result cache omits representation fingerprint")
	}
}
