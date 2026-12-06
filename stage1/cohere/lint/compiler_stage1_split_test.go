package lint

import (
	"bytes"
	"context"

	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/corpus_files"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/tracked"
)

const compilerAgreementFileBuckets = 64
const compilerAgreementRuleGroups = 16
const compilerAgreementFixBuckets = 256
const compilerAgreementCheckerGroups = 32
const compilerAgreementCheckerKey = "compiler/src/compiler/checker.ts"
const compilerAgreementSides = 5

// compilerAgreementFirstSide is the first side with a test. Side 0 was the Go oracle alone, which compared nothing:
// every other side of its owner runs the same owner-keyed oracle and logs its time, so it could never fail on its own
// (#fqvxk72). Its numbers stay unused, so sides 1 to 4 keep their names.
const compilerAgreementFirstSide = 1
const testCompilerAndStage1AgreeShards = (compilerAgreementFileBuckets*compilerAgreementRuleGroups +
	compilerAgreementFixBuckets +
	compilerAgreementCheckerGroups +
	1) * compilerAgreementSides

// Stable file and rule keys, rather than corpus ordinals, keep growing corpora covered.
func compilerAgreementBucket(key string, count int) int {
	hash64 := fnv.New64a()
	_, _ = hash64.Write([]byte(key))
	return int(hash64.Sum64() % uint64(count))
}

type compilerAgreementCase struct {
	path, key, rule string
	// group is a one-based checker side-4 part; zero is an ordinary corpus row.
	group int
	// ordinal is a checker.ts per-rule case's one-based place among its owner's rules, in corpus order; zero is any
	// other row. A split owner side deals each of those rules a part of its own by it (compilerAgreementPart).
	ordinal int
}

var compilerAgreementCorpusMutex sync.Mutex
var compilerAgreementCorpus []compilerAgreementCase

func compilerAgreementCases(test *testing.T) []compilerAgreementCase {
	compilerAgreementCorpusMutex.Lock()
	defer compilerAgreementCorpusMutex.Unlock()
	if compilerAgreementCorpus != nil {
		return compilerAgreementCorpus
	}
	test.Helper()
	source := os.Getenv("ADAMIC_TYPESCRIPT_SOURCE")
	if source == "" {
		test.Skip("set ADAMIC_TYPESCRIPT_SOURCE to pinned v6.0.3")
	}
	rows := corpus_files.Upstream(test, source, compilerCommit, []string{"src/compiler"}, []string{"*.ts", "*.a"})
	upstreamCount := len(rows)
	stage1 := compilerStage1Sources(test, repository)
	generated, absolutePathError := filepath.Abs(".generated/registry.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if compilerRegistryListedOnceError := compilerRegistryListedOnce(
		stage1,
		generated,
	); compilerRegistryListedOnceError != nil {
		test.Fatal(compilerRegistryListedOnceError)
	}
	rows = append(rows, stage1...)
	descriptors := prepareRegistry(test, ".")
	var cases []compilerAgreementCase
	seen := map[string]bool{}
	for index, path := range rows {
		root, prefix := repository, "stage1/"
		if index < upstreamCount {
			root, prefix = source, "compiler/"
		}
		absolute, absolutePathError := filepath.Abs(root)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		relative, relativePathError := filepath.Rel(absolute, path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		key := prefix + filepath.ToSlash(relative)
		for _, descriptor := range descriptors {
			pair := key + "\t" + descriptor.Name
			if seen[pair] {
				test.Fatalf("duplicate file/rule pair %s", pair)
			}
			seen[pair] = true
			cases = append(cases, compilerAgreementCase{path: path, key: key, rule: descriptor.Name})
		}
		// Preserve the combined-rule interaction and full fixed-output comparison.
		cases = append(cases, compilerAgreementCase{path: path, key: key, rule: "all"})
	}
	ordinals := map[int]int{}
	for index := range cases {
		if cases[index].key == compilerAgreementCheckerKey && cases[index].rule != "all" {
			owner := compilerAgreementOwner(cases[index])
			ordinals[owner]++
			cases[index].ordinal = ordinals[owner]
		}
	}
	compilerAgreementCorpus = cases
	return cases
}

// compilerRegistryListedOnce says whether the stage1 sources hold the generated registry exactly once. The registry is
// tracked (#k01pgng), so the walk of stage1's tracked files lists it from a checkout and from a tree's .tracked
// manifest alike. The corpus used to append it itself as well, from when it was untracked, and on landable-17 every
// pair of it was a duplicate (2,348 failing tests). Missing would lose its coverage, and twice is that duplicate.
func compilerRegistryListedOnce(sources []string, registry string) error {
	count := 0
	for _, source := range sources {
		if filepath.Clean(source) == filepath.Clean(registry) {
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("the stage1 sources list the generated registry %s %d times, want once", registry, count)
	}
	return nil
}

func compilerAgreementOwner(agreementCase compilerAgreementCase) int {
	if agreementCase.key == compilerAgreementCheckerKey {
		if agreementCase.rule == "all" || agreementCase.group > 0 {
			return compilerAgreementFileBuckets*compilerAgreementRuleGroups +
				compilerAgreementFixBuckets +
				compilerAgreementCheckerGroups
		}
		// Checker fix output is compared per rule; every selected rule retains its
		// complete diagnostic, proposal, rejection, convergence and fixed-byte checks.
		return compilerAgreementFileBuckets*compilerAgreementRuleGroups +
			compilerAgreementFixBuckets +
			compilerAgreementBucket(agreementCase.rule, compilerAgreementCheckerGroups)
	}
	if agreementCase.rule == "all" {
		return compilerAgreementFileBuckets*compilerAgreementRuleGroups +
			compilerAgreementBucket(agreementCase.key, compilerAgreementFixBuckets)
	}
	return compilerAgreementBucket(agreementCase.key, compilerAgreementFileBuckets)*compilerAgreementRuleGroups +
		compilerAgreementBucket(agreementCase.rule, compilerAgreementRuleGroups)
}

// Bound the whole child process group, including any compilers the child starts.
// The caller defers cancel to release the context after a successful command. The command's context comes with it,
// for child_guard.Capture to end the reads by: its callers read their probe's output through Capture, to its end with
// no WaitDelay deciding when, where exec's copying under a one-second WaitDelay reported exec.ErrWaitDelay whenever
// the reads hadn't reached EOF a second after the child exited, so a probe that had finished could fail, or count a
// part that passed as failed, under load (#n3gk22h's shape). The 90 s deadline ends a hung probe.
func compilerAgreementCommand(name string, arguments ...string) (*exec.Cmd, context.Context, context.CancelFunc) {
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return os.ErrProcessDone
		}
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(killError, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return killError
	}
	return command, timeoutContext, cancel
}

var compilerAgreementInputMutex sync.Mutex
var compilerAgreementFiles []string

func compilerAgreementInputs(test *testing.T, name string, flags []string) build_cache.Inputs {
	compilerAgreementInputMutex.Lock()
	defer compilerAgreementInputMutex.Unlock()
	test.Helper()
	if compilerAgreementFiles == nil {
		// git ls-files --recurse-submodules where the tree has .git, else the same listing, in the same order, from
		// the manifest a Loom runner's unpacked source carries: the key must be one on both. With .git, git reads
		// .gitmodules to recurse into the submodules; without it, the manifest's leftovers are asked of git
		// check-ignore, which reads the .gitignore of every directory above them.
		// Reads: .gitmodules
		// Reads: .gitignore
		// Reads: */.gitignore
		listed, recursiveError := tracked.Recursive(repository)
		if recursiveError != nil {
			test.Fatal(recursiveError)
		}
		var files []string
		for _, path := range listed {
			switch filepath.Ext(path) {
			case ".go", ".ts", ".a", ".c", ".h", ".json", ".mod", ".sum", ".work":
				// Test edits cannot alter production build products, except the
				// oracle and registry overlay inputs included explicitly below.
				if !strings.HasSuffix(path, "_test.go") {
					files = append(files, path)
				}
			}
		}
		files = append(files, "stage1/cohere/lint/.generated")
		compilerAgreementFiles = files
	}
	splitFlags := append(append([]string(nil), flags...), "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
	return build_cache.Inputs{Name: name, Files: compilerAgreementFiles, Flags: splitFlags,
		Toolchain: []string{runtime.Version(), build_cache.CompilerReport("clang"), build_cache.Tool(
			"go",
			"env",
			"GOOS",
			"GOARCH",
			"CGO_ENABLED",
			"GOEXPERIMENT",
			"CC",
			"CXX",
			"CGO_CFLAGS",
			"CGO_LDFLAGS",
		)}}
}

// Each process prepares a product once; Product shares the real build across
// processes by content address. Every filtered shard can prepare its own needs.
type compilerAgreementPreparedProduct struct {
	once sync.Once
	path string
}

var compilerAgreementPreparedProducts sync.Map

func compilerAgreementProduct(test *testing.T, inputs build_cache.Inputs, build func(string) error) string {
	test.Helper()
	stored, _ := compilerAgreementPreparedProducts.LoadOrStore(inputs.Name, &compilerAgreementPreparedProduct{})
	prepared, isPrepared := stored.(*compilerAgreementPreparedProduct)
	if !isPrepared {
		test.Fatalf("product %s is held as %T, not a prepared product", inputs.Name, stored)
	}
	prepared.once.Do(func() { prepared.path = build_cache.Product(test, inputs, build) })
	if prepared.path == "" {
		test.Fatalf("product %s failed preparation", inputs.Name)
	}
	return prepared.path
}

func compilerAgreementLowered(test *testing.T) string {
	test.Helper()
	return compilerAgreementProduct(test, compilerAgreementInputs(
		test,
		"compiler-agreement-lowered",
		[]string{"C and JavaScript", "registered rules"},
	), func(directory string) error {
		program, loadError := load.Load([]string{filepath.Join(packageDirectory, "main.ts")})
		if loadError != nil {
			return loadError
		}
		lowered, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "lint.c"),
			[]byte(native.C(lowered)),
			0o644,
		); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(directory, "lint.mjs"), []byte(javascript.JavaScript(lowered)), 0o644)
	})
}

func compilerAgreementNative(test *testing.T, sanitize bool) string {
	test.Helper()
	options := native_runtime.Options{Sanitize: sanitize, Jobs: 1}
	product := compilerAgreementProduct(test, compilerAgreementInputs(
		test,
		fmt.Sprintf("compiler-agreement-native-%t", sanitize),
		append(native_runtime.Flags(options), "Split=false", "Jobs=1"),
	), func(directory string) error {
		lowered := compilerAgreementLowered(test)
		content, readError := os.ReadFile(filepath.Join(lowered, "lint.c"))
		if readError != nil {
			return readError
		}
		return native.Build(string(content), filepath.Join(directory, "lint"), options)
	})
	return filepath.Join(product, "lint")
}

// This optional unit validates the live union independently of other tests.
func TestCompilerAndStage1Agree_Setup(test *testing.T) {
	test.Parallel()
	started := time.Now()
	cases := compilerAgreementCases(test)
	pairs, fixes, checkerFixes := 0, 0, 0
	counts := make([]int, testCompilerAndStage1AgreeShards/compilerAgreementSides)
	for _, agreementCase := range cases {
		owner := compilerAgreementOwner(agreementCase)
		if owner < 0 || owner >= len(counts) {
			test.Fatalf("bad owner %d", owner)
		}
		counts[owner]++
		if agreementCase.rule == "all" {
			fixes++
		} else {
			pairs++
			if agreementCase.key == compilerAgreementCheckerKey {
				checkerFixes++
			}
		}
	}
	compilerAgreementCheckUnits(test, cases)

	test.Logf(
		"union: %d file/rule pairs exactly once per side; %d full-rule fix cases (%d sanitized, with checker/all in consecutive groups); %d checker per-rule fix cases, each also its own sanitized test; %d numbered shards",
		pairs,
		fixes,
		fixes,
		checkerFixes,
		testCompilerAndStage1AgreeShards,
	)
	test.Logf("TestCompilerAndStage1Agree (enumeration setup): %s", time.Since(started))
}

// Product declarations run in the gate build phase. They use the exact shared
// recipe and key that independent shards prepare through sync.Once. No test
// publishes process-local state that another top-level test requires.
func compilerAgreementMeasureProduct(test *testing.T, prepare func(*testing.T) string) {
	test.Helper()
	started := time.Now()
	_ = prepare(test)
	elapsed := time.Since(started)
	test.Logf("%s: %.3fs cooked=%t", test.Name(), elapsed.Seconds(), elapsed >= 60*time.Second)
}

func TestProduct_CompilerAgreementSanitizedNative(test *testing.T) {
	test.Parallel()
	compilerAgreementMeasureProduct(test, func(test *testing.T) string {
		binary := compilerAgreementNative(test, true)
		requireLintExecutable(test, binary)
		return binary
	})
}

func TestProduct_CompilerAgreementReleaseNative(test *testing.T) {
	test.Parallel()
	compilerAgreementMeasureProduct(test, func(test *testing.T) string {
		binary := compilerAgreementNative(test, false)
		requireLintExecutable(test, binary)
		return binary
	})
}

type compilerAgreementOracleAnswer struct {
	mutex    sync.Mutex
	output   []byte
	duration time.Duration
}

var compilerAgreementOracleMutex sync.Mutex
var compilerAgreementOracleAnswers = map[int]*compilerAgreementOracleAnswer{}

// compilerAgreementCheckerAllOwner is checker.ts's combined-rule owner: the whole file under every rule, which every
// side runs in consecutive parts of the rules (compilerAgreementCheckerSideGroups), never as one case.
const compilerAgreementCheckerAllOwner = compilerAgreementFileBuckets*compilerAgreementRuleGroups +
	compilerAgreementFixBuckets +
	compilerAgreementCheckerGroups

// compilerAgreementOracle is the Go oracle's answer for an owner's rows, run once per process for an owner and shared
// by its sides.
func compilerAgreementOracle(test *testing.T, owner int, path string) execution {
	compilerAgreementOracleMutex.Lock()
	answer := compilerAgreementOracleAnswers[owner]
	if answer == nil {
		answer = &compilerAgreementOracleAnswer{}
		compilerAgreementOracleAnswers[owner] = answer
	}
	compilerAgreementOracleMutex.Unlock()
	answer.mutex.Lock()
	defer answer.mutex.Unlock()
	if answer.output == nil {
		run := execute(test, "", lintGoOracleProduct(test), "--manifest", path)
		answer.output, answer.duration = run.output, run.duration
	}
	return execution{output: answer.output, duration: answer.duration}
}

// compilerAgreementCheckerAllOwned is the checker.ts combined-rule owner's rows in the corpus, before any side expands
// them into its parts.
func compilerAgreementCheckerAllOwned(test *testing.T) []compilerAgreementCase {
	test.Helper()
	var owned []compilerAgreementCase
	for _, agreementCase := range compilerAgreementCases(test) {
		if compilerAgreementOwner(agreementCase) == compilerAgreementCheckerAllOwner {
			owned = append(owned, agreementCase)
		}
	}
	return owned
}

// compilerAgreementShardPlantedRule is the rule whose checker.ts case the numbered shards' probe plants a disagreement
// in, on side 1. Its owner's side 1 must stay a numbered shard: no-debugger's, 6471, is split into its rules
// (compilerAgreementSplit), and no-sparse-arrays is its owner's one rule.
const compilerAgreementShardPlantedRule = "no-sparse-arrays"

func compilerAgreementShard(test *testing.T, shard int) {
	test.Helper()
	if os.Getenv("ADAMIC_COMPILER_AGREEMENT_PROBE") == "1" {
		agreementCase := compilerAgreementCase{
			key:  compilerAgreementCheckerKey,
			rule: compilerAgreementShardPlantedRule,
		}
		target := compilerAgreementOwner(agreementCase)*compilerAgreementSides + 1
		want, got := []byte("case 0\nfixed\tunchanged\n"), []byte("case 0\nfixed\tunchanged\n")
		if shard == target {
			got = []byte("case 0\nfixed\tdisagreement\n")
		}
		compilerAgreementCompare(test, got, want)
		return
	}
	owner, side := shard/compilerAgreementSides, shard%compilerAgreementSides
	if side < compilerAgreementFirstSide {
		test.Fatalf("shard %d is side %d, which has no test", shard, side)
	}
	compilerAgreementUnitRun(test, owner, side, shard)
}

// compilerAgreementSubShard is part of a split owner side's sub-shards (compilerAgreementSplit): the cases
// compilerAgreementPart deals to part, compared as a numbered shard compares its own.
func compilerAgreementSubShard(test *testing.T, shard, part int) {
	test.Helper()
	owner, side := shard/compilerAgreementSides, shard%compilerAgreementSides
	if part < 0 || part >= compilerAgreementSplitParts(owner, side) {
		test.Fatalf("shard %d part %d is no split owner side's sub-shard", shard, part)
	}
	if owner == compilerAgreementCheckerAllOwner && side == 4 {
		got, want := compilerAgreementCheckerGroupRun(test, part, compilerAgreementNative(test, true))
		compilerAgreementCompare(test, got.output, want.output)
		return
	}
	unit := compilerAgreementSubUnit(shard, part)
	if os.Getenv("ADAMIC_COMPILER_AGREEMENT_PROBE") == "1" {
		want, got := []byte("case 0\nfixed\tunchanged\n"), []byte("case 0\nfixed\tunchanged\n")
		if unit == compilerAgreementUnit(compilerAgreementSubShardPlanted(test, owner), side) {
			got = []byte("case 0\nfixed\tdisagreement\n")
		}
		compilerAgreementCompare(test, got, want)
		return
	}
	compilerAgreementUnitRun(test, owner, side, unit)
}

// compilerAgreementUnitRun compares one unit's cases at one side with the Go oracle's answer for them: a numbered
// shard's unit is its number, and a sub-shard's is compilerAgreementSubUnit's.
func compilerAgreementUnitRun(test *testing.T, owner, side, unit int) {
	test.Helper()
	cases := compilerAgreementCases(test)
	// Checker/all's part is a case only once its side expands the corpus's one row (compilerAgreementSideCases).
	if owner == compilerAgreementCheckerAllOwner {
		cases = compilerAgreementSideCases(test, cases, side)
	}
	var rows []string
	for _, agreementCase := range cases {
		if compilerAgreementUnit(agreementCase, side) == unit {
			rows = append(rows, agreementCase.path+"\t"+agreementCase.rule)
		}
	}
	if len(rows) == 0 {
		test.Log("empty stable bucket")
		return
	}
	path := manifest(test, rows)
	setupStarted := time.Now()
	_ = lintGoOracleProduct(test)
	var module string
	var binary string
	if side == 1 {
		module = filepath.Join(compilerAgreementLowered(test), "lint.mjs")
	}
	if side == 3 || side == 4 {
		binary = compilerAgreementNative(test, side == 4)
	}
	test.Logf("preparation: %.3fs", time.Since(setupStarted).Seconds())
	// Own work is logged, not asserted: every child runs under execute's test_guard budget and ceiling,
	// so a hang is bounded there and by Loom's 90 s unit kill. A panic here would end the whole package.
	workStarted := time.Now()
	defer func() { test.Logf("own work: %.3fs", time.Since(workStarted).Seconds()) }()
	// A numbered shard's sides share their owner's answer; a sub-shard's rows are its own.
	key := owner
	if unit >= testCompilerAndStage1AgreeShards {
		key = unit
	}
	want := compilerAgreementOracle(test, key, path)
	var got execution
	switch side {
	case 1:
		runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle/node.mjs"))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		got = execute(test, "", "node", "--disable-warning=ExperimentalWarning", runner, module, "--manifest", path)
	case 2:
		runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle/node.mjs"))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		got = execute(
			test,
			"",
			"node",
			"--disable-warning=ExperimentalWarning",
			runner,
			filepath.Join(packageDirectory, "main.ts"),
			"--manifest",
			path,
		)
	case 3, 4:
		got = execute(test, "", binary, "--manifest", path)
	}
	compilerAgreementCompare(test, got.output, want.output)
	test.Logf("side %d: %s, oracle %s, %d cases", side, got.duration, want.duration, len(rows))
}

func TestCompilerAndStage1Agree_001(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 1)
}

func TestCompilerAndStage1Agree_002(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 2)
}

func TestCompilerAndStage1Agree_003(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 3)
}

func TestCompilerAndStage1Agree_004(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 4)
}

func TestCompilerAndStage1Agree_006(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 6)
}

func TestCompilerAndStage1Agree_007(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 7)
}

func TestCompilerAndStage1Agree_008(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 8)
}

func TestCompilerAndStage1Agree_009(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 9)
}

func TestCompilerAndStage1Agree_011(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 11)
}

func TestCompilerAndStage1Agree_012(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 12)
}

func TestCompilerAndStage1Agree_013(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 13)
}

func TestCompilerAndStage1Agree_014(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 14)
}

func TestCompilerAndStage1Agree_016(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 16)
}

func TestCompilerAndStage1Agree_017(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 17)
}

func TestCompilerAndStage1Agree_018(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 18)
}

func TestCompilerAndStage1Agree_019(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 19)
}

func TestCompilerAndStage1Agree_021(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 21)
}

func TestCompilerAndStage1Agree_022(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 22)
}

func TestCompilerAndStage1Agree_023(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 23)
}

func TestCompilerAndStage1Agree_024(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 24)
}

func TestCompilerAndStage1Agree_026(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 26)
}

func TestCompilerAndStage1Agree_027(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 27)
}

func TestCompilerAndStage1Agree_028(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 28)
}

func TestCompilerAndStage1Agree_029(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 29)
}

func TestCompilerAndStage1Agree_031(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 31)
}

func TestCompilerAndStage1Agree_032(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 32)
}

func TestCompilerAndStage1Agree_033(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 33)
}

func TestCompilerAndStage1Agree_034(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 34)
}

func TestCompilerAndStage1Agree_036(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 36)
}

func TestCompilerAndStage1Agree_037(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 37)
}

func TestCompilerAndStage1Agree_038(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 38)
}

func TestCompilerAndStage1Agree_039(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 39)
}

func TestCompilerAndStage1Agree_041(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 41)
}

func TestCompilerAndStage1Agree_042(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 42)
}

func TestCompilerAndStage1Agree_043(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 43)
}

func TestCompilerAndStage1Agree_044(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 44)
}

func TestCompilerAndStage1Agree_046(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 46)
}

func TestCompilerAndStage1Agree_047(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 47)
}

func TestCompilerAndStage1Agree_048(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 48)
}

func TestCompilerAndStage1Agree_049(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 49)
}

func TestCompilerAndStage1Agree_051(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 51)
}

func TestCompilerAndStage1Agree_052(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 52)
}

func TestCompilerAndStage1Agree_053(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 53)
}

func TestCompilerAndStage1Agree_054(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 54)
}

func TestCompilerAndStage1Agree_056(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 56)
}

func TestCompilerAndStage1Agree_057(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 57)
}

func TestCompilerAndStage1Agree_058(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 58)
}

func TestCompilerAndStage1Agree_059(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 59)
}

func TestCompilerAndStage1Agree_061(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 61)
}

func TestCompilerAndStage1Agree_062(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 62)
}

func TestCompilerAndStage1Agree_063(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 63)
}

func TestCompilerAndStage1Agree_064(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 64)
}

func TestCompilerAndStage1Agree_066(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 66)
}

func TestCompilerAndStage1Agree_067(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 67)
}

func TestCompilerAndStage1Agree_068(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 68)
}

func TestCompilerAndStage1Agree_069(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 69)
}

func TestCompilerAndStage1Agree_071(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 71)
}

func TestCompilerAndStage1Agree_072(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 72)
}

func TestCompilerAndStage1Agree_073(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 73)
}

func TestCompilerAndStage1Agree_074(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 74)
}

func TestCompilerAndStage1Agree_076(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 76)
}

func TestCompilerAndStage1Agree_077(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 77)
}

func TestCompilerAndStage1Agree_078(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 78)
}

func TestCompilerAndStage1Agree_079(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 79)
}

func TestCompilerAndStage1Agree_081(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 81)
}

func TestCompilerAndStage1Agree_082(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 82)
}

func TestCompilerAndStage1Agree_083(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 83)
}

func TestCompilerAndStage1Agree_084(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 84)
}

func TestCompilerAndStage1Agree_086(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 86)
}

func TestCompilerAndStage1Agree_087(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 87)
}

func TestCompilerAndStage1Agree_088(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 88)
}

func TestCompilerAndStage1Agree_089(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 89)
}

func TestCompilerAndStage1Agree_091(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 91)
}

func TestCompilerAndStage1Agree_092(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 92)
}

func TestCompilerAndStage1Agree_093(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 93)
}

func TestCompilerAndStage1Agree_094(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 94)
}

func TestCompilerAndStage1Agree_096(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 96)
}

func TestCompilerAndStage1Agree_097(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 97)
}

func TestCompilerAndStage1Agree_098(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 98)
}

func TestCompilerAndStage1Agree_099(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 99)
}

func TestCompilerAndStage1Agree_101(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 101)
}

func TestCompilerAndStage1Agree_102(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 102)
}

func TestCompilerAndStage1Agree_103(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 103)
}

func TestCompilerAndStage1Agree_104(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 104)
}

func TestCompilerAndStage1Agree_106(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 106)
}

func TestCompilerAndStage1Agree_107(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 107)
}

func TestCompilerAndStage1Agree_108(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 108)
}

func TestCompilerAndStage1Agree_109(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 109)
}

func TestCompilerAndStage1Agree_111(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 111)
}

func TestCompilerAndStage1Agree_112(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 112)
}

func TestCompilerAndStage1Agree_113(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 113)
}

func TestCompilerAndStage1Agree_114(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 114)
}

func TestCompilerAndStage1Agree_116(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 116)
}

func TestCompilerAndStage1Agree_117(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 117)
}

func TestCompilerAndStage1Agree_118(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 118)
}

func TestCompilerAndStage1Agree_119(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 119)
}

func TestCompilerAndStage1Agree_121(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 121)
}

func TestCompilerAndStage1Agree_122(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 122)
}

func TestCompilerAndStage1Agree_123(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 123)
}

func TestCompilerAndStage1Agree_124(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 124)
}

func TestCompilerAndStage1Agree_126(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 126)
}

func TestCompilerAndStage1Agree_127(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 127)
}

func TestCompilerAndStage1Agree_128(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 128)
}

func TestCompilerAndStage1Agree_129(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 129)
}

func TestCompilerAndStage1Agree_131(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 131)
}

func TestCompilerAndStage1Agree_132(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 132)
}

func TestCompilerAndStage1Agree_133(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 133)
}

func TestCompilerAndStage1Agree_134(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 134)
}

func TestCompilerAndStage1Agree_136(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 136)
}

func TestCompilerAndStage1Agree_137(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 137)
}

func TestCompilerAndStage1Agree_138(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 138)
}

func TestCompilerAndStage1Agree_139(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 139)
}

func TestCompilerAndStage1Agree_141(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 141)
}

func TestCompilerAndStage1Agree_142(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 142)
}

func TestCompilerAndStage1Agree_143(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 143)
}

func TestCompilerAndStage1Agree_144(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 144)
}

func TestCompilerAndStage1Agree_146(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 146)
}

func TestCompilerAndStage1Agree_147(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 147)
}

func TestCompilerAndStage1Agree_148(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 148)
}

func TestCompilerAndStage1Agree_149(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 149)
}

func TestCompilerAndStage1Agree_151(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 151)
}

func TestCompilerAndStage1Agree_152(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 152)
}

func TestCompilerAndStage1Agree_153(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 153)
}

func TestCompilerAndStage1Agree_154(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 154)
}

func TestCompilerAndStage1Agree_156(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 156)
}

func TestCompilerAndStage1Agree_157(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 157)
}

func TestCompilerAndStage1Agree_158(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 158)
}

func TestCompilerAndStage1Agree_159(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 159)
}

func TestCompilerAndStage1Agree_161(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 161)
}

func TestCompilerAndStage1Agree_162(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 162)
}

func TestCompilerAndStage1Agree_163(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 163)
}

func TestCompilerAndStage1Agree_164(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 164)
}

func TestCompilerAndStage1Agree_166(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 166)
}

func TestCompilerAndStage1Agree_167(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 167)
}

func TestCompilerAndStage1Agree_168(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 168)
}

func TestCompilerAndStage1Agree_169(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 169)
}

func TestCompilerAndStage1Agree_171(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 171)
}

func TestCompilerAndStage1Agree_172(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 172)
}

func TestCompilerAndStage1Agree_173(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 173)
}

func TestCompilerAndStage1Agree_174(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 174)
}

func TestCompilerAndStage1Agree_176(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 176)
}

func TestCompilerAndStage1Agree_177(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 177)
}

func TestCompilerAndStage1Agree_178(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 178)
}

func TestCompilerAndStage1Agree_179(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 179)
}

func TestCompilerAndStage1Agree_181(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 181)
}

func TestCompilerAndStage1Agree_182(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 182)
}

func TestCompilerAndStage1Agree_183(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 183)
}

func TestCompilerAndStage1Agree_184(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 184)
}

func TestCompilerAndStage1Agree_186(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 186)
}

func TestCompilerAndStage1Agree_187(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 187)
}

func TestCompilerAndStage1Agree_188(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 188)
}

func TestCompilerAndStage1Agree_189(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 189)
}

func TestCompilerAndStage1Agree_191(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 191)
}

func TestCompilerAndStage1Agree_192(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 192)
}

func TestCompilerAndStage1Agree_193(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 193)
}

func TestCompilerAndStage1Agree_194(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 194)
}

func TestCompilerAndStage1Agree_196(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 196)
}

func TestCompilerAndStage1Agree_197(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 197)
}

func TestCompilerAndStage1Agree_198(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 198)
}

func TestCompilerAndStage1Agree_199(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 199)
}

func TestCompilerAndStage1Agree_201(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 201)
}

func TestCompilerAndStage1Agree_202(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 202)
}

func TestCompilerAndStage1Agree_203(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 203)
}

func TestCompilerAndStage1Agree_204(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 204)
}

func TestCompilerAndStage1Agree_206(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 206)
}

func TestCompilerAndStage1Agree_207(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 207)
}

func TestCompilerAndStage1Agree_208(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 208)
}

func TestCompilerAndStage1Agree_209(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 209)
}

func TestCompilerAndStage1Agree_211(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 211)
}

func TestCompilerAndStage1Agree_212(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 212)
}

func TestCompilerAndStage1Agree_213(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 213)
}

func TestCompilerAndStage1Agree_214(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 214)
}

func TestCompilerAndStage1Agree_216(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 216)
}

func TestCompilerAndStage1Agree_217(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 217)
}

func TestCompilerAndStage1Agree_218(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 218)
}

func TestCompilerAndStage1Agree_219(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 219)
}

func TestCompilerAndStage1Agree_221(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 221)
}

func TestCompilerAndStage1Agree_222(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 222)
}

func TestCompilerAndStage1Agree_223(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 223)
}

func TestCompilerAndStage1Agree_224(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 224)
}

func TestCompilerAndStage1Agree_226(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 226)
}

func TestCompilerAndStage1Agree_227(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 227)
}

func TestCompilerAndStage1Agree_228(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 228)
}

func TestCompilerAndStage1Agree_229(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 229)
}

func TestCompilerAndStage1Agree_231(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 231)
}

func TestCompilerAndStage1Agree_232(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 232)
}

func TestCompilerAndStage1Agree_233(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 233)
}

func TestCompilerAndStage1Agree_234(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 234)
}

func TestCompilerAndStage1Agree_236(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 236)
}

func TestCompilerAndStage1Agree_237(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 237)
}

func TestCompilerAndStage1Agree_238(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 238)
}

func TestCompilerAndStage1Agree_239(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 239)
}

func TestCompilerAndStage1Agree_241(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 241)
}

func TestCompilerAndStage1Agree_242(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 242)
}

func TestCompilerAndStage1Agree_243(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 243)
}

func TestCompilerAndStage1Agree_244(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 244)
}

func TestCompilerAndStage1Agree_246(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 246)
}

func TestCompilerAndStage1Agree_247(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 247)
}

func TestCompilerAndStage1Agree_248(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 248)
}

func TestCompilerAndStage1Agree_249(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 249)
}

func TestCompilerAndStage1Agree_251(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 251)
}

func TestCompilerAndStage1Agree_252(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 252)
}

func TestCompilerAndStage1Agree_253(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 253)
}

func TestCompilerAndStage1Agree_254(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 254)
}

func TestCompilerAndStage1Agree_256(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 256)
}

func TestCompilerAndStage1Agree_257(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 257)
}

func TestCompilerAndStage1Agree_258(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 258)
}

func TestCompilerAndStage1Agree_259(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 259)
}

func TestCompilerAndStage1Agree_261(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 261)
}

func TestCompilerAndStage1Agree_262(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 262)
}

func TestCompilerAndStage1Agree_263(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 263)
}

func TestCompilerAndStage1Agree_264(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 264)
}

func TestCompilerAndStage1Agree_266(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 266)
}

func TestCompilerAndStage1Agree_267(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 267)
}

func TestCompilerAndStage1Agree_268(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 268)
}

func TestCompilerAndStage1Agree_269(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 269)
}

func TestCompilerAndStage1Agree_271(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 271)
}

func TestCompilerAndStage1Agree_272(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 272)
}

func TestCompilerAndStage1Agree_273(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 273)
}

func TestCompilerAndStage1Agree_274(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 274)
}

func TestCompilerAndStage1Agree_276(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 276)
}

func TestCompilerAndStage1Agree_277(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 277)
}

func TestCompilerAndStage1Agree_278(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 278)
}

func TestCompilerAndStage1Agree_279(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 279)
}

func TestCompilerAndStage1Agree_281(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 281)
}

func TestCompilerAndStage1Agree_282(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 282)
}

func TestCompilerAndStage1Agree_283(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 283)
}

func TestCompilerAndStage1Agree_284(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 284)
}

func TestCompilerAndStage1Agree_286(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 286)
}

func TestCompilerAndStage1Agree_287(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 287)
}

func TestCompilerAndStage1Agree_288(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 288)
}

func TestCompilerAndStage1Agree_289(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 289)
}

func TestCompilerAndStage1Agree_291(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 291)
}

func TestCompilerAndStage1Agree_292(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 292)
}

func TestCompilerAndStage1Agree_293(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 293)
}

func TestCompilerAndStage1Agree_294(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 294)
}

func TestCompilerAndStage1Agree_296(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 296)
}

func TestCompilerAndStage1Agree_297(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 297)
}

func TestCompilerAndStage1Agree_298(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 298)
}

func TestCompilerAndStage1Agree_299(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 299)
}

func TestCompilerAndStage1Agree_301(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 301)
}

func TestCompilerAndStage1Agree_302(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 302)
}

func TestCompilerAndStage1Agree_303(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 303)
}

func TestCompilerAndStage1Agree_304(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 304)
}

func TestCompilerAndStage1Agree_306(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 306)
}

func TestCompilerAndStage1Agree_307(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 307)
}

func TestCompilerAndStage1Agree_308(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 308)
}

func TestCompilerAndStage1Agree_309(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 309)
}

func TestCompilerAndStage1Agree_311(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 311)
}

func TestCompilerAndStage1Agree_312(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 312)
}

func TestCompilerAndStage1Agree_313(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 313)
}

func TestCompilerAndStage1Agree_314(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 314)
}

func TestCompilerAndStage1Agree_316(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 316)
}

func TestCompilerAndStage1Agree_317(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 317)
}

func TestCompilerAndStage1Agree_318(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 318)
}

func TestCompilerAndStage1Agree_319(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 319)
}

func TestCompilerAndStage1Agree_321(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 321)
}

func TestCompilerAndStage1Agree_322(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 322)
}

func TestCompilerAndStage1Agree_323(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 323)
}

func TestCompilerAndStage1Agree_324(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 324)
}

func TestCompilerAndStage1Agree_326(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 326)
}

func TestCompilerAndStage1Agree_327(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 327)
}

func TestCompilerAndStage1Agree_328(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 328)
}

func TestCompilerAndStage1Agree_329(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 329)
}

func TestCompilerAndStage1Agree_331(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 331)
}

func TestCompilerAndStage1Agree_332(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 332)
}

func TestCompilerAndStage1Agree_333(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 333)
}

func TestCompilerAndStage1Agree_334(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 334)
}

func TestCompilerAndStage1Agree_336(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 336)
}

func TestCompilerAndStage1Agree_337(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 337)
}

func TestCompilerAndStage1Agree_338(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 338)
}

func TestCompilerAndStage1Agree_339(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 339)
}

func TestCompilerAndStage1Agree_341(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 341)
}

func TestCompilerAndStage1Agree_342(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 342)
}

func TestCompilerAndStage1Agree_343(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 343)
}

func TestCompilerAndStage1Agree_344(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 344)
}

func TestCompilerAndStage1Agree_346(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 346)
}

func TestCompilerAndStage1Agree_347(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 347)
}

func TestCompilerAndStage1Agree_348(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 348)
}

func TestCompilerAndStage1Agree_349(test *testing.T) {
	test.Parallel()
	compilerAgreementShard(test, 349)
}

func compilerAgreementCompare(test *testing.T, got, want []byte) {
	test.Helper()
	if diff := difference(got, want); diff != "" {
		test.Fatal(diff)
	}
}

func TestCompilerAndStage1AgreePlantedDisagreement(test *testing.T) {
	test.Parallel()
	agreementCase := compilerAgreementCase{key: compilerAgreementCheckerKey, rule: compilerAgreementShardPlantedRule}
	target := compilerAgreementOwner(agreementCase)*compilerAgreementSides + 1
	// A split side has no numbered wrapper, so the run below would select no test and pass for nothing.
	if parts := compilerAgreementSplitParts(compilerAgreementOwner(agreementCase), 1); parts > 0 {
		test.Fatalf(
			"planted rule %s's side-1 shard %d is split into %d parts: plant in a rule whose isn't",
			agreementCase.rule,
			target,
			parts,
		)
	}
	failures := 0
	for _, shard := range []int{target - 1, target, target + 1} {
		name := fmt.Sprintf("TestCompilerAndStage1Agree_%03d", shard)
		command, commandContext, cancel := compilerAgreementCommand(
			os.Args[0],
			"-test.run=^"+name+"$",
			"-test.timeout=90s",
			"-test.v",
		)
		command.Env = append(os.Environ(), "ADAMIC_COMPILER_AGREEMENT_PROBE=1")
		stdout, stderr, captureError := child_guard.Capture(commandContext, command)
		output := append(stdout, stderr...)
		cancel()
		if shard == target {
			if captureError == nil ||
				bytes.Count(output, []byte("--- FAIL:")) != 1 ||
				!bytes.Contains(output, []byte("--- FAIL: "+name)) {
				test.Fatalf("planted disagreement not caught exactly once: %s", output)
			}
			failures++
		} else if captureError != nil {
			test.Fatalf("unaffected shard failed: %s", output)
		}
	}
	if failures != 1 {
		test.Fatalf("caught by %d shards", failures)
	}
	test.Logf("planted fixed-output disagreement caught only by TestCompilerAndStage1Agree_%03d", target)
}
