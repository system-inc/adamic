package lint

import (
	"bytes"
	"context"
	"encoding/json"

	"fmt"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/lint/oracles"
	"hash/fnv"
	"os"

	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

const testRulesAgreeShards = 16
const rulesAgreeKill = 90 * time.Second

type rulesAgreeProducts struct {
	directory, oracle, binary, module string
	rows                              []string
	assignments                       [][]int
}

var rulesAgreeSetupOnce sync.Once
var rulesAgreeReady *rulesAgreeProducts

var rulesAgreeOnce sync.Once
var rulesAgreeLowerOnce sync.Once
var rulesAgreeNativeOnce sync.Once
var rulesAgreePrepared *rulesAgreeProducts
var rulesAgreeLoweredDirectory, rulesAgreeBinaryDirectory string
var rulesAgreeBuildInputs build_cache.Inputs

// Hash production sources and embedded inputs, including the port's generated
// registry and compiler dependencies. Test moves and captured test corpora are
// not inputs to lowering and must not turn a warm fetch into a cold rebuild.
func rulesAgreeSourceInputs(test *testing.T) []string {
	test.Helper()
	// Reads: cohere
	// Reads: stage1/*.a
	// Reads: stage1/*.ts
	// Reads: stage1/typescript/parser/grammar.ts
	// Reads: stage1/typescript/parser/jsx.ts
	// Reads: stage1/typescript/parser/lookahead.ts
	// Reads: stage1/typescript/parser/nodes.ts
	// Reads: stage1/typescript/parser/parser.ts
	// Reads: stage1/typescript/parser/statements.ts
	// Reads: stage1/typescript/scanner/characters.ts
	// Reads: stage1/typescript/scanner/scanner.ts
	// Reads: stage1/typescript/scanner/tokens.ts
	// Reads: internal/load/prelude.d.ts
	// Reads: internal/native_runtime/c/*.[ch]
	return rulesAgreeSourceInputsAt(test, filepath.Clean(repository))
}

func rulesAgreeSourceInputsAt(test *testing.T, root string) []string {
	test.Helper()
	files := []string{"go.mod", "go.work"}
	for _, directory := range []string{"internal", "bridge", "stage1/typescript", "stage1/cohere/lint", "cohere"} {
		walkError := filepath.WalkDir(filepath.Join(
			root,
			directory,
		), func(path string, entry os.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			name := entry.Name()
			if entry.IsDir() {
				if name == ".git" ||
					name == "testdata" ||
					name == "performance" ||
					name == "evidence" ||
					lintRuleSubdirectory(path) {
					return filepath.SkipDir
				}
				return nil
			}
			if name == ".git" || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			switch filepath.Ext(name) {
			case ".go", ".a", ".ts", ".json", ".c", ".h", ".inc", ".mod", ".sum":
				relative, relativePathError := filepath.Rel(root, path)
				if relativePathError != nil {
					return relativePathError
				}
				files = append(files, filepath.ToSlash(relative))
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	sort.Strings(files)
	return files
}

// Protect the warm-fetch contract: test-only moves preserve the key, while
// actual port, registry, lowering, and embedded runtime edits invalidate it.
func TestRulesAgreeLoweringCacheKey(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for _, directory := range []string{"internal", "bridge", "stage1/typescript", "stage1/cohere/lint", "cohere"} {
		if createDirectoryError := os.MkdirAll(filepath.Join(root, directory), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	sources := []string{
		"go.mod",
		"go.work",
		"stage1/cohere/lint/main.a",
		"stage1/cohere/lint/rules/probe/rule.ts",
		"stage1/cohere/lint/.generated/registry.ts",
		"stage1/cohere/lint/rules/probe/rule.json",
		"internal/lower/lower.go",
		"internal/native_runtime/c/heap.h",
		"internal/load/prelude.d.ts",
		"cohere/libraries/typescript_go/tsc/checker.go",
	}
	write := func(name, content string) {
		path := filepath.Join(root, name)
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, name := range sources {
		write(name, "original")
	}
	key := func() string {
		result, keyError := build_cache.Key(root, build_cache.Inputs{
			Name:      "lowering-cache-proof",
			Files:     rulesAgreeSourceInputsAt(test, root),
			Flags:     []string{"default lowering"},
			Toolchain: []string{runtime.Version()},
		})
		if keyError != nil {
			test.Fatal(keyError)
		}
		return result
	}
	original := key()
	write("internal/lower/new_shards_test.go", "package lower // a moved test")
	write("stage1/cohere/lint/new_shards_test.go", "package lint // a moved test")
	if key() != original {
		test.Fatal("test-only moves invalidated the lowered product")
	}
	// A rule's evidence, validation and completion notes are not its sources: their churn keeps the key (#s57yq6y).
	write("stage1/cohere/lint/rules/probe/evidence/report-mutant.json", "{}")
	write("stage1/cohere/lint/rules/probe/validation/run.json", "{}")
	write("stage1/cohere/lint/rules/probe/evidence-completion/notes.json", "{}")
	if key() != original {
		test.Fatal("a rule's evidence, validation or completion notes invalidated the lowered product")
	}
	for _, name := range sources {
		write(name, "changed")
		if key() == original {
			test.Fatalf("lowering input %s did not invalidate the product", name)
		}
		write(name, "original")
	}
	write("stage1/cohere/lint/new_module.a", "new production source")
	if key() == original {
		test.Fatal("new port source did not invalidate the product")
	}
}

func rulesAgreeLowered(test *testing.T) string {
	test.Helper()
	rulesAgreeLowerOnce.Do(func() {
		directory := packageDirectory
		prepareRegistry(test, directory)
		inputs := build_cache.Inputs{
			Name:  "lint-rules-agree-lowered",
			Files: rulesAgreeSourceInputs(test),
			Flags: []string{
				"load.Load: default checker mode",
				"lower.Lower: default options",
				"native.C",
				"javascript.JavaScript",
			},
			Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
		}
		rulesAgreeBuildInputs = inputs
		rulesAgreeLoweredDirectory = build_cache.Product(test, inputs, func(output string) error {
			phase := time.Now()
			program, loadError := load.Load([]string{filepath.Join(directory, "main.ts")})
			if loadError != nil {
				return loadError
			}
			test.Logf("rules load: %.3fs", time.Since(phase).Seconds())
			phase = time.Now()
			result, lowerError := lower.Lower(context.Background(), program)
			if lowerError != nil {
				return lowerError
			}
			test.Logf("rules lower: %.3fs", time.Since(phase).Seconds())
			phase = time.Now()
			if writeError := os.WriteFile(
				filepath.Join(output, "lint.c"),
				[]byte(native.C(result)),
				0o644,
			); writeError != nil {
				return writeError
			}
			test.Logf("rules native emit: %.3fs", time.Since(phase).Seconds())
			phase = time.Now()
			defer func() { test.Logf("rules JavaScript emit: %.3fs", time.Since(phase).Seconds()) }()
			return os.WriteFile(filepath.Join(output, "lint.mjs"), []byte(javascript.JavaScript(result)), 0o644)
		})

	})
	if rulesAgreeLoweredDirectory == "" {
		test.Fatal("lowered setup did not complete")
	}
	return rulesAgreeLoweredDirectory
}

func rulesAgreeNative(test *testing.T) string {
	test.Helper()
	lowered := rulesAgreeLowered(test)
	rulesAgreeNativeOnce.Do(func() {
		inputs := rulesAgreeBuildInputs
		inputs.Name = "lint-rules-agree-native-sanitized"
		inputs.Flags = append(native_runtime.Flags(native_runtime.Options{Sanitize: true, Split: true, Jobs: 4}),
			"Split=true", "Jobs=4",
			"ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
		inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
		rulesAgreeBinaryDirectory = build_cache.Product(test, inputs, func(output string) error {
			source, readError := os.ReadFile(filepath.Join(lowered, "lint.c"))
			if readError != nil {
				return readError
			}
			started := time.Now()
			defer func() { test.Logf("rules clang: %.3fs", time.Since(started).Seconds()) }()
			return native.Build(
				string(source),
				filepath.Join(output, "scanner"),
				native_runtime.Options{Sanitize: true, Split: true, Jobs: 4},
			)
		})

	})
	if rulesAgreeBinaryDirectory == "" {
		test.Fatal("native setup did not complete")
	}
	return rulesAgreeBinaryDirectory
}

func rulesAgreeCapture(test *testing.T) string { test.Helper(); return oracles.RulesAgreeCapture(test) }

func rulesAgreeCorpus(test *testing.T) *rulesAgreeProducts {
	test.Helper()
	rulesAgreeOnce.Do(func() {
		directory := packageDirectory
		oracle := lintGoOracleProduct(test)
		corpus, temporaryDirectoryError := os.MkdirTemp(sharedDirectory, "rules-agree-")
		if temporaryDirectoryError != nil {
			test.Fatal(temporaryDirectoryError)
		}
		var rows []string
		for index, row := range generated(test) {
			fields := strings.SplitN(row, "\t", 2)
			source, readError := os.ReadFile(fields[0])
			if readError != nil {
				test.Fatal(readError)
			}
			path := filepath.Join(corpus, fmt.Sprintf("generated-%03d", index), filepath.Base(fields[0]))
			if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			if writeError := os.WriteFile(path, source, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			if len(fields) == 2 {
				path += "\t" + fields[1]
			}
			rows = append(rows, path)
		}
		captureDirectory := rulesAgreeCapture(test)
		data, readError := os.ReadFile(filepath.Join(captureDirectory, "rows.json"))
		if readError != nil {
			test.Fatal(readError)
		}
		var captured []string
		if decodeError := json.Unmarshal(data, &captured); decodeError != nil {
			test.Fatal(decodeError)
		}
		for _, row := range captured {
			fields := strings.SplitN(row, "\t", 2)
			rows = append(rows, filepath.Join(captureDirectory, fields[0])+"\t"+fields[1])
		}

		assignments := rulesAgreeAssignments(test, rows)
		rulesAgreePrepared = &rulesAgreeProducts{
			directory:   directory,
			oracle:      oracle,
			rows:        rows,
			assignments: assignments,
		}
	})
	if rulesAgreePrepared == nil {
		test.Fatal("corpus setup did not complete")
	}
	return rulesAgreePrepared
}

// Shared setup has no deadline; Loom still covers the whole unit.
// Filtered single-shard runs use this same preparation path and persistent cache.
func rulesAgreeSetup(test *testing.T) *rulesAgreeProducts {
	test.Helper()
	if path := os.Getenv("ADAMIC_RULES_AGREE_PROBE"); path != "" {
		return rulesAgreeProbeProducts(test, path)
	}
	rulesAgreeSetupOnce.Do(func() {
		started := time.Now()
		var corpus *rulesAgreeProducts
		var binary string
		var lowered string
		var workers sync.WaitGroup
		workers.Add(2)
		go func() {
			defer workers.Done()
			lowered = rulesAgreeLowered(test)
			binary = rulesAgreeNative(test)
		}()
		go func() {
			defer workers.Done()
			corpus = rulesAgreeCorpus(test)
		}()
		workers.Wait()
		if test.Failed() || corpus == nil {
			test.Fatal("RulesAgree preparation failed")
		}
		ready := *corpus
		ready.binary = filepath.Join(binary, "scanner")
		ready.module = filepath.Join(lowered, "lint.mjs")
		rulesAgreeReady = &ready
		test.Logf("TestRulesAgree_Setup: %.3fs", time.Since(started).Seconds())
	})
	if rulesAgreeReady == nil {
		test.Fatal("shared RulesAgree setup did not complete")
	}
	return rulesAgreeReady
}

// The hash includes source, fixture basename, and all options. Temporary
// capture roots and corpus ordering never affect assignment.
func rulesAgreeAssignments(test *testing.T, rows []string) [][]int {
	test.Helper()
	assignments := make([][]int, testRulesAgreeShards)
	for index, row := range rows {
		fields := strings.SplitN(row, "\t", 2)
		source, readError := os.ReadFile(fields[0])
		if readError != nil {
			test.Fatal(readError)
		}
		hash := fnv.New64a()
		fmt.Fprintf(hash, "%q\n%q\n", filepath.Base(fields[0]), source)
		if len(fields) == 2 {
			fmt.Fprintf(hash, "%q", fields[1])
		}
		shard := int(hash.Sum64() % testRulesAgreeShards)
		assignments[shard] = append(assignments[shard], index)
	}
	return assignments
}

func rulesAgreeRunShard(test *testing.T, shard int) {
	test.Helper()
	products := rulesAgreeSetup(test)
	started := time.Now()
	deadline := time.AfterFunc(
		rulesAgreeKill,
		func() { panic(fmt.Sprintf("%s cooked: over budget at 90s; split smaller", test.Name())) },
	)
	defer deadline.Stop()
	defer func() {
		test.Logf(
			"shard-%03d: %.3fs cooked=%t cases=%d",
			shard,
			time.Since(started).Seconds(),
			time.Since(started) >= 60*time.Second,
			len(products.assignments[shard]),
		)
	}()
	var rows []string
	for _, index := range products.assignments[shard] {
		row := products.rows[index]
		if strings.HasSuffix(row, "\tunsupported-recovery") {
			checkRecoveryRefusal(test, products.oracle, products.binary, products.directory, row)
		} else if libraryFileGapRow(test, row) {
			// `GAPS.md` 7: Go decides this case from TypeScript's lib files, which the port cannot read until
			// #cz46zfk, and TestRequireTypeSuffixWaitsForLibraryFiles holds it to the gap.
			test.Logf("GAPS.md 7, until #cz46zfk: passing over %s", row)
		} else {
			rows = append(rows, row)
		}
	}
	if len(rows) > 0 {
		compareWithJavaScript(
			test,
			products.oracle,
			products.binary,
			products.directory,
			manifest(test, recoveryRows(test, products.oracle, rows)),
			products.module,
		)
	}
	if time.Since(started) >= 60*time.Second {
		test.Fatal("cooked: shard over 60s budget; split smaller")
	}
}

func TestRulesAgreeUnion(test *testing.T) {
	test.Parallel()
	started := time.Now()
	products := rulesAgreeCorpus(test)
	test.Logf("union (setup corpus): %.3fs", time.Since(started).Seconds())
	started = time.Now()
	defer func() { test.Logf("union (own work): %.3fs", time.Since(started).Seconds()) }()
	functions := []func(*testing.T){
		TestRulesAgree_000,
		TestRulesAgree_001,
		TestRulesAgree_002,
		TestRulesAgree_003,
		TestRulesAgree_004,
		TestRulesAgree_005,
		TestRulesAgree_006,
		TestRulesAgree_007,
		TestRulesAgree_008,
		TestRulesAgree_009,
		TestRulesAgree_010,
		TestRulesAgree_011,
		TestRulesAgree_012,
		TestRulesAgree_013,
		TestRulesAgree_014,
		TestRulesAgree_015,
	}
	if len(functions) != testRulesAgreeShards || len(products.assignments) != testRulesAgreeShards {
		test.Fatal("shard enumeration differs from const")
	}
	seen := make([]int, len(products.rows))
	for _, indices := range products.assignments {
		for _, index := range indices {
			seen[index]++
		}
	}
	for index, count := range seen {
		if count != 1 {
			test.Fatalf("case %d covered %d times", index, count)
		}
	}
	if len(seen) == 0 {
		test.Fatal("empty live corpus")
	}
	test.Logf("union: %d cases, each exactly once, %d top-level shards", len(seen), testRulesAgreeShards)
}

// Probe children run the ordinary shard selection and comparator on one real
// corpus case. The original hash still assigns it to exactly one owner.
type rulesAgreeProbe struct {
	Directory, Oracle, Binary, Module string
	Rows                              []string
}

func rulesAgreeProbeProducts(test *testing.T, path string) *rulesAgreeProducts {
	test.Helper()
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	var probe rulesAgreeProbe
	if decodeError := json.Unmarshal(data, &probe); decodeError != nil {
		test.Fatal(decodeError)
	}
	return &rulesAgreeProducts{
		directory:   probe.Directory,
		oracle:      probe.Oracle,
		binary:      probe.Binary,
		module:      probe.Module,
		rows:        probe.Rows,
		assignments: rulesAgreeAssignments(test, probe.Rows),
	}
}

func TestRulesAgreePlantedFailure(test *testing.T) {
	test.Parallel()
	products := rulesAgreeSetup(test)
	started := time.Now()
	defer func() { test.Logf("planted failure (own work): %.3fs", time.Since(started).Seconds()) }()
	planted := -1
	for index, row := range products.rows {
		if !strings.HasSuffix(row, "\tunsupported-recovery") && !libraryFileGapRow(test, row) {
			planted = index
			break
		}
	}
	if planted < 0 {
		test.Fatal("no supported case to plant")
	}
	data, readError := os.ReadFile(products.module)
	if readError != nil {
		test.Fatal(readError)
	}
	module := filepath.Join(test.TempDir(), "planted.mjs")
	marker := "planted RulesAgree disagreement"
	if writeError := os.WriteFile(
		module,
		append(data, []byte(fmt.Sprintf("\nconsole.log(%q);\n", marker))...),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	data, encodeError := json.Marshal(
		rulesAgreeProbe{products.directory, products.oracle, products.binary, module, []string{products.rows[planted]}},
	)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	path := filepath.Join(test.TempDir(), "products.json")
	if writeError := os.WriteFile(path, data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	caught, owner := 0, -1
	for shard := 0; shard < testRulesAgreeShards; shard++ {
		name := fmt.Sprintf("TestRulesAgree_%03d", shard)
		timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		command := dotARenameChild(timeoutContext, "-test.run=^"+name+"$", "-test.v", "-test.timeout=10s")
		command.Env = append(os.Environ(), "ADAMIC_RULES_AGREE_PROBE="+path)
		// Read through child_guard.Capture for dotARenameChild's reason, stdout then stderr.
		stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
		output := append(stdout, stderr...)
		expired := timeoutContext.Err()
		cancel()
		if expired != nil {
			test.Fatalf("%s probe timed out: %v\n%s", name, expired, output)
		}
		if captureError != nil {
			if bytes.Count(output, []byte("--- FAIL: "+name)) != 1 ||
				!bytes.Contains(output, []byte("emitted JavaScript:")) ||
				!bytes.Contains(output, []byte(marker)) {
				test.Fatalf("wrong planted failure in %s: %v\n%s", name, captureError, output)
			}
			caught++
			owner = shard
		}
	}
	if caught != 1 {
		test.Fatalf("planted failure caught %d times", caught)
	}
	test.Logf("planted output disagreement: case %d caught exactly once by TestRulesAgree_%03d", planted, owner)
}

func TestRulesAgree_000(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 0)
}
func TestRulesAgree_001(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 1)
}
func TestRulesAgree_002(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 2)
}
func TestRulesAgree_003(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 3)
}
func TestRulesAgree_004(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 4)
}
func TestRulesAgree_005(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 5)
}
func TestRulesAgree_006(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 6)
}
func TestRulesAgree_007(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 7)
}
func TestRulesAgree_008(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 8)
}
func TestRulesAgree_009(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 9)
}
func TestRulesAgree_010(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 10)
}
func TestRulesAgree_011(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 11)
}
func TestRulesAgree_012(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 12)
}
func TestRulesAgree_013(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 13)
}
func TestRulesAgree_014(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 14)
}
func TestRulesAgree_015(test *testing.T) {
	test.Parallel()
	rulesAgreeRunShard(test, 15)
}
