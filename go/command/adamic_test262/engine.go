package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// engine owns one checkout's compiler, keyed runtime archive and observation cache. Each worker
// owns a compiler process; tests are classified and their observations reduced in serial order.
type engine struct {
	// Tests may supply their declared archive; commands select the runtime per source.
	runtimeLibrary   func(string, native_runtime.Options) (string, error)
	test262          string
	work             string
	adamic           string
	include          string
	log              io.Writer
	adapt            bool
	jobs             int
	runtimeKey       string
	cache            *resultCache
	nodeVersion      string
	context          string
	nodeContext      string
	compiler         *compilerWorker
	tools            runnerTools
	inProcess        bool
	compilerIdentity string
	profile          *runProfile
	worker           int
	fallback         *compilerFallback
	buildAdamic      adamicBuilder
}

func (mainEngine *engine) runFilter(filter string, limit int, classifyOnly bool) (filterReport, error) {
	files, listTestsError := listTests(mainEngine.test262, filter)
	if listTestsError != nil {
		return filterReport{}, listTestsError
	}
	report := filterReport{Path: filter}
	attempted := 0
	tests := make([]classified, len(files))
	results := make([]result, len(files))
	ready := make([]chan struct{}, len(files))
	indices := make([]int, 0, len(files))
	for index, file := range files {
		source, readError := os.ReadFile(file)
		if readError != nil {
			return report, readError
		}
		relative, relativePathError := filepath.Rel(filepath.Join(mainEngine.test262, "test"), file)
		if relativePathError != nil {
			relative = file
		}
		relative = filepath.ToSlash(relative)
		test := classify(relative, string(source), mainEngine.adapt)
		tests[index] = test
		ready[index] = make(chan struct{})
		if test.Skip != "" {
			results[index] = result{Path: relative, Directory: test.Directory, Kind: outcomeSkipped, Reason: test.Skip}
			close(ready[index])
		} else if classifyOnly || (limit > 0 && attempted >= limit) {
			results[index] = result{Path: relative, Directory: test.Directory, Kind: outcomeUnrun, Reason: "not run"}
			close(ready[index])
		} else {
			attempted++
			indices = append(indices, index)
		}
	}
	jobs := mainEngine.jobs
	if jobs < 1 {
		jobs = 1
	}
	if jobs > len(indices) {
		jobs = len(indices)
	}
	if jobs > 1 {
		sort.SliceStable(
			indices,
			func(left, right int) bool {
				return len(tests[indices[left]].Program) > len(tests[indices[right]].Program)
			},
		)
	}
	queue := make(chan int)
	var workers sync.WaitGroup
	locals := make([]engine, jobs)
	for worker := 0; worker < jobs; worker++ {
		local := *mainEngine
		local.worker = worker
		// Preserve the serial artifact path when there is just one worker.
		if jobs > 1 {
			local.work = filepath.Join(mainEngine.work, fmt.Sprintf("worker-%d", worker))
			if createDirectoryError := os.MkdirAll(local.work, 0o755); createDirectoryError != nil {
				return report, createDirectoryError
			}
		}
		locals[worker] = local
	}
	for worker := range locals {
		local := locals[worker]
		workers.Go(func() {
			if local.inProcess {
				local.compiler = &compilerWorker{}
				defer local.compiler.close()
			}
			for index := range queue {
				one := local.attempt(tests[index])
				if one.Kind == outcomeCrashed {
					one.Reason = withCrashPath(one.Path, one.Reason)
				}
				results[index] = one
				close(ready[index])
			}
		})
	}
	go func() {
		for _, index := range indices {
			queue <- index
		}
		close(queue)
	}()
	for index := range files {
		<-ready[index]
		report.add(results[index])
		if (index+1)%50 == 0 || index+1 == len(files) {
			// Ignored: progress is for whoever watches the run, and the report it counts toward is written
			// separately, with its write checked.
			fmt.Fprintf(mainEngine.log, "%s %d/%d pass=%d fail=%d refused=%d crashed=%d skipped=%d\n",
				filter, index+1, len(files), report.Pass, report.Fail, report.Refused, report.Crashed, report.Skipped)
		}
	}
	workers.Wait()
	report.finish()
	return report, nil
}

// Stable paths are part of both execution commands, not omitted from their keys. The lock
// keeps concurrent invocations from overwriting a program while another invocation runs it.
func (mainEngine *engine) programDirectory(test classified) string {
	if mainEngine.cache == nil {
		return mainEngine.work
	}
	return filepath.Join(mainEngine.cache.directory, "programs", cacheKey(test.Program, mainEngine.nodeContext))
}

func (mainEngine *engine) attempt(test classified) result {
	profile := mainEngine.profile.begin(test.Path, mainEngine.worker)
	defer profile.finish()
	base := result{Path: test.Path, Directory: test.Directory, Adaptations: test.Adaptations}
	directory := mainEngine.programDirectory(test)
	if createDirectoryError := os.MkdirAll(directory, 0o700); createDirectoryError != nil {
		// A broken observation cache must not prevent the uncached program from running.
		directory = mainEngine.work
		if createDirectoryError := os.MkdirAll(directory, 0o700); createDirectoryError != nil {
			base.Kind = outcomeCrashed
			base.Reason = createDirectoryError.Error()
			return base
		}
	}
	lock, openLockError := os.OpenFile(filepath.Join(directory, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if openLockError != nil && directory != mainEngine.work {
		directory = mainEngine.work
		lock, openLockError = os.OpenFile(filepath.Join(directory, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	}
	if openLockError != nil {
		base.Kind = outcomeCrashed
		base.Reason = openLockError.Error()
		return base
	}
	// Ignored: the lock file is never written, so closing it can lose nothing, and the close releases its lock.
	defer lock.Close()
	if flockError := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); flockError != nil {
		base.Kind = outcomeCrashed
		base.Reason = flockError.Error()
		return base
	}
	// Ignored: the close deferred above runs right after this and releases the lock whether or not the unlock took.
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	typescript := filepath.Join(directory, "program.a")
	module := filepath.Join(directory, "program.mts")
	if writeError := os.WriteFile(typescript, []byte(test.Program), 0o644); writeError != nil {
		return result{Path: test.Path, Directory: test.Directory, Kind: outcomeCrashed, Reason: writeError.Error()}
	}
	if writeError := os.WriteFile(module, []byte(test.Program), 0o644); writeError != nil {
		return result{Path: test.Path, Directory: test.Directory, Kind: outcomeCrashed, Reason: writeError.Error()}
	}
	cache := mainEngine.cache
	if dependentProgram(test.Program) {
		cache = nil
	}
	compilerCommand := cacheKey("adamic c", mainEngine.adamic, typescript, "2m", "16MiB")
	if mainEngine.compiler != nil {
		// The worker executes this runner, not the scratch copy of adamic used for fallback.
		// Its exact executable and protocol are already part of the runner context.
		compilerCommand = cacheKey("runner --compiler-worker", typescript, "2m", "16MiB")
	}
	compilerKey := compilerResultKey(test.Program, mainEngine.compilerIdentity, compilerCommand, mainEngine.context)
	lowered := profile.observation("compile", cache, compilerKey, func() (execution, bool) {
		var result execution
		if mainEngine.compiler != nil {
			result = mainEngine.compiler.compile(typescript)
			if result.Exit == -1 && !result.TimedOut {
				result = mainEngine.fallbackCompile(typescript)
			}
		} else {
			result = runCommandWithLimit(2*time.Minute, nil, 16<<20, mainEngine.adamic, "c", typescript)
		}
		// Refusals, compiler crashes and deadlines are always retried.
		return result, result.Exit == 0 && !result.TimedOut
	})
	kind, reason := compileClass(lowered.Stderr, lowered.Exit, lowered.TimedOut)
	if kind == "refused" {
		base.Kind = outcomeRefused
		base.Reason = reason
		return base
	}
	if kind == "crashed" || lowered.Exit != 0 {
		base.Kind = outcomeCrashed
		base.Reason = reason
		return base
	}
	cPath := filepath.Join(directory, "program.c")
	if writeError := os.WriteFile(cPath, []byte(lowered.Stdout), 0o644); writeError != nil {
		base.Kind = outcomeCrashed
		base.Reason = writeError.Error()
		return base
	}
	binary := filepath.Join(directory, "program.bin")
	options := native_runtime.Options{Sanitize: true}
	var library string
	var runtimeLibraryError error
	if mainEngine.runtimeLibrary != nil {
		library, runtimeLibraryError = mainEngine.runtimeLibrary(lowered.Stdout, options)
	} else {
		library, runtimeLibraryError = native_runtime.RuntimeLibraryForSource(
			mainEngine.include,
			lowered.Stdout,
			options,
		)
	}
	if runtimeLibraryError != nil {
		base.Kind, base.Reason = outcomeCrashed, runtimeLibraryError.Error()
		return base
	}
	arguments := append(
		native_runtime.SourceFlags(lowered.Stdout, options),
		"-I",
		filepath.Dir(library),
		"-o",
		binary,
		cPath,
	)
	arguments = append(arguments, native_runtime.RuntimeLinkFlags(library)...)
	arguments = append(arguments, "-lm")
	nativeCommand := cacheKey(
		cacheKey(arguments...),
		binary,
		"15s-cpu",
		"2m-wall",
		fmt.Sprint(outputLimit),
		fmt.Sprint(nativeEnvironment),
	)
	key := nativeResultKey(
		lowered.Stdout,
		cacheKey(filepath.Base(filepath.Dir(library)), mainEngine.runtimeKey),
		nativeCommand,
		mainEngine.context,
	)
	linkFailed := false
	// Imported modules can read files or have mutable dependencies. Until their whole input
	// graph is keyed, all their observations run fresh.
	nativeRun := profile.observation("native-observation", cache, key, func() (execution, bool) {
		linked := profile.command(
			"clang",
			func() execution { return runCommand(2*time.Minute, nil, mainEngine.tools.clang, arguments...) },
		)
		if linked.Exit != 0 || linked.TimedOut {
			linkFailed = true
			return linked, false
		}
		// Ignored: a binary left behind sits in this program's own directory, where its next link writes over it.
		defer os.Remove(binary)
		return profile.command(
			"native",
			func() execution { return runProgram(15*time.Second, nativeEnvironment, binary) },
		), true
	})
	// A link failure is a compiler crash rather than a native execution verdict.
	// Only successful links publish observations, so a hit always holds a real execution.
	// Link stderr has the same classification as the original runner.
	if linkFailed {
		base.Kind = outcomeCrashed
		base.Reason = "clang: " + firstLine(nativeRun.Stderr)
		return base
	}
	nodeCommand := cacheKey(
		"node",
		"--disable-warning=ExperimentalWarning",
		module,
		"15s-cpu",
		"2m-wall",
		fmt.Sprint(outputLimit),
	)
	nodeKey := nodeResultKey(
		test.Program,
		mainEngine.nodeVersion,
		fmt.Sprint(mainEngine.adapt),
		nodeCommand,
		mainEngine.nodeContext,
	)
	nodeRun := profile.observation("node", cache, nodeKey, func() (execution, bool) {
		return runProgram(
			15*time.Second,
			nil,
			mainEngine.tools.node,
			"--disable-warning=ExperimentalWarning",
			module,
		), true
	})
	decided := decide(verdictInput{
		NegativePhase: test.NegativePhase,
		NegativeType:  test.NegativeType,
		Node:          nodeRun,
		Native:        nativeRun,
	})
	base.Kind = decided.Kind
	base.Reason = decided.Reason
	if base.Kind == outcomePass && test.ConstructorAssertion {
		base.Kind = outcomeRefused
		base.Reason = "not yet: constructor-identity assertion in RegExp harness"
	}
	if base.Kind == outcomePass && test.Original != "" {
		original := mainEngine.originalRegExp(test)
		if crashedExecution(original) {
			base.Kind = outcomeCrashed
			base.Reason = "original Node: " + crashReason(verdictInput{Node: original})
		} else if test.NegativePhase == "runtime" {
			if original.Exit == 0 ||
				!errorNamed(original.Stderr, test.NegativeType) ||
				original.Stdout != nodeRun.Stdout {
				base.Kind = outcomeFail
				base.Reason = "original Node negative test disagrees with adaptation"
			}
		} else if original.Exit != 0 || original.Stdout != nodeRun.Stdout || original.Stderr != nodeRun.Stderr {
			base.Kind = outcomeFail
			base.Reason = "original Node test disagrees with adaptation"
		}
	}
	return base
}

func (mainEngine *engine) fallbackCompile(path string) execution {
	if mainEngine.fallback != nil && mainEngine.inProcess {
		mainEngine.fallback.once.Do(func() {
			if mainEngine.buildAdamic == nil {
				mainEngine.fallback.buildError = fmt.Errorf("this engine has no stage 0 compiler to fall back to")
				return
			}
			mainEngine.fallback.buildError = mainEngine.buildAdamic(mainEngine.adamic)
		})
		if mainEngine.fallback.buildError != nil {
			return execution{Exit: -1, Stderr: mainEngine.fallback.buildError.Error()}
		}
	}
	return runCommandWithLimit(2*time.Minute, nil, 16<<20, mainEngine.adamic, "c", path)
}
