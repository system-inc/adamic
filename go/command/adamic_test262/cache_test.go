package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestCacheKeyDimensions(test *testing.T) {
	test.Parallel()
	for _, kind := range []string{"node", "native"} {
		count := 4
		if kind == "node" {
			count = 5
		}
		for dimension := 0; dimension < count; dimension++ {
			cache := &resultCache{directory: test.TempDir()}
			for _, version := range []string{"old", "new"} {
				parts := []string{"code", "tool", "command", "context", "adaptation"}
				parts[dimension] = version
				key := nativeResultKey(parts[0], parts[1], parts[2], parts[3])
				if kind == "node" {
					key = nodeResultKey(parts[0], parts[1], parts[4], parts[2], parts[3])
				}
				result := cache.reuse(key, func() (execution, bool) { return execution{Stdout: version}, true })
				if result.Stdout != version {
					test.Fatalf("%s dimension %d changed but served %q", kind, dimension, result.Stdout)
				}
			}
		}
	}
	if cacheKey("ab", "c") == cacheKey("a", "bc") {
		test.Fatal("key boundaries lost")
	}
}

func TestCacheAtomicBytes(test *testing.T) {
	test.Parallel()
	cache := &resultCache{directory: test.TempDir()}
	want := execution{
		Stdout: string([]byte{0, 255, 'x'}),
		Stderr: string([]byte{254, 0, 'y'}),
		Exit:   -1,
		Signal: "aborted",
	}
	var calls atomic.Int64
	var workers sync.WaitGroup
	for range 16 {
		workers.Go(func() {
			got := cache.reuse("same", func() (execution, bool) { calls.Add(1); return want, true })
			if !reflect.DeepEqual(got, want) {
				test.Error("cache lost execution bytes or status")
			}
		})
	}
	workers.Wait()
	if calls.Load() != 1 {
		test.Fatalf("executed %d times", calls.Load())
	}
	if writeError := os.WriteFile(
		filepath.Join(cache.directory, "same.json"),
		[]byte(`{"Key":"same","Digest":"wrong","Value":{}}`),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	cache.reuse("same", func() (execution, bool) { calls.Add(1); return want, true })
	if calls.Load() != 2 {
		test.Fatal("corrupt evidence reused")
	}
}

func TestCacheBypass(test *testing.T) {
	test.Parallel()
	cache := &resultCache{directory: test.TempDir()}
	cache.observe("same", func() (execution, bool) { return execution{Stdout: "cached"}, true })
	cache.bypass = true
	got := cache.observe("same", func() (execution, bool) { return execution{Stdout: "fresh"}, true })
	if got.Stdout != "fresh" {
		test.Fatal("bypass reused evidence")
	}
	cache.bypass = false
	got = cache.observe("same", func() (execution, bool) { test.Fatal("cache missing"); return execution{}, true })
	if got.Stdout != "cached" {
		test.Fatal("bypass wrote evidence")
	}
	for _, result := range []execution{{TimedOut: true, Exit: -1}, {Exit: -1}} {
		for range 2 {
			cache.observe("transient", func() (execution, bool) { return result, true })
		}
		if _, statError := os.Stat(filepath.Join(cache.directory, "transient.json")); !os.IsNotExist(statError) {
			test.Fatal("transient failure cached")
		}
	}
}

func TestParallelCachedMatchesSerial(test *testing.T) {
	test.Parallel()
	engine, prepareError := prepare(test, "testdata/mini", test.TempDir())
	if prepareError != nil {
		test.Fatal(prepareError)
	}
	engine.cache = &resultCache{directory: test.TempDir()}
	// Prime the passed program, then prove that the uncached serial run
	// executes it again instead of consuming that observation.
	text, readError := os.ReadFile("testdata/mini/test/pass/pad.js")
	if readError != nil {
		test.Fatal(readError)
	}
	if got := engine.attempt(classify("pass/pad.js", string(text), false)); got.Kind != outcomePass {
		test.Fatal(got)
	}
	engine.cache.bypass = true
	engine.profile = newRunProfile()
	var serialLog bytes.Buffer
	engine.log = &serialLog
	engine.jobs = 1
	serial, runFilterError := engine.runFilter("", 0, false)
	if runFilterError != nil {
		test.Fatal(runFilterError)
	}
	if serial.Pass == 0 || serial.Refused == 0 || serial.Skipped == 0 || serial.Fail == 0 || serial.Crashed == 0 {
		test.Fatalf("fixture lacks verdict coverage: %+v", serial)
	}
	assertFreshCacheProfile(test, engine.profile)
	document := reportDocument{Filters: []filterReport{serial}}
	var serialJson bytes.Buffer
	var serialTable bytes.Buffer
	if writeJsonError := writeJson(&serialJson, document); writeJsonError != nil {
		test.Fatal(writeJsonError)
	}
	if printError := printTables(&serialTable, document); printError != nil {
		test.Fatal(printError)
	}
	engine.cache.bypass = false
	engine.jobs = 4
	engine.inProcess = true
	for round := 0; round < 2; round++ {
		engine.profile = newRunProfile()
		var log bytes.Buffer
		var encoded bytes.Buffer
		var table bytes.Buffer
		engine.log = &log
		parallel, runFilterError := engine.runFilter("", 0, false)
		if runFilterError != nil {
			test.Fatal(runFilterError)
		}
		if round == 1 {
			hit := false
			for _, testCase := range engine.profile.Tests {
				for _, phase := range testCase.Phases {
					if phase.Stage == "node" && phase.Hit {
						hit = true
					}
				}
			}
			if !hit {
				test.Fatal("cached parallel run did not reuse Node observations")
			}
		}
		document.Filters = []filterReport{parallel}
		if writeJsonError := writeJson(&encoded, document); writeJsonError != nil {
			test.Fatal(writeJsonError)
		}
		if printError := printTables(&table, document); printError != nil {
			test.Fatal(printError)
		}
		if !bytes.Equal(serialJson.Bytes(), encoded.Bytes()) ||
			!bytes.Equal(serialTable.Bytes(), table.Bytes()) ||
			!bytes.Equal(serialLog.Bytes(), log.Bytes()) {
			test.Fatalf("round %d differs:\nserial=%s\nparallel=%s", round, serialJson.Bytes(), encoded.Bytes())
		}
	}
	// The limit selects the same attempted files before workers are scheduled.
	engine.jobs = 1
	var log bytes.Buffer
	engine.log = &log
	limited, runFilterError := engine.runFilter("", 1, false)
	if runFilterError != nil {
		test.Fatal(runFilterError)
	}
	engine.jobs = 4
	parallel, runFilterError := engine.runFilter("", 1, false)
	if runFilterError != nil {
		test.Fatal(runFilterError)
	}
	if !reflect.DeepEqual(limited, parallel) {
		test.Fatal("parallel limit selected different tests")
	}
}

func TestOrderedProgress(test *testing.T) {
	test.Parallel()
	corpus := test.TempDir()
	directory := filepath.Join(corpus, "test")
	if createDirectoryError := os.MkdirAll(directory, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	skipped, readError := os.ReadFile("testdata/mini/test/skip/negative.js")
	if readError != nil {
		test.Fatal(readError)
	}
	for index := 0; index < 50; index++ {
		if writeError := os.WriteFile(
			filepath.Join(directory, fmt.Sprintf("%02d.js", index)),
			skipped,
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
	}
	passed, readError := os.ReadFile("testdata/mini/test/pass/pad.js")
	if readError != nil {
		test.Fatal(readError)
	}
	if writeError := os.WriteFile(filepath.Join(directory, "50.js"), passed, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	engine, prepareError := prepare(test, corpus, test.TempDir())
	if prepareError != nil {
		test.Fatal(prepareError)
	}
	engine.inProcess = true
	engine.jobs = 4
	var log bytes.Buffer
	engine.log = &log
	report, runFilterError := engine.runFilter("", 0, false)
	if runFilterError != nil {
		test.Fatal(runFilterError)
	}
	want := " 50/51 pass=0 fail=0 refused=0 crashed=0 skipped=50\n 51/51 pass=1 fail=0 refused=0 crashed=0 skipped=50\n"
	if log.String() != want || report.Pass != 1 || report.Skipped != 50 {
		test.Fatalf("ordered progress: %q, want %q", log.String(), want)
	}
}

func TestUnavailableCacheStillRuns(test *testing.T) {
	test.Parallel()
	engine, prepareError := prepare(test, "testdata/mini", test.TempDir())
	if prepareError != nil {
		test.Fatal(prepareError)
	}
	path := filepath.Join(test.TempDir(), "not-a-directory")
	if writeError := os.WriteFile(path, []byte("file"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	engine.cache = &resultCache{directory: path}
	source, readError := os.ReadFile("testdata/mini/test/pass/pad.js")
	if readError != nil {
		test.Fatal(readError)
	}
	result := engine.attempt(classify("pass/pad.js", string(source), false))
	if result.Kind != outcomePass {
		test.Fatalf("unavailable result cache changed verdict: %+v", result)
	}
}

func TestImportedInputsRunFresh(test *testing.T) {
	test.Parallel()
	engine, prepareError := prepare(test, "testdata/mini", test.TempDir())
	if prepareError != nil {
		test.Fatal(prepareError)
	}
	engine.cache = &resultCache{directory: test.TempDir()}
	input := filepath.Join(test.TempDir(), "input")
	source := fmt.Sprintf(
		"import { readTextFile } from 'adamic';\nconst value = readTextFile(%q);\nif (value.outcome === 'Success' && value.text === 'after') { throw new Error('changed'); }\n",
		input,
	)
	inputTest := classify("input.js", source, false)
	var reasons []string
	for _, word := range []string{"before", "after"} {
		if writeError := os.WriteFile(input, []byte(word), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		result := engine.attempt(inputTest)
		if result.Kind != outcomeFail {
			test.Fatalf("Node cannot import the native runtime; want fail, got %+v", result)
		}
		reasons = append(reasons, result.Reason)
	}
	if reasons[0] == reasons[1] {
		test.Fatalf("mutable imported input served stale native observation: %v", reasons)
	}
}

func TestCompilerCacheProgram(test *testing.T) {
	test.Parallel()
	cache := &resultCache{directory: test.TempDir()}
	path := filepath.Join(test.TempDir(), "program.a")
	for _, word := range []string{"before", "after"} {
		source := program(fmt.Sprintf("console.log(%q);", word))
		if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		key := compilerResultKey(source, "compiler", path, "context")
		compiled := cache.reuse(key, func() (execution, bool) {
			value := compileInProcess(path)
			if value.Exit != 0 {
				test.Fatal(value.Stderr)
			}
			return value, true
		})
		binary := filepath.Join(test.TempDir(), "program")
		if buildError := native.Build(compiled.Stdout, binary, native_runtime.Options{}); buildError != nil {
			test.Fatal(buildError)
		}
		result := runCommand(hangLimit, nil, binary)
		if result.Stdout != word+"\n" {
			test.Fatalf("changed compiler program served %q, want %q", result.Stdout, word+"\n")
		}
	}
	for dimension := 0; dimension < 4; dimension++ {
		cache := &resultCache{directory: test.TempDir()}
		for _, version := range []string{"old", "new"} {
			parts := []string{"source", "compiler", "command", "context"}
			parts[dimension] = version
			result := cache.reuse(
				compilerResultKey(parts[0], parts[1], parts[2], parts[3]),
				func() (execution, bool) { return execution{Stdout: version}, true },
			)
			if result.Stdout != version {
				test.Fatalf("compiler key dimension %d served stale output", dimension)
			}
		}
	}
	if !dependentProgram("/// <reference path='external.d.ts' />\nconst x = 1;") {
		test.Fatal("reference dependency treated as closed")
	}
}

func TestCompilerCacheAcrossScratchDirectories(test *testing.T) {
	test.Parallel()
	engine, prepareError := prepare(test, "testdata/mini", test.TempDir())
	if prepareError != nil {
		test.Fatal(prepareError)
	}
	engine.cache = &resultCache{directory: test.TempDir()}
	engine.compiler = &compilerWorker{}
	defer engine.compiler.close()
	source, readError := os.ReadFile("testdata/mini/test/pass/pad.js")
	if readError != nil {
		test.Fatal(readError)
	}
	padTest := classify("pass/pad.js", string(source), false)
	if result := engine.attempt(padTest); result.Kind != outcomePass {
		test.Fatalf("priming C cache: %+v", result)
	}
	other := *engine
	other.work = test.TempDir()
	other.adamic = filepath.Join(other.work, "not-used-by-worker")
	other.compiler = &compilerWorker{}
	defer other.compiler.close()
	if result := other.attempt(padTest); result.Kind != outcomePass || other.compiler.command != nil {
		test.Fatalf("worker C cache missed when only scratch compiler path changed: %+v", result)
	}
	other.cache.bypass = true
	if result := other.attempt(padTest); result.Kind != outcomePass || other.compiler.command == nil {
		test.Fatalf("bypassed worker reused C cache: %+v", result)
	}
}

func TestCacheBypassPreservesIdentity(test *testing.T) {
	test.Parallel()
	tools, resolveToolsError := resolveTools()
	if resolveToolsError != nil {
		test.Fatal(resolveToolsError)
	}
	before, versionBefore, contextBefore, prepareCacheError := prepareCache("../../..", tools)
	if prepareCacheError != nil {
		test.Fatal(prepareCacheError)
	}
	before.bypass = false
	after, versionAfter, contextAfter, prepareCacheError := prepareCache("../../..", tools)
	if prepareCacheError != nil {
		test.Fatal(prepareCacheError)
	}
	after.bypass = true
	if contextBefore != contextAfter || before.nodeContext != after.nodeContext {
		test.Fatalf("cache bypass changed identity: context_equal=%t node_equal=%t",
			contextBefore == contextAfter, before.nodeContext == after.nodeContext)
	}
	if before.directory != after.directory || versionBefore != versionAfter {
		test.Fatal("cache bypass changed directory or Node version")
	}
	before.directory = test.TempDir()
	after.directory = before.directory
	before.observe("identity", func() (execution, bool) { return execution{Stdout: "cached"}, true })
	if got := after.observe(
		"identity",
		func() (execution, bool) { return execution{Stdout: "fresh"}, true },
	); got.Stdout != "fresh" {
		test.Fatal("bypass reused identity observation")
	}
	if got := before.observe(
		"identity",
		func() (execution, bool) { test.Fatal("cache identity observation missing"); return execution{}, true },
	); got.Stdout != "cached" {
		test.Fatal("bypass changed identity observation")
	}
}

// runnerContext runs this binary's TestRunnerLocationHelper standing in directory, as the runner of
// the checkout at root, under environment, and returns the compiler, native and Node contexts it
// derived. A child process, because the working directory and environment are the process's own.
func runnerContext(test *testing.T, directory string, root string, environment []string) string {
	test.Helper()
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	command := exec.Command(executable, "-test.run=^TestRunnerLocationHelper$")
	command.Dir = directory
	command.Env = append(append([]string{}, environment...),
		"PWD="+directory, "ADAMIC_TEST262_CONTEXT_HELPER=1", "ADAMIC_TEST262_CONTEXT_ROOT="+root)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("helper: %v: %s", combinedOutputError, output)
	}
	return string(output)
}

// The same tree checked out at two paths of different depth keys the same observations. A runner
// standing elsewhere in the tree, where a relative -root or -work names other files, does not.
func TestContextIgnoresCheckoutLocation(test *testing.T) {
	test.Parallel()
	scratch := test.TempDir()
	var packages []string
	for _, checkout := range []string{"a/adamic", "bb/cc/adamic"} {
		directory := filepath.Join(scratch, filepath.FromSlash(checkout), "command", "adamic_test262")
		if createDirectoryError := os.MkdirAll(directory, 0o700); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		packages = append(packages, directory)
	}
	environment := os.Environ()
	first := runnerContext(test, packages[0], "../../..", environment)
	second := runnerContext(test, packages[1], "../../..", environment)
	if first != second {
		test.Fatalf("moving the checkout changed the context: %s vs %s", first, second)
	}
	root := filepath.Join(scratch, "a", "adamic")
	if runnerContext(test, root, ".", environment) == first {
		test.Fatal("a runner standing elsewhere in the checkout reused the package's context")
	}
}

// A variable no child reads leaves the context alone; one that changes what Node prints does not.
func TestContextEnvironment(test *testing.T) {
	test.Parallel()
	directory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		test.Fatal(workingDirectoryError)
	}
	var environment []string
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if name != "HOME" && name != "TZ" && name != "ADAMIC_JUNK" {
			environment = append(environment, variable)
		}
	}
	plain := runnerContext(
		test,
		directory,
		"../../..",
		append(append([]string{}, environment...), "HOME="+test.TempDir()),
	)
	junk := runnerContext(
		test,
		directory,
		"../../..",
		append(append([]string{}, environment...), "HOME="+test.TempDir(), "ADAMIC_JUNK=1"),
	)
	if plain != junk {
		test.Fatalf("an unrelated variable and HOME changed the context: %s vs %s", plain, junk)
	}
	// Node's context alone: a time zone changes what Node's Date prints, so Node's observations must not be reused.
	zoned := runnerContext(
		test,
		directory,
		"../../..",
		append(append([]string{}, environment...), "HOME="+test.TempDir(), "TZ=Pacific/Kiritimati"),
	)
	if strings.Fields(zoned)[1] == strings.Fields(plain)[1] {
		test.Fatal("a time zone, which changes Node's Date output, reused Node's context")
	}
}

// Every variable resultEnvironment names is keyed when it's set, even to nothing, and none when none is: the context
// and childEnvironment both read through keyedEnvironment, so a name that went missing from what it keys would be a
// variable children see and the key doesn't name.
func TestEveryResultVariableIsKeyed(test *testing.T) {
	test.Parallel()
	if keyed := keyedEnvironment(func(string) (string, bool) { return "", false }); len(keyed) != 0 {
		test.Fatalf("nothing set keyed %q", keyed)
	}
	seen := map[string]bool{}
	for _, name := range append(append([]string{}, resultEnvironment...), passedEnvironment...) {
		if seen[name] {
			test.Errorf("%s is named twice", name)
		}
		seen[name] = true
	}
	for _, name := range resultEnvironment {
		keyed := keyedEnvironment(func(wanted string) (string, bool) { return "", wanted == name })
		if !reflect.DeepEqual(keyed, []string{name + "="}) {
			test.Errorf("%s set to nothing keyed %q", name, keyed)
		}
	}
}

// A child runs with what the key names and passedEnvironment's, then the engine's own settings, and nothing else of
// the runner's environment: a variable the key doesn't name can't change an observation a hit replays. The child here
// is env itself, run as clang, the native program and Node are. Mutant: runCommandWithLimit back on os.Environ, and
// ADAMIC_JUNK reaches the child.
// Not parallel: sets the runner's environment through test.Setenv.
func TestChildrenSeeOnlyWhatTheKeyNames(test *testing.T) {
	test.Setenv("ADAMIC_JUNK", "1")
	test.Setenv("TZ", "Pacific/Kiritimati")
	allowed := map[string]bool{"ADAMIC_ENGINE_SETTING": true}
	for _, name := range append(append([]string{}, resultEnvironment...), passedEnvironment...) {
		allowed[name] = true
	}
	result := runCommand(time.Minute, []string{"ADAMIC_ENGINE_SETTING=1"}, "/usr/bin/env")
	if result.Exit != 0 {
		test.Fatalf("env: exit %d: %s", result.Exit, result.Stderr)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(result.Stdout), "\n") {
		name, _, _ := strings.Cut(line, "=")
		seen[name] = true
		if !allowed[name] {
			test.Errorf("a child saw %s, which the key doesn't name", name)
		}
	}
	for _, name := range []string{"TZ", "ADAMIC_ENGINE_SETTING"} {
		if !seen[name] {
			test.Errorf("a child didn't see %s", name)
		}
	}
}

func TestCacheBypassProcessDefault(test *testing.T) {
	test.Parallel()
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	for _, value := range []string{"0", "1"} {
		command := exec.Command(executable, "-test.run=^TestCacheBypassProcessDefaultHelper$")
		command.Env = append(os.Environ(), "ADAMIC_TEST262_CACHE_BYPASS_HELPER=1", "ADAMIC_GATE_UNCACHED="+value)
		output, combinedOutputError := command.CombinedOutput()
		if combinedOutputError != nil {
			test.Fatalf("process default %s: %v: %s", value, combinedOutputError, output)
		}
	}
}

func TestCacheBypassProcessDefaultHelper(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_TEST262_CACHE_BYPASS_HELPER") != "1" {
		return
	}
	tools, resolveToolsError := resolveTools()
	if resolveToolsError != nil {
		test.Fatal(resolveToolsError)
	}
	cache, _, _, prepareCacheError := prepareCache("../../..", tools)
	if prepareCacheError != nil {
		test.Fatal(prepareCacheError)
	}
	want := os.Getenv("ADAMIC_GATE_UNCACHED") == "1"
	if cache.bypass != want {
		test.Fatalf("process default bypass=%t want %t", cache.bypass, want)
	}
	// This is a dedicated child process, not a change to the package's environment.
	next := "1"
	if want {
		next = "0"
	}
	if setenvError := os.Setenv("ADAMIC_GATE_UNCACHED", next); setenvError != nil {
		test.Fatal(setenvError)
	}
	cache.directory = test.TempDir()
	calls := 0
	for range 2 {
		cache.observe("default", func() (execution, bool) { calls++; return execution{}, true })
	}
	expected := 1
	if want {
		expected = 2
	}
	if calls != expected {
		test.Fatalf("runner default changed with environment: %d executions want %d", calls, expected)
	}
}
