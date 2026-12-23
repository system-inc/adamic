package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// The agreement mode runs every program head accepts, with no base. The delta runs only what head newly accepts, so a
// wrong answer already on main, a native segfault where Node prints a value, is invisible to every head's gate; this
// mode is where it shows.

// agreementRun is what the agreement mode reads of the command's flags and the ruled lists run has read.
type agreementRun struct {
	root, head, headBinary, headLowerBinary, manifestPath, shard string
	asJson                                                       bool
	limit, compileLimit                                          time.Duration
	aloneTimeout, aloneBuild, aloneBudget                        time.Duration
	workers                                                      int
	negatives                                                    negativeWitnessList
	runtimeStops                                                 runtimeNotYetStopList
	divergences                                                  ruledBackendDivergenceList
	heldStops                                                    heldStopList
	// openTasks is --open-tasks: the tasks open when the run was asked. A pending sidecar naming any other excuses
	// nothing, since a closed task's sidecar hid two live wrong answers for three weeks (#92cnfpf).
	openTasks map[string]bool
	// jsonTypesBinary is --json-types: head's JSON types tool, built from head when it's empty.
	jsonTypesBinary string
}

// agreementProgram is one program of the run and how it was judged: agreeing, ruled, checked-stop, pending,
// disagreeing or void, or refused, or its compile's class when head's compiler failed on it.
type agreementProgram struct {
	Path     string `json:"path"`
	Corpus   string `json:"corpus"`
	Judgment string `json:"judgment"`
	// OutcomeHash is outcomeHash of the program's three runs, on every program judged by what it did, so a diff of two
	// days' reports sees any change in output or stop message, even where the judgment stays. A refused or void
	// program has none.
	OutcomeHash string `json:"outcome_hash,omitempty"`
	// Task is the open task a pending program's sidecar names, without its #. The run can't ask whether it is still
	// open, so the reader of the report does.
	Task string `json:"task,omitempty"`
}

// agreementDisagreement is a program that disagrees with Node, with what each of the three runs did and what each
// backend's compile did. For a program that agreed and whose leak run reported a leak, Native is that leak run, so its
// report is kept as a sanitizer's report in the comparison run is.
type agreementDisagreement struct {
	Path              string      `json:"path"`
	Corpus            string      `json:"corpus"`
	Node              observation `json:"node"`
	JavaScript        observation `json:"javascript"`
	Native            observation `json:"native"`
	JavaScriptCompile observation `json:"javascript_compile"`
	NativeCompile     observation `json:"native_compile"`
	MemoryUnsafe      bool        `json:"memory_unsafe"`
	// Hung is the entry's: which of ours didn't finish alone where Node did.
	Hung string `json:"hung,omitempty"`
}

// agreementCompilerFailure is a program head's compiler crashed on, failed on with an unrecognised diagnostic, or
// timed out on, so it was never run.
type agreementCompilerFailure struct {
	Path    string      `json:"path"`
	Class   string      `json:"class"`
	Compile observation `json:"compile"`
}

type agreementReport struct {
	Head           string `json:"head"`
	ManifestBlob   string `json:"manifest_blob"`
	Shard          string `json:"shard"`
	CompleteCorpus bool   `json:"complete_corpus"`
	// Compared is Agreeing, Ruled, CheckedStops, Pending and Disagreeing together: every accepted program the run
	// judged. A void program was run and proved nothing, so it is in none of them.
	Compared     int `json:"compared"`
	Agreeing     int `json:"agreeing"`
	Ruled        int `json:"ruled"`
	CheckedStops int `json:"checked_stops"`
	Pending      int `json:"pending"`
	Disagreeing  int `json:"disagreeing"`
	MemoryUnsafe int `json:"memory_unsafe"`
	Refused      int `json:"refused"`
	// TrappedPrograms counts the programs a run of which met a first-link trap: a program lowered in trap mode
	// (lower's Options.FirstLinkTraps), measurement and never a product. It's classed apart, never agreeing or a
	// checked stop, and in none of Compared, and any fails the run.
	TrappedPrograms int `json:"trapped_programs"`
	// RanAgain names each program that timed out and ran again alone, as the delta's report does.
	RanAgain []ranAgain `json:"ran_again"`
	// TimedOutRuns, RetriedRuns and StillTimedOutRuns count runtime timeouts as the delta's report does (#pajbaba).
	TimedOutRuns      int                        `json:"timed_out_runs"`
	RetriedRuns       int                        `json:"retried_runs"`
	StillTimedOutRuns int                        `json:"still_timed_out_runs"`
	Disagreements     []agreementDisagreement    `json:"disagreements"`
	CompilerFailures  []agreementCompilerFailure `json:"compiler_failures"`
	StaleRuntimeStops []string                   `json:"stale_runtime_stops"`
	// ClosedSidecars is every program that would disagree whose pending sidecar names a task --open-tasks doesn't
	// hold, so it excused nothing and the program was judged as if it had none.
	ClosedSidecars []string           `json:"closed_sidecars"`
	Programs       []agreementProgram `json:"programs"`
	Verdict        string             `json:"verdict"`
	Void           bool               `json:"void"`
	VoidReason     string             `json:"void_reason,omitempty"`
}

// firstLinkTrapPrefix is what a first-link trap writes to stderr as it ends a program lowered in trap mode.
const firstLinkTrapPrefix = "adamic: first-link trap:"

// firstLinkTrapRun reports whether any of a program's runs met a first-link trap.
func firstLinkTrapRun(runs ...observation) bool {
	for _, run := range runs {
		if strings.Contains(run.Stderr, firstLinkTrapPrefix) {
			return true
		}
	}
	return false
}

// nativeWarmLimit bounds the one native build that makes the runtime's archives before the run's own builds: the
// archives of a sanitized build from a cold cache, which take a box minutes, never a program's 45 s.
const nativeWarmLimit = 15 * time.Minute

// agreementIgnores is every flag of the delta's that the agreement mode never reads, in the order it names them. Each
// is refused rather than passed over, so a run can't look as if a base, a filter or a budget shaped it.
var agreementIgnores = []string{
	"base",
	"base-binary",
	"base-lower-binary",
	"corpus",
	"corpus-filter",
	"budget",
	"seed",
	"manifest-generator",
	"manifest-generator-revision",
}

// agreementUsage says what is wrong with an agreement run's flags, before anything runs: it judges head alone, so it
// takes no base and needs head named, and it reads the manifest's corpus, sharded k/n.
func agreementUsage(given map[string]bool, manifestPath, shard string) error {
	if given["base"] {
		return fmt.Errorf("--agreement refuses --base: it judges head alone, against Node")
	}
	for _, name := range agreementIgnores {
		if given[name] {
			return fmt.Errorf("--agreement doesn't read --%s", name)
		}
	}
	if !given["head"] {
		return fmt.Errorf("--agreement requires --head")
	}
	if manifestPath == "" {
		return fmt.Errorf("--agreement requires --manifest")
	}
	if _, _, parseShardError := parseShard(shard); parseShardError != nil {
		return parseShardError
	}
	// A sidecar excuses a program only while its task is open, and the sealed run can't ask, so the asker says.
	if !given["open-tasks"] {
		return fmt.Errorf(
			"--agreement requires --open-tasks: a pending sidecar excuses a program only while its task is open, and the run can't ask",
		)
	}
	return nil
}

// runAgreement builds head's compiler, classifies every program of the manifest's shard by head alone, and runs every
// one head accepts through the delta's own runner, natively under the sanitizers, judging each as the delta judges a
// newly accepted program, then counting apart a listed held stop and a program whose pending sidecar names a task.
// A program that agrees and finished runs natively once more with leak detection on, and a leak report there makes it
// a memory-unsafe disagreement, as does a sanitizer's report or a signal in the comparison's own native run, whatever
// else that run shows. A disagreement, a compiler failure or a stale run-time stop exits 1, as the delta's red
// does; a run that proved nothing for a timeout or a missing clang exits 3, as the delta's void does.
func runAgreement(agreement agreementRun) error {
	result := agreementReport{
		Shard:             agreement.shard,
		Verdict:           "pass",
		Disagreements:     []agreementDisagreement{},
		CompilerFailures:  []agreementCompilerFailure{},
		StaleRuntimeStops: []string{},
		ClosedSidecars:    []string{},
		Programs:          []agreementProgram{},
	}
	// progress says on stderr where a run is, with its seconds so far, as it goes: a whole corpus takes a box many
	// minutes, and a run its job's ceiling stops would otherwise end with nothing said about where its time went.
	started := time.Now()
	progress := func(format string, arguments ...any) {
		// Ignored: a progress line tells a watcher where the run is and decides nothing; the report and the summary
		// are written apart, and a failure to write either fails the run.
		fmt.Fprintf(
			os.Stderr,
			"agreement: %.0f s: %s\n",
			time.Since(started).Seconds(),
			fmt.Sprintf(format, arguments...),
		)
	}
	var gitError error
	result.Head, gitError = git(agreement.root, "rev-parse", agreement.head+"^{commit}")
	if gitError != nil {
		return gitError
	}
	scratch, temporaryDirectoryError := os.MkdirTemp("", "admission-agreement-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// Ignored: the verdict is decided before this runs, and a scratch directory left behind holds only this run's
	// checkout and builds, which no later run reads.
	defer os.RemoveAll(scratch)
	headTree := filepath.Join(scratch, "head")
	if _, gitError = git(agreement.root, "worktree", "add", "--detach", headTree, result.Head); gitError != nil {
		return gitError
	}
	// Ignored: the verdict is decided before this runs, and a worktree still registered once the scratch directory
	// holding it is removed is one git prunes; every run checks out into a fresh scratch directory, so none collides.
	defer git(agreement.root, "worktree", "remove", "--force", headTree)
	if prepareCheckoutError := prepareCheckout(agreement.root, headTree); prepareCheckoutError != nil {
		return prepareCheckoutError
	}
	// Head's compiler and its lowering companion, as the delta takes head's: supplied, or built from head.
	var compiler string
	var compilerError error
	if agreement.headBinary != "" {
		compiler, compilerError = filepath.Abs(agreement.headBinary)
	} else {
		compiler, compilerError = cachedCompiler(agreement.root, scratch, result.Head, "head-build")
	}
	if compilerError != nil {
		return compilerError
	}
	lower := compiler
	var lowerError error
	if agreement.headLowerBinary != "" {
		lower, lowerError = filepath.Abs(agreement.headLowerBinary)
	} else if agreement.headBinary != "" {
		lower, lowerError = cachedCompiler(agreement.root, scratch, result.Head, "head-lower-build")
	}
	if lowerError != nil {
		return lowerError
	}
	data, readError := os.ReadFile(agreement.manifestPath)
	if readError != nil {
		return readError
	}
	var manifest manifest
	if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
		return decodeError
	}
	if manifest.Sha != result.Head {
		return fmt.Errorf("manifest sha %s differs from head %s", manifest.Sha, result.Head)
	}
	result.ManifestBlob, gitError = git(agreement.root, "hash-object", agreement.manifestPath)
	if gitError != nil {
		return gitError
	}
	shardIndex, shardCount, parseShardError := parseShard(agreement.shard)
	if parseShardError != nil {
		return parseShardError
	}
	result.CompleteCorpus = shardCount == 1
	programs, _, verifyProgramsError := verifyPrograms(
		agreement.root,
		headTree,
		result.Head,
		shardByIndex(manifest.Corpora, shardIndex, shardCount),
		agreement.negatives,
		agreement.runtimeStops,
	)
	if verifyProgramsError != nil {
		return verifyProgramsError
	}
	// Head lowers each program once: with one compiler given as both, a program's class is accepted-by-both,
	// refused-by-both, or a compiler failure.
	progress("head's compiler is built; classifying %d programs on %d workers", len(programs), agreement.workers)
	lowerProgram := classifyPrograms(headTree, lower, lower, programs, agreement.workers, agreement.compileLimit)
	// Its native builds are sanitized and have their own ordinary limit, the compile limit.
	retries := &aloneRetries{
		runLimit:   max(agreement.aloneTimeout, agreement.limit),
		buildLimit: max(agreement.aloneBuild, agreement.compileLimit, agreement.limit),
		lowerLimit: max(agreement.aloneBuild, agreement.compileLimit),
		budget:     agreement.aloneBudget,
	}
	retries.lowerAgain(programs, lowerProgram)
	accepted := 0
	for _, record := range programs {
		if record.Class == "accepted-by-both" {
			accepted++
		}
	}
	progress("classified: %d accepted of %d", accepted, len(programs))
	var voids []string
	// The native build resolves clang as toolchain.Path does; without it every native observation would be a
	// compilation failure head didn't cause, so nothing runs and the run is void, as in the delta.
	clang := true
	for _, record := range programs {
		if record.Class == "accepted-by-both" {
			if _, pathError := toolchain.Path("clang"); pathError != nil {
				voids = append(voids, "native toolchain missing: "+pathError.Error())
				clang = false
			}
			break
		}
	}
	runner := &programRunner{
		headTree:          headTree,
		scratch:           scratch,
		compiler:          compiler,
		limit:             agreement.limit,
		nativeFlags:       []string{"--sanitize"},
		nativeEnvironment: []string{"ASAN_OPTIONS=detect_leaks=0"},
		negatives:         agreement.negatives,
		runtimeStops:      agreement.runtimeStops,
		divergences:       agreement.divergences,
		jsonTypes:         jsonTypesTool(agreement.root, scratch, result.Head, agreement.jsonTypesBinary),
		compileLimit:      agreement.compileLimit,
	}
	// One native build first, with room to make the runtime's archives, so no program's own build has to.
	if clang && accepted > 0 {
		progress("building the native runtime")
		if warmNativeError := runner.warmNative(nativeWarmLimit); warmNativeError != nil {
			voids = append(voids, warmNativeError.Error())
			clang = false
		}
	}
	// Accepted programs run on agreement.workers at once, a corpus being thousands of sanitized builds. Each worker
	// writes only its own program's record, stale, failed, leak and before slot, and scratch files named by the
	// program's index; the counting and the lines wait for the pool, in manifest order, so the output is the same
	// whatever order the workers finish in. A program that timed out runs again once the pool is done, by itself.
	stale := make([]bool, len(programs))
	failed := make([]error, len(programs))
	// leaks holds the leak pass's run of each program it asked, nil for every other.
	leaks := make([]*observation, len(programs))
	befores := make([]entry, len(programs))
	var finished atomic.Int64
	runOne := func(index int) {
		record := &programs[index]
		record.Sampled = true
		name := fmt.Sprintf("program-%d", index)
		if runner.alone != nil {
			name += "-alone"
		}
		timeouts, runProgramError := runner.runProgram(record, name)
		if runProgramError != nil {
			failed[index] = runProgramError
			return
		}
		stale[index], failed[index] = runner.judgeProgram(record, index, timeouts)
		// The leak pass: a program that agreed and finished runs once more, the same binary with leak detection on.
		// The comparison above stays as it was, leak detection off.
		if failed[index] == nil && *record.Agree && !leakCheckStopped(*record.Native) {
			leak, leakRunError := runner.leakRun(filepath.Join(runner.scratch, name))
			if leakRunError != nil {
				failed[index] = fmt.Errorf("%s: %w", record.Path, leakRunError)
			}
			leaks[index] = &leak
		}
	}
	jobs := make(chan int)
	var group sync.WaitGroup
	for worker := 0; worker < agreement.workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				befores[index] = programs[index]
				runOne(index)
				if done := finished.Add(1); done%250 == 0 {
					progress("%d of %d accepted programs run", done, accepted)
				}
			}
		}()
	}
	for index := range programs {
		if clang && programs[index].Class == "accepted-by-both" {
			jobs <- index
		}
	}
	close(jobs)
	group.Wait()
	for index := range programs {
		record := &programs[index]
		leakTimedOut := leaks[index] != nil && leaks[index].Error == "timeout"
		if failed[index] != nil || !record.runsAgain() && !leakTimedOut {
			continue
		}
		// An open task's sidecar excuses a timeout, so a pending program that hangs takes none of the retries' time.
		task, pendingTaskError := pendingTask(headTree, record.Path)
		if pendingTaskError != nil {
			return pendingTaskError
		}
		if agreement.openTasks[task] {
			continue
		}
		timedOut := record.TimedOut
		if leakTimedOut {
			timedOut = []string{"native leak run"}
		}
		if runError := retries.runAlone(runner, record, befores[index], timedOut, func() error {
			stale[index], leaks[index] = false, nil
			runOne(index)
			return failed[index]
		}); runError != nil {
			return runError
		}
	}
	progress("every accepted program run: %d", finished.Load())
	for index := range programs {
		if failed[index] != nil {
			return failed[index]
		}
	}
	var lines []string
	for index := range programs {
		record := &programs[index]
		judged := agreementProgram{Path: record.Path, Corpus: record.Corpus, Judgment: record.Class}
		switch {
		case record.Class == "refused-by-both":
			result.Refused++
			judged.Judgment = "refused"
		case record.Class == "compiler-timeout":
			voids = append(voids, record.Path+": "+cmp.Or(record.VoidReason, "compile timeout"))
			judged.Judgment = "void"
		case record.Class != "accepted-by-both":
			result.CompilerFailures = append(
				result.CompilerFailures,
				agreementCompilerFailure{Path: record.Path, Class: record.Class, Compile: record.Head},
			)
			lines = append(
				lines,
				fmt.Sprintf("compiler failure %s: %s, exit %s", record.Path, record.Class, exitText(record.Head)),
			)
		case !clang:
			judged.Judgment = "void"
		default:
			if firstLinkTrapRun(*record.Node, *record.JavaScript, *record.Native) {
				result.TrappedPrograms++
				judged.Judgment = "first-link trap"
				lines = append(lines, fmt.Sprintf(
					"first-link trap %s: a run wrote %q, so the program was lowered in trap mode and proves nothing",
					record.Path,
					firstLinkTrapPrefix,
				))
				break
			}
			if stale[index] {
				result.StaleRuntimeStops = append(result.StaleRuntimeStops, record.Path)
				lines = append(lines, fmt.Sprintf(
					"stale run-time stop %s: it agrees with Node, so its entry leaves the list",
					record.Path,
				))
			}
			judged.OutcomeHash = outcomeHash(headTree, *record.Node, *record.JavaScript, *record.Native)
			// A sidecar is read only for a program that would otherwise disagree: an agreeing program stays agreeing
			// whether or not one sits beside it.
			if record.disagrees() {
				var pendingTaskError error
				judged.Task, pendingTaskError = pendingTask(headTree, record.Path)
				if pendingTaskError != nil {
					return pendingTaskError
				}
				// A sidecar naming a task that isn't open excuses nothing: the program is judged as if it had none.
				if judged.Task != "" && !agreement.openTasks[judged.Task] {
					result.ClosedSidecars = append(result.ClosedSidecars, record.Path)
					lines = append(lines, fmt.Sprintf(
						"closed sidecar %s: names #%s, which isn't open, so it excuses nothing",
						record.Path,
						judged.Task,
					))
					judged.Task = ""
				}
			}
			switch {
			case record.memoryError() != nil && (*record.Agree || record.ruled() || record.RepairNative != nil):
				// A program about to pass, agreeing or ruled, is read for a memory error first, as the pending and
				// disagreeing cases below read theirs. Agreeing compares exit and stdout alone, so a UBSan runtime
				// error that doesn't halt agrees with Node, and no ruling rules a memory error. A held stop needs no
				// read: a row holding a sanitizer's report is refused as the list is read.
				result.Disagreeing++
				result.MemoryUnsafe++
				judged.Judgment = "disagreeing"
				result.Disagreements = append(result.Disagreements, agreementDisagreement{
					Path:              record.Path,
					Corpus:            record.Corpus,
					Node:              *record.Node,
					JavaScript:        *record.JavaScript,
					Native:            *record.memoryError(),
					JavaScriptCompile: *record.JavaScriptCompile,
					NativeCompile:     *record.NativeCompile,
					MemoryUnsafe:      true,
				})
				shown, where := record.memoryErrorRecord()
				line := disagreementLine(shown, true)
				switch {
				case where != "":
					line += where
				case *record.Agree:
					line += ", in a run whose exit and stdout agreed"
				default:
					line += ", in a run a ruling would have passed"
				}
				lines = append(lines, line)
			case *record.Agree && leaks[index] != nil && leakRunUnsafe(*leaks[index]):
				// It agreed and finished, and its leak run reported: judged as a sanitizer's report is, a
				// memory-unsafe disagreement, with the leak run as its native run so the report is kept.
				result.Disagreeing++
				result.MemoryUnsafe++
				judged.Judgment = "disagreeing"
				result.Disagreements = append(result.Disagreements, agreementDisagreement{
					Path:              record.Path,
					Corpus:            record.Corpus,
					Node:              *record.Node,
					JavaScript:        *record.JavaScript,
					Native:            *leaks[index],
					JavaScriptCompile: *record.JavaScriptCompile,
					NativeCompile:     *record.NativeCompile,
					MemoryUnsafe:      true,
				})
				leaked := *record
				leaked.Native = leaks[index]
				lines = append(lines, disagreementLine(leaked, true)+", in the leak run with detect_leaks=1")
			case *record.Agree && leaks[index] != nil && leaks[index].Error == "timeout":
				// A leak run that timed out said nothing either way, so the program proved nothing.
				voids = append(voids, record.Path+": native leak run timeout")
				judged.Judgment = "void"
				judged.OutcomeHash = ""
			case *record.Agree:
				result.Agreeing++
				judged.Judgment = "agreeing"
			case record.ruled():
				result.Ruled++
				judged.Judgment = "ruled"
			case agreement.heldStops.holds(record.Path, headTree, *record.Node, *record.JavaScript, *record.Native):
				result.CheckedStops++
				judged.Judgment = "checked-stop"
			case judged.Task != "" && !memoryUnsafe(*record.Native):
				// The sidecar excuses whatever the program does while its task is open, a timeout included, so a
				// pending program that hangs never voids the run. A sanitizer's report or a signal is never excused:
				// a sidecar filing a memory error as a library gap is how #sq84qqh's five release segfaults hid.
				result.Pending++
				judged.Judgment = "pending"
				lines = append(lines, fmt.Sprintf("pending %s: awaits #%s", record.Path, judged.Task))
			case record.VoidReason != "":
				voids = append(voids, record.Path+": "+record.VoidReason)
				judged.Judgment = "void"
				judged.OutcomeHash = ""
			default:
				result.Disagreeing++
				judged.Judgment = "disagreeing"
				unsafe := memoryUnsafe(*record.Native)
				if unsafe {
					result.MemoryUnsafe++
				}
				result.Disagreements = append(result.Disagreements, agreementDisagreement{
					Path:              record.Path,
					Corpus:            record.Corpus,
					Node:              *record.Node,
					JavaScript:        *record.JavaScript,
					Native:            *record.Native,
					JavaScriptCompile: *record.JavaScriptCompile,
					NativeCompile:     *record.NativeCompile,
					MemoryUnsafe:      unsafe,
					Hung:              record.Hung,
				})
				line := disagreementLine(*record, unsafe)
				if record.Hung != "" {
					line += ", " + record.Hung
				}
				lines = append(lines, line)
			}
		}
		result.Programs = append(result.Programs, judged)
	}
	result.Compared = result.Agreeing + result.Ruled + result.CheckedStops + result.Pending + result.Disagreeing
	result.TimedOutRuns, result.RetriedRuns, result.StillTimedOutRuns =
		runner.timedOutRuns, runner.retriedRuns, runner.stillTimedOutRuns
	red := result.Disagreeing > 0 ||
		len(result.CompilerFailures) > 0 ||
		len(result.StaleRuntimeStops) > 0 ||
		result.TrappedPrograms > 0
	result.VoidReason = strings.Join(voids, "; ")
	switch {
	case red:
		result.Verdict = "fail"
	case len(voids) > 0:
		result.Verdict, result.Void = "void", true
	case !result.CompleteCorpus:
		// A shard alone never stands in for the whole corpus, as the delta's partial run doesn't.
		result.Verdict = "partial"
	}
	// The timeouts and the program lines are written at once, so a stderr that can't take them fails the run rather
	// than leaving a reader lines cut short.
	var said strings.Builder
	fmt.Fprintf(
		&said,
		"runtime timeouts: %d runs timed out, %d retried alone, %d timed out again\n",
		result.TimedOutRuns,
		result.RetriedRuns,
		result.StillTimedOutRuns,
	)
	result.RanAgain = append([]ranAgain{}, retries.ran...)
	for _, line := range append(retries.lines(), lines...) {
		fmt.Fprintln(&said, line)
	}
	if _, writeError := os.Stderr.WriteString(said.String()); writeError != nil {
		return fmt.Errorf("writing the agreement run's lines: %w", writeError)
	}
	if agreement.asJson {
		if encodeError := json.NewEncoder(os.Stdout).Encode(result); encodeError != nil {
			return encodeError
		}
	} else {
		var text strings.Builder
		fmt.Fprintf(&text, "verdict: %s\n", result.Verdict)
		for _, judged := range result.Programs {
			fmt.Fprintf(&text, "%s %s\n", judged.Judgment, judged.Path)
		}
		if _, writeError := os.Stdout.WriteString(text.String()); writeError != nil {
			return fmt.Errorf("writing the agreement report: %w", writeError)
		}
	}
	summary := fmt.Sprintf(
		"agreement: compared %d, agreeing %d, ruled %d, checked stops %d, pending %d, disagreeing %d, memory-unsafe %d, refused %d",
		result.Compared,
		result.Agreeing,
		result.Ruled,
		result.CheckedStops,
		result.Pending,
		result.Disagreeing,
		result.MemoryUnsafe,
		result.Refused,
	)
	// exitCode prints a returned error last on stderr, so a red or a void run returns the summary as its error's last
	// line, and the summary stays the last line whatever the exit.
	if red {
		return errors.New(summary)
	}
	if result.Void {
		return fmt.Errorf("%w: %s\n%s", errorVoid, result.VoidReason, summary)
	}
	if _, writeError := fmt.Fprintln(os.Stderr, summary); writeError != nil {
		return fmt.Errorf("writing the agreement summary: %w", writeError)
	}
	return nil
}

// leakCheckStopped says a native run that agreed with Node stopped rather than finished, so the leak pass doesn't ask
// it. Only a program that finished is asked, as go/internal/leak_check asks: one that stopped stopped holding what it
// held, which is no leak. A program that finished with its own nonzero exit, process.exitCode set to 3 say, finished,
// so it is asked. A process.exit(3) is asked too, but it ends in _exit (adamic_process_exit_now), past the check
// LeakSanitizer runs at exit, so its leak run reports nothing: intentional teardown, as leak_check has it.
func leakCheckStopped(native observation) bool {
	switch {
	case native.Exit == 70:
		// A ruled stop: adamic_panic writes its line and exits 70 where the program stands. An uncaught throw is
		// one: the native runtime's adamic_uncaught panics with String(error), and on Node
		// go/tests/oracle/node/adamic.mjs's uncaughtException handler writes the same line and exits 70, so an uncaught
		// throw that agrees is exit 70 on all three runs, and nothing tells it from any other ruled stop. A program's
		// own process.exit(70) reads as one too.
		return true
	case memoryUnsafe(native):
		// A sanitizer's report or a signal: the judgment already reads the program as a memory error, whatever a second
		// run would say, so none is made. A report doesn't always end its program, since UBSan's runtime error runs on.
		return true
	}
	return false
}

// leakDetectionOn is the comparison's environment with detect_leaks=0 turned to detect_leaks=1, or an error unless
// exactly one variable held it: a spelling the replacement misses would leave the leak run with leak detection off.
func leakDetectionOn(comparison []string) ([]string, error) {
	env := make([]string, len(comparison))
	changed := 0
	for index, variable := range comparison {
		env[index] = strings.Replace(variable, "detect_leaks=0", "detect_leaks=1", 1)
		if env[index] != variable {
			changed++
		}
	}
	if changed != 1 {
		return nil, fmt.Errorf(
			"the leak run's environment turned detect_leaks=0 on in %d variables of %q, want exactly 1",
			changed,
			comparison,
		)
	}
	return env, nil
}

// pendingSidecar is a pending sidecar's message, the form go/tests/oracle's review test holds it to (reviewPending in
// go/tests/oracle/review_test.go): awaits #<task>: <reason>, or awaits <branch>: <reason>.
var pendingSidecar = regexp.MustCompile(`^awaits (#[0-9a-z]{6,9}|[A-Za-z0-9_./-]+): [^\r\n]+$`)

// pendingTask is the task a program's pending sidecar names, without its #, or "" when it has no sidecar, or one that
// names a branch or isn't of the form. The sidecar is the program's name without its extension, plus .pending, beside
// it in head. Only a task excuses: the run is sealed and can't ask whether it is open, so the report names it and its
// reader checks. A branch names no task to check, so its program disagrees.
func pendingTask(headTree, path string) (string, error) {
	data, readError := os.ReadFile(filepath.Join(headTree, strings.TrimSuffix(path, filepath.Ext(path))+".pending"))
	if errors.Is(readError, os.ErrNotExist) {
		return "", nil
	}
	if readError != nil {
		return "", readError
	}
	match := pendingSidecar.FindStringSubmatch(strings.TrimSuffix(string(data), "\n"))
	if match == nil || !strings.HasPrefix(match[1], "#") {
		return "", nil
	}
	return strings.TrimPrefix(match[1], "#"), nil
}

// openTaskId is a task's id as --open-tasks writes it: the form a pending sidecar names, without its #.
var openTaskId = regexp.MustCompile(`^[0-9a-z]{6,9}$`)

// readOpenTasks reads --open-tasks: one task id a line, without its #, blank lines skipped. An empty file is a run at
// which no task is open, so no sidecar excuses anything. A line that isn't an id is refused, so a list written in the
// wrong form, which would otherwise read as every task closed or open, stops the run before it starts.
func readOpenTasks(path string) (map[string]bool, error) {
	data, readError := os.ReadFile(path)
	if readError != nil {
		return nil, fmt.Errorf("reading --open-tasks: %w", readError)
	}
	open := map[string]bool{}
	for number, line := range strings.Split(string(data), "\n") {
		id := strings.TrimSpace(line)
		if id == "" {
			continue
		}
		if !openTaskId.MatchString(id) {
			return nil, fmt.Errorf(
				"--open-tasks %s:%d: %q is no task id (one a line, without its #)",
				path,
				number+1,
				id,
			)
		}
		open[id] = true
	}
	return open, nil
}

// outcomeHash is hex SHA-256 over Node's, then JavaScript's, then native's exit, stdout and stderr, in that order.
// Each field is written as its length, a colon and its bytes, so no output can be read as the end of one field and the
// start of the next, and a byte moved from one stream to another changes the hash. The checkout the run judged, root,
// is written {root} in stdout and stderr first, as a held stop's row writes it: a program whose stop names its own
// file names it inside the run's random scratch directory, so without it that program's hash would change every day
// and bury the changes the hash is there to show.
func outcomeHash(root string, node, javascript, native observation) string {
	// An empty root would write {root} between every byte, so only a named checkout is written.
	rooted := func(output string) string {
		if root == "" {
			return output
		}
		return strings.ReplaceAll(output, root, "{root}")
	}
	digest := sha256.New()
	for _, run := range []observation{node, javascript, native} {
		for _, field := range []string{strconv.Itoa(run.Exit), rooted(run.Stdout), rooted(run.Stderr)} {
			fmt.Fprintf(digest, "%d:%s", len(field), field)
		}
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// sanitizerNames are the sanitizers whose report in a native run's stderr makes a disagreement memory-unsafe. Each
// names itself in its report: AddressSanitizer's `ERROR` line, UndefinedBehaviorSanitizer's `SUMMARY`. LeakSanitizer
// is not among them: the comparison run has detect_leaks=0, as the oracle's comparison run has (go/tests/oracle's
// nativelyUncached), so it stays leak-free for every ruled stop's exact stderr, since a program that stops with exit 70
// still holds what it held. Leaks are judged by the leak pass instead, a second run with detect_leaks=1 of each
// program that agreed and finished (leakCheckStopped, leakRunUnsafe).
var sanitizerNames = []string{"AddressSanitizer", "UndefinedBehaviorSanitizer"}

// leakSanitizerReport opens LeakSanitizer's report, as the oracle's nativelyCheckingLeaks reads it. Its fatal error,
// leak detection failing to run at all, doesn't hold it.
const leakSanitizerReport = "ERROR: LeakSanitizer"

// leakRunUnsafe says the leak pass's run shows LeakSanitizer's report, or anything memoryUnsafe reads in a native run:
// it is the comparison's binary, so a sanitizer's report or a signal there is the program's as much as a leak is.
func leakRunUnsafe(leak observation) bool {
	return strings.Contains(leak.Stderr, leakSanitizerReport) || memoryUnsafe(leak)
}

// memoryUnsafe says a native run shows a sanitizer's report, or died on a signal, which execute records as a crash
// (a negative exit with no other error). A timeout is never one: execute records it as a timeout.
func memoryUnsafe(native observation) bool {
	if native.Error == "crash" {
		return true
	}
	for _, name := range sanitizerNames {
		if strings.Contains(native.Stderr, name) {
			return true
		}
	}
	return false
}

// disagreementLine names a disagreeing program, then Node's, JavaScript's and native's exit codes, then, for stdout
// and for stderr where the three differ, the first line at which they do, as each has it, and memory-unsafe when it
// is.
func disagreementLine(record entry, unsafe bool) string {
	line := fmt.Sprintf(
		"disagreeing %s: exit node %s, javascript %s, native %s",
		record.Path,
		exitText(*record.Node),
		exitText(*record.JavaScript),
		exitText(*record.Native),
	)
	for _, stream := range []struct {
		name                     string
		node, javascript, native string
	}{
		{"stdout", record.Node.Stdout, record.JavaScript.Stdout, record.Native.Stdout},
		{"stderr", record.Node.Stderr, record.JavaScript.Stderr, record.Native.Stderr},
	} {
		if shown := firstDifferentLine(stream.node, stream.javascript, stream.native); shown != nil {
			line += fmt.Sprintf("; %s node %s, javascript %s, native %s", stream.name, shown[0], shown[1], shown[2])
		}
	}
	if unsafe {
		line += "; memory-unsafe"
	}
	return line
}

// exitText is a run's exit code, and its execution error when it had one, so a timeout or a failed build reads as
// one rather than as a bare -1.
func exitText(observation observation) string {
	if observation.Error != "" {
		return strconv.Itoa(observation.Exit) + " (" + observation.Error + ")"
	}
	return strconv.Itoa(observation.Exit)
}

// firstDifferentLine is the first line at which outputs aren't all alike, as each has it, quoted, with "end" for an
// output that ended before it; nil when they are the same bytes. An output with a trailing newline holds one more,
// empty, line than one without, so the two differ there.
func firstDifferentLine(outputs ...string) []string {
	split := make([][]string, len(outputs))
	longest := 0
	for index, output := range outputs {
		split[index] = strings.Split(output, "\n")
		longest = max(longest, len(split[index]))
	}
	for at := 0; at < longest; at++ {
		shown := make([]string, len(outputs))
		for index := range outputs {
			shown[index] = "end"
			if at < len(split[index]) {
				shown[index] = strconv.Quote(split[index][at])
			}
		}
		for _, other := range shown[1:] {
			if other != shown[0] {
				return shown
			}
		}
	}
	return nil
}
