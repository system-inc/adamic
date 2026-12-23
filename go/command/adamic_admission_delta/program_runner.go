package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// programRunner runs a program in head on Node, the JavaScript backend and a native build, and judges what it saw
// against Node and the ruled lists. The delta's newly accepted programs and the agreement mode's accepted ones both
// run and are judged through it, so the two hold a program to one rule.
type programRunner struct {
	headTree, scratch, compiler string
	limit                       time.Duration
	// nativeFlags follow -o <out> on every native build: --sanitize for the agreement mode, none for the delta, whose
	// native build is the release one.
	nativeFlags []string
	// compileLimit bounds a native build, a compile, where limit bounds a run; a zero one is limit, as the delta has
	// always run its release builds. The agreement mode's sanitized builds under limit's 10 s were each killed while
	// the build cache was still making the runtime's archives, so on a box whose cache started cold none ever
	// finished and every native observation timed out (#x0zh2gq: 954 of 954 on Lunatic, Golem and Home alike).
	compileLimit time.Duration
	// nativeEnvironment is added to the native program's environment, and only its: the agreement mode's
	// ASAN_OPTIONS=detect_leaks=0, none for the delta.
	nativeEnvironment []string
	negatives         negativeWitnessList
	runtimeStops      runtimeNotYetStopList
	divergences       ruledBackendDivergenceList
	// jsonTypes is head's go/tests/oracle/node/json_types.go built, the tool go/tests/oracle/node/node.mjs runs to give
	// a program that decodes or encodes JSON its type descriptors, asked for on the first such program and kept.
	// Without it node.mjs would go run the tool in head's checkout, which the delta lays without cohere, so Node's run
	// failed on the workspace before the program ran and every JSON program disagreed (#x0zh2gq, 24 on the first
	// whole-corpus run).
	jsonTypes      func() (string, error)
	jsonTypesOnce  sync.Once
	jsonTypesPath  string
	jsonTypesError error
	// counting guards the three counts below, since the agreement mode runs programs on several workers at once.
	counting sync.Mutex
	// timedOutRuns is how many runs, a program's or a repair's, hit a runtime timeout; retriedRuns how many of them
	// were retried alone; stillTimedOutRuns how many timed out again (#pajbaba).
	timedOutRuns, retriedRuns, stillTimedOutRuns int
	// alone holds the limits of the run alone in progress, set only once every worker is done, and nil before.
	alone *aloneLimits
}

// runTimeouts is what a run's timeouts were: every command that hit its limit and, of a run alone, each one of ours
// that shows the program hanging.
type runTimeouts struct {
	names, hung []string
}

// underLongLimits runs work with each command under a run alone's long limits, cut at deadline, and puts the ordinary
// limits back after it.
func (runner *programRunner) underLongLimits(run, build time.Duration, deadline time.Time, work func() error) error {
	ordinary, ordinaryCompile := runner.limit, runner.compileLimit
	runner.alone = &aloneLimits{run: run, build: build, ordinary: ordinary, deadline: deadline, cut: map[string]bool{}}
	workError := work()
	runner.alone, runner.limit, runner.compileLimit = nil, ordinary, ordinaryCompile
	return workError
}

// countRetried counts what ran again alone: a program and its repair are a run each, and each that had timed out has
// now run again.
func (runner *programRunner) countRetried(timedOut []string) {
	repair := func(command string) bool { return strings.HasPrefix(command, "repair ") }
	if slices.ContainsFunc(timedOut, repair) {
		runner.retriedRuns++
	}
	if slices.ContainsFunc(timedOut, func(command string) bool { return !repair(command) }) {
		runner.retriedRuns++
	}
}

// next readies the limit the next command's call reads, limit or a native build's compileLimit, when a run alone is
// in progress: what command may take of its long limit. Outside one it changes nothing, so the workers, which run at
// once, only ever read them.
func (runner *programRunner) next(command string) {
	switch {
	case runner.alone == nil:
	case command == "native compile":
		runner.compileLimit = runner.alone.bound(command, runner.alone.build)
	case command == "javascript compile":
		runner.limit = runner.alone.bound(command, runner.alone.build)
	default:
		runner.limit = runner.alone.bound(command, runner.alone.run)
	}
}

// observe runs one program, a path in head or an absolute one, on Node and both backends, its outputs named by name
// in scratch.
func (runner *programRunner) observe(
	name, path string,
) (node, jsCompile, javascript, nativeCompile, native observation, observeError error) {
	source := path
	if !filepath.IsAbs(source) {
		source = filepath.Join(runner.headTree, path)
	}
	text, observeError := os.ReadFile(source)
	if observeError != nil {
		return
	}
	var nodeEnvironment []string
	if bytes.Contains(text, []byte("decodeJson")) || bytes.Contains(text, []byte("encodeJson")) {
		var tool string
		if tool, observeError = runner.jsonTypesTool(); observeError != nil {
			return
		}
		nodeEnvironment = []string{"ADAMIC_JSON_TYPES=" + tool}
	}
	runner.next("node")
	node = executeWith(
		runner.headTree,
		runner.limit,
		nodeEnvironment,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(runner.headTree, "go/tests/oracle/node/node.mjs"),
		source,
	)
	runner.next("javascript compile")
	jsCompile = execute(runner.headTree, runner.limit, runner.compiler, "js", path)
	jsPath := filepath.Join(runner.scratch, name+".mjs")
	javascript = observation{Exit: -1, Error: "JavaScript compilation failed"}
	if jsCompile.Exit == 0 && jsCompile.Error == "" {
		if observeError = os.WriteFile(jsPath, []byte(jsCompile.Stdout), 0o600); observeError != nil {
			return
		}
		runner.next("javascript")
		javascript = execute(
			runner.headTree,
			runner.limit,
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(runner.headTree, "go/tests/oracle/node/node.mjs"),
			jsPath,
		)
	}
	jsCompile.Stdout = ""
	nativePath := filepath.Join(runner.scratch, name)
	runner.next("native compile")
	nativeCompile = execute(
		runner.headTree,
		runner.nativeCompileLimit(),
		runner.compiler,
		append([]string{"build", path, "-o", nativePath}, runner.nativeFlags...)...,
	)
	native = observation{Exit: -1, Error: "native compilation failed"}
	if nativeCompile.Exit == 0 && nativeCompile.Error == "" {
		runner.next("native")
		native = executeWith(runner.headTree, runner.limit, runner.nativeEnvironment, nativePath)
	}
	return
}

// nativeCompileLimit is how long one native build may take.
func (runner *programRunner) nativeCompileLimit() time.Duration {
	if runner.compileLimit > 0 {
		return runner.compileLimit
	}
	return runner.limit
}

// warmNative builds one program of a single line natively, under limit, before any program of the run builds, so
// the build cache makes the runtime's archives once rather than under every program's own compile limit, where
// a cold cache's first build can't finish and caches nothing. An error names what the build said.
func (runner *programRunner) warmNative(limit time.Duration) error {
	source := filepath.Join(runner.scratch, "warm.a")
	if writeError := os.WriteFile(source, []byte("console.log('warm');\n"), 0o600); writeError != nil {
		return writeError
	}
	built := execute(
		runner.headTree,
		limit,
		runner.compiler,
		append([]string{"build", source, "-o", filepath.Join(runner.scratch, "warm")}, runner.nativeFlags...)...,
	)
	if built.Exit != 0 || built.Error != "" {
		return fmt.Errorf(
			"the native runtime didn't build in %s: exit %d %s %s",
			limit,
			built.Exit,
			built.Error,
			strings.TrimSpace(built.Stderr),
		)
	}
	return nil
}

// jsonTypesTool is the JSON types tool, made once for every worker that asks: node.mjs looks for decodeJson or
// encodeJson in a program's text, and so does observe, so a program without JSON never waits on the build.
func (runner *programRunner) jsonTypesTool() (string, error) {
	runner.jsonTypesOnce.Do(func() {
		if runner.jsonTypes == nil {
			runner.jsonTypesError = fmt.Errorf(
				"admission delta: a program decodes or encodes JSON and no JSON types tool was made",
			)
			return
		}
		runner.jsonTypesPath, runner.jsonTypesError = runner.jsonTypes()
	})
	return runner.jsonTypesPath, runner.jsonTypesError
}

// attempt is observe with its timeouts read: every command that hit its limit and, of a run alone, each one of ours
// that didn't finish in the whole of its long limit while Node finished inside the ordinary one. That is evidence the
// program hangs as we build it, where a timeout beside other work only says the box was busy.
func (runner *programRunner) attempt(
	name, path string,
) (node, jsCompile, javascript, nativeCompile, native observation, timeouts runTimeouts, attemptError error) {
	if runner.alone != nil {
		clear(runner.alone.cut)
	}
	node, jsCompile, javascript, nativeCompile, native, attemptError = runner.observe(name, path)
	if attemptError != nil || platformStopped(nativeCompile) {
		return
	}
	timeouts.names = timedOut(node, jsCompile, javascript, nativeCompile, native)
	if len(timeouts.names) == 0 {
		return
	}
	runner.counting.Lock()
	defer runner.counting.Unlock()
	if runner.alone == nil {
		runner.timedOutRuns++
		return
	}
	runner.stillTimedOutRuns++
	if node.Error != "" || node.WallSeconds > runner.alone.ordinary.Seconds() {
		return
	}
	for _, command := range timeouts.names {
		if command != "node" && !runner.alone.cut[command] {
			long := runner.alone.run
			if strings.HasSuffix(command, "compile") {
				long = runner.alone.build
			}
			timeouts.hung = append(timeouts.hung, fmt.Sprintf(
				"%s didn't finish in %s alone, where Node took %.1f s",
				command,
				long,
				node.WallSeconds,
			))
		}
	}
	return
}

// runProgram runs record's program once and records what each command did on it. It returns the run's timeouts.
//
// Mutates: record the program's entry in the run's report, filled in where it sits, so each of the agreement mode's
// workers writes only its own program's entry.
func (runner *programRunner) runProgram(record *entry, name string) (runTimeouts, error) {
	node, jsCompile, javascript, nativeCompile, native, timeouts, attemptError := runner.attempt(name, record.Path)
	if attemptError != nil {
		return runTimeouts{}, attemptError
	}
	record.TimedOut = append(record.TimedOut, timeouts.names...)
	record.Node = &node
	record.JavaScriptCompile = &jsCompile
	record.JavaScript = &javascript
	record.NativeCompile = &nativeCompile
	record.Native = &native
	return timeouts, nil
}

// judgeProgram holds record's run, as runProgram recorded it, to Node: it agrees, or it is a listed negative
// witness, a listed run-time stop or a ruled backend divergence, each exactly as ruled, or it disagrees. A
// disagreement whose run, or whose repair's, timed out is void, its reason in VoidReason, and never charged as a red,
// unless the timeouts show the program hanging, which Hung then names. stale says a listed run-time stop now runs to
// the end and agrees, so its entry leaves the list. index names the repair's files in scratch.
//
// Mutates: record the program's entry in the run's report, its judgment written beside the run runProgram recorded
// there.
func (runner *programRunner) judgeProgram(
	record *entry,
	index int,
	timeouts runTimeouts,
) (stale bool, judgeProgramError error) {
	source := filepath.Join(runner.headTree, record.Path)
	data, readError := os.ReadFile(source)
	if readError != nil {
		return false, readError
	}
	// repair is what timed out of the repair's run: the witness is then unjudged.
	var repair runTimeouts
	witness, listed := runner.negatives.Witnesses[contentHash(data)]
	agree := outputsAgree(*record.Node, *record.JavaScript, *record.Native)
	if listed {
		if validateWitnessSourceError := validateWitnessSource(data, witness); validateWitnessSourceError != nil {
			return false, fmt.Errorf("%s: %w", record.Path, validateWitnessSourceError)
		}
		if witness.Form == castFailedForm && filepath.Ext(record.Path) != ".ts" {
			return false, fmt.Errorf("%s: a cast_failed witness is .ts alone; in .a its cast is refused", record.Path)
		}
		record.NegativeWitness = !agree &&
			acceptsNegativeWitness(witness, runner.headTree, *record.Node, *record.JavaScript, *record.Native)
		if record.NegativeWitness && repairRuns(witness.Form) {
			// The repair is the stop's mutant: storing a value of the declared type, it agrees with Node. It keeps the
			// witness's extension, so it compiles in the witness's own mode: a .ts witness's repair as .ts.
			repairPath := filepath.Join(runner.scratch, fmt.Sprintf("repair-%d%s", index, filepath.Ext(source)))
			if writeError := os.WriteFile(repairPath, repairedSource(data, witness), 0o600); writeError != nil {
				return false, writeError
			}
			repairNode, _, repairJavaScript, _, repairNative, repairTimeouts, attemptError := runner.attempt(
				fmt.Sprintf("repair-%d", index),
				repairPath,
			)
			if attemptError != nil {
				return false, attemptError
			}
			for _, command := range repairTimeouts.names {
				record.TimedOut = append(record.TimedOut, "repair "+command)
			}
			repair = repairTimeouts
			// A repair with a memory error proves nothing, however its output reads.
			repairAgree := nativePasses(outputsAgree(repairNode, repairJavaScript, repairNative), repairNative)
			if !nativePasses(true, repairNative) {
				record.RepairNative = &repairNative
			}
			record.RepairAgree = &repairAgree
			record.NegativeWitness = repairAgree
		}
	}
	if stop, ruled := runner.runtimeStops.Stops[contentHash(data)]; ruled {
		// A listed program that now runs to the end and agrees with Node is stale: it fails, so its entry leaves the
		// list. Otherwise it passes only as the very stop it was ruled.
		if agree {
			stale = true
		} else if acceptsRuntimeNotYet(stop, *record.Node, *record.JavaScript, *record.Native) {
			record.RuledRuntimeStop = true
		}
	}
	// A program at a ruled divergence's fixture passes as that divergence only when its run is exactly the row's
	// (#tqm95v6); anything else disagreeing still fails.
	if !agree && !record.NegativeWitness && !record.RuledRuntimeStop && acceptsRuledBackendDivergence(
		record.Path,
		runner.headTree,
		runner.divergences,
		*record.Node,
		*record.JavaScript,
		*record.Native,
	) {
		record.RuledBackendDivergence = true
	}
	record.Agree = &agree
	// A memory error is never void: the report is evidence whatever else timed out.
	if record.disagrees() && record.memoryError() == nil {
		hung := slices.Clone(timeouts.hung)
		for _, command := range repair.hung {
			hung = append(hung, "repair "+command)
		}
		reasons := slices.Clone(timeouts.names)
		for _, command := range repair.names {
			reasons = append(reasons, "repair "+command)
		}
		switch {
		case len(hung) > 0:
			record.Hung = strings.Join(hung, "; ")
		case len(reasons) > 0:
			record.VoidReason = strings.Join(reasons, ", ") + " timeout"
		}
	}
	return stale, nil
}

// leakRun runs a program's native binary, the one its comparison run ran, once more with leak detection on: the
// comparison's environment with detect_leaks=1 in place of detect_leaks=0, under the same limit and in the same
// directory. The error is a run that never started, a binary not where the pass looked for it, so a wrong path is
// never read as a clean run; and an environment where detect_leaks=0 didn't become detect_leaks=1 in exactly one
// variable, since a leak run left with leak detection off reads every program clean (Compiler's must on #anpw271).
func (runner *programRunner) leakRun(nativeBinary string) (observation, error) {
	env, leakDetectionOnError := leakDetectionOn(runner.nativeEnvironment)
	if leakDetectionOnError != nil {
		return observation{}, leakDetectionOnError
	}
	runner.next("native leak")
	leak := executeWith(runner.headTree, runner.limit, env, nativeBinary)
	if leak.Error != "" && leak.Error != "timeout" && leak.Error != "crash" {
		return leak, fmt.Errorf("the native leak run didn't run: %s", leak.Error)
	}
	return leak, nil
}
