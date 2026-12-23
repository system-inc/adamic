// Command adamic-admission-delta checks changes in the compiler's admission set.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

type observation struct {
	WallSeconds float64 `json:"wall_seconds"`
	Exit        int     `json:"exit"`
	Stdout      string  `json:"stdout"`
	Stderr      string  `json:"stderr"`
	Error       string  `json:"error,omitempty"`
}
type program struct {
	Path string `json:"path"`
	Blob string `json:"blob"`
}
type corpus struct {
	Name     string    `json:"name"`
	Programs []program `json:"programs"`
}
type manifest struct {
	Sha       string   `json:"sha"`
	Generator string   `json:"generator"`
	Corpora   []corpus `json:"corpora"`
}
type entry struct {
	AppleImport    bool   `json:"apple_import"`
	PlatformReason string `json:"platform_reason,omitempty"`
	program
	Corpus                 string       `json:"corpus"`
	Class                  string       `json:"class"`
	CrashFixed             bool         `json:"crash_fixed,omitempty"`
	Base                   observation  `json:"base_compile"`
	Head                   observation  `json:"compile"`
	Node                   *observation `json:"node"`
	JavaScript             *observation `json:"javascript"`
	Native                 *observation `json:"native"`
	JavaScriptCompile      *observation `json:"javascript_compile,omitempty"`
	NativeCompile          *observation `json:"native_compile,omitempty"`
	BaseNativeCompile      *observation `json:"base_native_compile,omitempty"`
	Agree                  *bool        `json:"agree"`
	NegativeRelated        bool         `json:"negative_related"`
	NegativeWitness        bool         `json:"negative_witness"`
	NotYetRelated          bool         `json:"notyet_related"`
	RuledRuntimeStop       bool         `json:"ruled_runtime_stop"`
	RuledBackendDivergence bool         `json:"ruled_backend_divergence"`
	RepairAgree            *bool        `json:"repair_agree,omitempty"`
	Sampled                bool         `json:"sampled"`
	VoidReason             string       `json:"void_reason,omitempty"`
	// TimedOut is every runtime command of this program's run, or its repair's, that hit its timeout, before the
	// one retry (#pajbaba); Retried says the run was retried alone because of it.
	TimedOut []string `json:"timed_out,omitempty"`
	Retried  bool     `json:"retried,omitempty"`
	// HeldStop says the delta passed this newly run program as a held stop: a both-stop at a held-stops.json row's
	// path with that row's exact stderr, by heldStopList.holds. The agreement mode never sets it: it counts the same
	// run as a checked stop of its own.
	HeldStop bool `json:"held_stop"`
	// MemoryUnsafe says the delta failed this program for a memory error in its run, or its repair's.
	MemoryUnsafe bool `json:"memory_unsafe,omitempty"`
	// RepairNative is a negative witness's repair's native run, kept only when it shows a memory error.
	RepairNative *observation `json:"repair_native,omitempty"`
	// Hung says which of ours didn't finish alone, under its long limit, where Node finished inside the ordinary one.
	Hung string `json:"hung,omitempty"`
}
type report struct {
	DarwinCount                 int                `json:"darwin_count"`
	DarwinPaths                 []string           `json:"darwin_paths"`
	NegativeWitnessCount        int                `json:"negative_witness_count"`
	AcceptedWitnesses           int                `json:"accepted_witnesses"`
	NodeAgreements              int                `json:"node_agreements"`
	RuntimeNotYetCount          int                `json:"runtime_notyet_count"`
	RuledRuntimeStops           int                `json:"ruled_runtime_stops"`
	RuledRuntimeStopPaths       []string           `json:"ruled_runtime_stop_paths"`
	StaleRuntimeStops           []string           `json:"stale_runtime_stops"`
	PendingRuntimeStops         []string           `json:"pending_runtime_stops"`
	BackendDivergenceCount      int                `json:"backend_divergence_count"`
	RuledBackendDivergences     int                `json:"ruled_backend_divergences"`
	RuledBackendDivergencePaths []string           `json:"ruled_backend_divergence_paths"`
	CorpusFilter                string             `json:"corpus_filter"`
	Shard                       string             `json:"shard"`
	CompleteCorpus              bool               `json:"complete_corpus"`
	Phases                      map[string]float64 `json:"phase_seconds"`
	Workers                     int                `json:"workers"`
	Classification              string             `json:"classification"`
	Diff                        []program          `json:"diff"`
	DiffCount                   int                `json:"diff_count"`
	DiffTsUnmatched             []string           `json:"diff_ts_unmatched"`
	CompileTimeoutSeconds       float64            `json:"compile_timeout_seconds"`
	RuntimeTimeoutSeconds       float64            `json:"runtime_timeout_seconds"`
	Base                        string             `json:"base"`
	Head                        string             `json:"head"`
	GeneratorRevision           string             `json:"generator_revision"`
	GeneratorBlob               string             `json:"generator_blob"`
	ManifestBlob                string             `json:"manifest_blob"`
	Admitted                    int                `json:"admitted"`
	Programs                    []entry            `json:"programs"`
	Verdict                     string             `json:"verdict"`
	Void                        bool               `json:"void"`
	VoidReason                  string             `json:"void_reason,omitempty"`
	Corpora                     []corpus           `json:"corpora"`
	SamplingSeed                string             `json:"sampling_seed"`
	SeedGiven                   bool               `json:"seed_given"`
	SamplingSize                int                `json:"sampling_size"`
	Omitted                     int                `json:"omitted"`
	BudgetSeconds               float64            `json:"budget_seconds"`
	BudgetUsedSeconds           float64            `json:"budget_used_seconds"`
	// TimedOutRuns is how many runs, a program's or a repair's, hit a runtime timeout; RetriedRuns how many of them
	// were retried alone; StillTimedOutRuns how many timed out again and voided their program (#pajbaba).
	TimedOutRuns      int `json:"timed_out_runs"`
	RetriedRuns       int `json:"retried_runs"`
	StillTimedOutRuns int `json:"still_timed_out_runs"`
	// AdmittedPaths names every program Admitted counts, the diff's and every other corpus's alike, sorted.
	AdmittedPaths []string `json:"admitted_paths"`
	// CrashFixedPaths names every program the compiler crashed on at base and doesn't at head, sorted; each is
	// judged by head alone, so one newly accepted is held to Node as any admission is (#ppgk12h).
	CrashFixedPaths []string `json:"crash_fixed_paths"`
	// HeldStopCount is held-stops.json's rows; HeldStops counts the programs the run passed as one, named in
	// HeldStopPaths.
	HeldStopCount int      `json:"held_stop_count"`
	HeldStops     int      `json:"held_stops"`
	HeldStopPaths []string `json:"held_stop_paths"`
	// MemoryUnsafePaths names every program whose run, or whose repair's run, shows a memory error. Each fails.
	MemoryUnsafePaths []string `json:"memory_unsafe_paths"`
	// RanAgain names each program that timed out and ran again alone, and how long each took (#8hmv3q9).
	RanAgain []ranAgain `json:"ran_again"`
}

// jsonTypesTool is how a run finds head's JSON types tool: the one --json-types names, else head's
// go/tests/oracle/node/json_types.go built and cached by head's sha.
func jsonTypesTool(root, scratch, head, given string) func() (string, error) {
	return func() (string, error) {
		if given != "" {
			return filepath.Abs(given)
		}
		return cachedJsonTypes(root, scratch, head)
	}
}

// alternateObjectDirectories is --objects, each directory whole, joined as git reads GIT_ALTERNATE_OBJECT_DIRECTORIES,
// or "" when none is named. Every git the run starts reads objects there beside its repository's own, so a head held
// only by a history laid beside the checkout, as on Loom's integrate road, resolves, diffs and checks out in the
// checkout's repository, which holds the base alone (#em5nzq6). run sets it once, before any git runs.
var alternateObjectDirectories string

func execute(dir string, limit time.Duration, name string, arguments ...string) observation {
	return executeWith(dir, limit, nil, name, arguments...)
}

// executeWith is execute with env appended to the command's environment, the process's own when the command has no
// other. exec keeps the last of two values for one name, so an env entry wins over the process's.
func executeWith(dir string, limit time.Duration, env []string, name string, arguments ...string) observation {
	timeoutContext, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.Dir = dir
	if name == "git" {
		command.Env = toolchain.GitEnvironment("TZ=UTC")
		if alternateObjectDirectories != "" {
			command.Env = append(command.Env, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+alternateObjectDirectories)
		}
	}
	if filepath.Base(name) == "npm" {
		command.Env = toolchain.Environment(npmConfiguration(os.Environ())...)
	}
	if len(arguments) > 0 && arguments[0] == "admission-lower" {
		command.Env = append(os.Environ(), "GOMAXPROCS=1")
	}
	if len(env) > 0 {
		if command.Env == nil {
			command.Env = os.Environ()
		}
		command.Env = append(command.Env, env...)
	}
	// Capture runs it in its own process group, kills the group when ctx ends or the command exits, and reads each
	// stream to its end, so no timer decides when the output is whole (#n3gk22h).
	started := time.Now()
	out, errout, captureError := child_guard.Capture(timeoutContext, command)
	observation := observation{Stdout: string(out), Stderr: string(errout), WallSeconds: time.Since(started).Seconds()}
	if captureError != nil {
		observation.Exit = -1
		if exitError, ok := captureError.(*exec.ExitError); ok {
			observation.Exit = exitError.ExitCode()
		} else {
			observation.Error = captureError.Error()
		}
	}
	if timeoutContext.Err() != nil {
		observation.Error = "timeout"
	} else if observation.Exit < 0 && observation.Error == "" {
		observation.Error = "crash"
	}
	return observation
}

func git(dir string, arguments ...string) (string, error) {
	observation := execute(dir, 60*time.Second, "git", arguments...)
	if observation.Exit != 0 || observation.Error != "" {
		return "", fmt.Errorf("git %v: %s %s", arguments, observation.Error, observation.Stderr)
	}
	return strings.TrimSpace(observation.Stdout), nil
}

// crashed is any crash: a signal, a Go panic or a runtime fatal error.
func crashed(observation observation) bool {
	return observation.Error == "crash" ||
		strings.Contains(observation.Stderr, "panic:") ||
		strings.Contains(observation.Stderr, "fatal error:")
}

// compilerCrash is the compiler's own crash, read from its output: a Go panic, or exit 4 with "adamic: compiler
// bug" (#wjz8bc3). A signal or a runtime fatal error (an out-of-memory kill) may be the box's, never this.
func compilerCrash(observation observation) bool {
	return observation.Error == "" &&
		((strings.Contains(observation.Stderr, "panic:") && !strings.Contains(observation.Stderr, "fatal error:")) ||
			(observation.Exit == 4 && strings.Contains(observation.Stderr, "adamic: compiler bug")))
}

// crashFixed is a program the compiler crashed on at base and doesn't at head.
func crashFixed(base, head observation) bool {
	return compilerCrash(base) && !crashed(head) && head.Error == ""
}

func compileClass(observation observation) string {
	if observation.Error != "" ||
		observation.Exit < 0 ||
		strings.Contains(observation.Stderr, "panic:") ||
		strings.Contains(observation.Stderr, "fatal error:") {
		return "error"
	}
	if observation.Exit == 0 {
		return "accepted"
	}
	if observation.Exit == 1 && (strings.Contains(observation.Stderr, "stage 0 can't lower") ||
		strings.Contains(observation.Stderr, "Adamic 0.1 refuses") ||
		strings.Contains(observation.Stderr, "error TS")) {
		return "refused"
	}
	return "error"
}
func classify(left, right observation) string {
	if left.Error == "timeout" || right.Error == "timeout" {
		return "compiler-timeout"
	}
	// A crash this change fixes is judged by head alone (Compiler's rule on #ppgk12h): newly accepted is held to
	// Node as every admission is, and it's counted on its own line, "crashes fixed".
	if crashFixed(left, right) {
		if class := compileClass(right); class != "error" {
			return "newly-" + class
		}
		return "compiler-error"
	}
	for _, observation := range []observation{left, right} {
		if crashed(observation) {
			return "compiler-crash"
		}
	}
	x, y := compileClass(left), compileClass(right)
	if x == "error" || y == "error" {
		return "compiler-error"
	}
	if x == y {
		return x + "-by-both"
	}
	if y == "accepted" {
		return "newly-accepted"
	}
	return "newly-refused"
}

// errorVoid is a run that proved nothing about the change: a timeout or a missing native toolchain says the machine
// was slow or unprovisioned, so the judge reruns it instead of charging the change. A mismatch or an unrecognised
// compiler error is never void.
var errorVoid = errors.New("admission delta is void")

func main() {
	os.Exit(exitCode(run(os.Args[1:])))
}

// exitCode is 0 for a run that held, 3 for a void one and 1 for anything else, printing the error.
func exitCode(runError error) int {
	if runError == nil {
		return 0
	}
	// Ignored: the exit code below already says the run failed or was void, and a stderr that can't be written has
	// nowhere left to say that this write failed.
	fmt.Fprintln(os.Stderr, runError)
	if errors.Is(runError, errorVoid) {
		return 3
	}
	return 1
}
func run(arguments []string) error {
	flags := flag.NewFlagSet("adamic-admission-delta", flag.ContinueOnError)
	base := flags.String("base", "", "base revision")
	head := flags.String("head", "HEAD", "head revision")
	baseBinary := flags.String("base-binary", "", "built base compiler")
	baseLowerBinary := flags.String("base-lower-binary", "", "base compiler with admission-lower adapter")
	headLowerBinary := flags.String("head-lower-binary", "", "head compiler with admission-lower adapter")
	headBinary := flags.String("head-binary", "", "built head compiler")
	jsonTypesBinary := flags.String(
		"json-types",
		"",
		"built head go/tests/oracle/node/json_types.go, which Node's run of a JSON program needs (built from head when absent)",
	)
	negativePath := flags.String(
		"negative-witnesses",
		"go/tests/admission/negative-witnesses.json",
		"ruled content-hash negative witnesses",
	)
	runtimeNotYetPath := flags.String(
		"runtime-notyet-stops",
		"go/tests/admission/runtime-notyet-stops.json",
		"ruled content-hash run-time NotYet stops",
	)
	backendDivergencesPath := flags.String(
		"backend-divergences",
		"go/tests/oracle/testdata/backend_divergences.json",
		"ruled backend divergences, the rows go/tests/oracle pins",
	)
	heldStopsPath := flags.String(
		"held-stops",
		"go/tests/admission/held-stops.json",
		"both-stops a test holds, by exact path and stderr, which --agreement counts as checked stops and the delta "+
			"passes as held stops",
	)
	openTasksPath := flags.String(
		"open-tasks",
		"",
		"the tasks still open when the run was asked, one id a line without its #; --agreement requires it, and a pending sidecar naming any other task excuses nothing",
	)
	objects := flags.String(
		"objects",
		"",
		"object directories, separated as PATH is, that git reads beside the checkout's repository's own, such as a "+
			"history's that holds a head the checkout's repository lacks",
	)
	modules := flags.String(
		"modules",
		"",
		"the directory a history keeps its submodules' repositories in, <its git directory>/modules, each by its "+
			".gitmodules name, where a revision's pinned submodule is read from when the checkout holds no repository "+
			"of it and its files aren't laid at that pin",
	)
	manifestPath := flags.String("manifest", "", "pinned JSON corpus manifest")
	generator := flags.String("manifest-generator", "", "generator path at head")
	generatorRevision := flags.String("manifest-generator-revision", "", "generator source revision, defaults to head")
	corpusDirectory := flags.String("corpus", "", "ad hoc corpus directory relative to head")
	corpusFilter := flags.String("corpus-filter", "", "comma-separated corpus names; diff is always included")
	shard := flags.String("shard", "", "partition non-diff inputs as i/N, 1-based")
	budget := flags.Float64("budget", 0, "runtime budget in seconds; 0 means all, witnesses always run")
	asJson := flags.Bool("json", false, "emit JSON to stdout")
	limit := flags.Duration("timeout", 10*time.Second, "per-runtime command timeout")
	aloneTimeout := flags.Duration("alone-timeout", aloneRunLimit, "a run's limit when a timed-out program runs alone")
	aloneBuildTimeout := flags.Duration(
		"alone-compile-timeout",
		aloneCompileLimit,
		"a compile's limit when a timed-out program runs alone",
	)
	aloneTotal := flags.Duration("alone-budget", aloneBudget, "the bound on every run alone together")
	workers := flags.Int("workers", runtime.GOMAXPROCS(0), "parallel classification workers")
	compileLimit := flags.Duration("compile-timeout", 45*time.Second, "per-program compiler timeout")
	givenSeed := flags.String("seed", "", "hex sampling seed, at least 8 bytes, in place of head's SHA-256")
	agreement := flags.Bool(
		"agreement",
		false,
		"run every program head accepts on Node and both backends, sanitized, with no base; --shard is then k/n by manifest order",
	)
	if parseError := flags.Parse(arguments); parseError != nil {
		return parseError
	}
	given := map[string]bool{}
	flags.Visit(func(visited *flag.Flag) { given[visited.Name] = true })
	if *agreement {
		if agreementUsageError := agreementUsage(given, *manifestPath, *shard); agreementUsageError != nil {
			return agreementUsageError
		}
	} else if given["open-tasks"] {
		// Only the agreement mode reads a pending sidecar, so only it reads which tasks are open.
		return fmt.Errorf("--open-tasks is read only by --agreement")
	} else if *base == "" {
		return fmt.Errorf("--base is required")
	}
	if *budget < 0 {
		return fmt.Errorf("budget must be nonnegative")
	}
	if *workers < 1 {
		return fmt.Errorf("workers must be positive")
	}
	if *limit <= 0 || *compileLimit <= 0 || *aloneTimeout <= 0 || *aloneBuildTimeout <= 0 {
		return fmt.Errorf("timeout must be positive")
	}
	// A bound of zero runs nothing again.
	if *aloneTotal < 0 {
		return fmt.Errorf("alone budget must be nonnegative")
	}
	if *givenSeed != "" {
		if _, samplingSeedError := samplingSeed("", *givenSeed); samplingSeedError != nil {
			return samplingSeedError
		}
	}
	objectDirectories, objectDirectoriesError := wholeObjectDirectories(*objects)
	if objectDirectoriesError != nil {
		return objectDirectoriesError
	}
	alternateObjectDirectories = objectDirectories
	// A history laid with no modules/, as one whose commit pins nothing is, is named all the same: each pin looked for
	// there is then said absent beside every other place looked in.
	if *modules != "" {
		wholeModules, absoluteError := filepath.Abs(*modules)
		if absoluteError != nil {
			return fmt.Errorf("--modules: %w", absoluteError)
		}
		historyModules = wholeModules
	}
	root, rootError := git(".", "rev-parse", "--show-toplevel")
	if rootError != nil {
		return rootError
	}
	negatives, readNegativeWitnessesError := readNegativeWitnesses(*negativePath)
	if readNegativeWitnessesError != nil {
		return readNegativeWitnessesError
	}
	if _, writeError := fmt.Fprintf(
		os.Stderr,
		"negative witnesses: %d\n",
		len(negatives.Witnesses),
	); writeError != nil {
		return fmt.Errorf("writing the negative witnesses' count: %w", writeError)
	}
	runtimeStops, readRuntimeNotYetStopsError := readRuntimeNotYetStops(*runtimeNotYetPath)
	if readRuntimeNotYetStopsError != nil {
		return readRuntimeNotYetStopsError
	}
	// A run-time NotYet is a separate ruling from a type lie, never inside the witness list.
	for hash := range runtimeStops.Stops {
		if _, listed := negatives.Witnesses[hash]; listed {
			return fmt.Errorf("program listed both as a negative witness and as a run-time NotYet: %s", hash)
		}
	}
	divergences, readRuledBackendDivergencesError := readRuledBackendDivergences(*backendDivergencesPath)
	if readRuledBackendDivergencesError != nil {
		return readRuledBackendDivergencesError
	}
	// Both modes read the held stops and judge a both-stop by one function (heldStopList.holds), so the daily and the
	// gate hold a stop to one rule (#ga8cxre): the agreement mode counts it a checked stop, the delta passes a newly
	// accepted one as a held stop.
	heldStops, readHeldStopsError := readHeldStops(*heldStopsPath)
	if readHeldStopsError != nil {
		return readHeldStopsError
	}
	if _, writeError := fmt.Fprintf(os.Stderr, "held stops: %d\n", len(heldStops.Stops)); writeError != nil {
		return fmt.Errorf("writing the held stops' count: %w", writeError)
	}
	if *agreement {
		openTasks, readOpenTasksError := readOpenTasks(*openTasksPath)
		if readOpenTasksError != nil {
			return readOpenTasksError
		}
		if _, writeError := fmt.Fprintf(os.Stderr, "open tasks: %d\n", len(openTasks)); writeError != nil {
			return fmt.Errorf("writing the open tasks' count: %w", writeError)
		}
		return runAgreement(agreementRun{
			root:            root,
			head:            *head,
			headBinary:      *headBinary,
			headLowerBinary: *headLowerBinary,
			manifestPath:    *manifestPath,
			shard:           *shard,
			asJson:          *asJson,
			limit:           *limit,
			compileLimit:    *compileLimit,
			aloneTimeout:    *aloneTimeout,
			aloneBuild:      *aloneBuildTimeout,
			aloneBudget:     *aloneTotal,
			workers:         *workers,
			negatives:       negatives,
			runtimeStops:    runtimeStops,
			divergences:     divergences,
			heldStops:       heldStops,
			openTasks:       openTasks,
			jsonTypesBinary: *jsonTypesBinary,
		})
	}
	startedAll := time.Now()
	result := report{
		Programs:                    []entry{},
		RuledRuntimeStopPaths:       []string{},
		StaleRuntimeStops:           []string{},
		PendingRuntimeStops:         []string{},
		RuledBackendDivergencePaths: []string{},
		HeldStopPaths:               []string{},
		MemoryUnsafePaths:           []string{},
		Verdict:                     "pass",
		Phases:                      map[string]float64{},
		Workers:                     *workers,
		Classification:              "lowering-only",
	}
	result.NegativeWitnessCount = len(negatives.Witnesses)
	result.RuntimeNotYetCount = len(runtimeStops.Stops)
	result.BackendDivergenceCount = len(divergences.Divergences)
	result.HeldStopCount = len(heldStops.Stops)
	var commitError error
	result.Base, commitError = git(root, "rev-parse", *base+"^{commit}")
	if commitError != nil {
		return commitError
	}
	result.Head, commitError = git(root, "rev-parse", *head+"^{commit}")
	if commitError != nil {
		return commitError
	}
	scratch, temporaryDirectoryError := os.MkdirTemp("", "admission-delta-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// Ignored: the verdict is decided before this runs, and a scratch directory left behind holds only this run's
	// checkouts and builds, which no later run reads.
	defer os.RemoveAll(scratch)
	checkout := func(sha, name string) (string, error) {
		path := filepath.Join(scratch, name)
		_, gitError := git(root, "worktree", "add", "--detach", path, sha)
		return path, gitError
	}
	phaseStarted := time.Now()
	headTree, checkoutError := checkout(result.Head, "head")
	if checkoutError != nil {
		return checkoutError
	}
	// Ignored: the verdict is decided before this runs, and a worktree still registered once the scratch directory
	// holding it is removed is one git prunes; every run checks out into a fresh scratch directory, so none collides.
	defer git(root, "worktree", "remove", "--force", headTree)
	result.Phases["checkout"] = time.Since(phaseStarted).Seconds()
	provisionStarted := time.Now()
	if prepareCheckoutError := prepareCheckout(root, headTree); prepareCheckoutError != nil {
		return prepareCheckoutError
	}
	result.Phases["provision"] = time.Since(provisionStarted).Seconds()
	result.Phases["checkout_and_provision"] = time.Since(phaseStarted).Seconds()
	phaseStarted = time.Now()
	build := func(sha, name, supplied string) (string, error) {
		if supplied != "" {
			return filepath.Abs(supplied)
		}
		return cachedCompiler(root, scratch, sha, name)
	}
	baseCompiler, baseBuildError := build(result.Base, "base-build", *baseBinary)
	if baseBuildError != nil {
		return baseBuildError
	}
	baseLower := baseCompiler
	var baseLowerError error
	if *baseLowerBinary != "" {
		baseLower, baseLowerError = filepath.Abs(*baseLowerBinary)
	} else if *baseBinary != "" {
		baseLower, baseLowerError = cachedCompiler(root, scratch, result.Base, "base-lower-build")
	}
	if baseLowerError != nil {
		return baseLowerError
	}
	result.Phases["base_build"] = time.Since(phaseStarted).Seconds()
	phaseStarted = time.Now()
	headCompiler := baseCompiler
	var headBuildError error
	if result.Base != result.Head || *baseBinary != "" || *headBinary != "" {
		headCompiler, headBuildError = build(result.Head, "head-build", *headBinary)
	}
	if headBuildError != nil {
		return headBuildError
	}
	headLower := headCompiler
	var headLowerError error
	if *headLowerBinary != "" {
		headLower, headLowerError = filepath.Abs(*headLowerBinary)
	} else if *headBinary != "" || *baseBinary != "" {
		headLower, headLowerError = cachedCompiler(root, scratch, result.Head, "head-lower-build")
	}
	if headLowerError != nil {
		return headLowerError
	}
	result.Phases["head_build"] = time.Since(phaseStarted).Seconds()
	phaseStarted = time.Now()
	var manifest manifest
	if *manifestPath != "" {
		data, readError := os.ReadFile(*manifestPath)
		if readError != nil {
			return readError
		}
		if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
			return decodeError
		}
		if manifest.Sha != result.Head {
			return fmt.Errorf("manifest sha %s differs from head %s", manifest.Sha, result.Head)
		}
		var manifestBlobError error
		result.ManifestBlob, manifestBlobError = git(root, "hash-object", *manifestPath)
		if manifestBlobError != nil {
			return manifestBlobError
		}
	} else if *corpusDirectory != "" {
		adhocCorpus := corpus{Name: "adhoc", Programs: []program{}}
		cleanCorpus := filepath.Clean(*corpusDirectory)
		if filepath.IsAbs(cleanCorpus) || cleanCorpus == ".." || strings.HasPrefix(cleanCorpus, "../") {
			return fmt.Errorf("corpus must be inside head checkout")
		}
		start := filepath.Join(headTree, cleanCorpus)
		walkError := filepath.WalkDir(start, func(path string, entry os.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			if !entry.IsDir() && (strings.HasSuffix(path, ".a") || strings.HasSuffix(path, ".ts")) {
				rel, relativePathError := filepath.Rel(headTree, path)
				if relativePathError != nil {
					return relativePathError
				}
				blob, gitError := git(root, "rev-parse", result.Head+":"+filepath.ToSlash(rel))
				if gitError != nil {
					return gitError
				}
				adhocCorpus.Programs = append(adhocCorpus.Programs, program{filepath.ToSlash(rel), blob})
			}
			return nil
		})
		if walkError != nil {
			return walkError
		}
		manifest.Corpora = []corpus{adhocCorpus}
	} else {
		return fmt.Errorf("--manifest or --corpus is required")
	}
	if *generator == "" {
		*generator = manifest.Generator
	}
	if *generator != "" {
		result.GeneratorRevision = result.Head
		if *generatorRevision != "" {
			var generatorRevisionError error
			result.GeneratorRevision, generatorRevisionError = git(root, "rev-parse", *generatorRevision+"^{commit}")
			if generatorRevisionError != nil {
				return generatorRevisionError
			}
		}
		var generatorBlobError error
		result.GeneratorBlob, generatorBlobError = git(
			root,
			"rev-parse",
			result.GeneratorRevision+":"+revisionBlobPath(root, result.GeneratorRevision, *generator),
		)
		if generatorBlobError != nil {
			return generatorBlobError
		}
	}
	for _, corpus := range manifest.Corpora {
		if corpus.Name == "diff" {
			return fmt.Errorf("manifest corpus name diff is reserved for computed revision coverage")
		}
	}
	// Without --manifest no path is a listed program, so every changed .ts is reported as unmatched.
	listed := map[string]bool{}
	if *manifestPath != "" {
		for _, corpus := range manifest.Corpora {
			for _, program := range corpus.Programs {
				listed[program.Path] = true
			}
		}
	}
	var changedProgramsError error
	result.Diff, result.DiffTsUnmatched, changedProgramsError = changedPrograms(root, result.Base, result.Head, listed)
	if changedProgramsError != nil {
		return changedProgramsError
	}
	result.DiffCount = len(result.Diff)
	manifest.Corpora = append([]corpus{{Name: "diff", Programs: result.Diff}}, manifest.Corpora...)
	var selectCorporaError error
	manifest.Corpora, result.CompleteCorpus, selectCorporaError = selectCorpora(manifest.Corpora, *corpusFilter, *shard)
	if selectCorporaError != nil {
		return selectCorporaError
	}
	result.CorpusFilter, result.Shard = *corpusFilter, *shard
	result.Corpora = manifest.Corpora
	seed, samplingSeedError := samplingSeed(result.Head, *givenSeed)
	if samplingSeedError != nil {
		return samplingSeedError
	}
	result.SamplingSeed, result.SeedGiven = hex.EncodeToString(seed), *givenSeed != ""
	result.BudgetSeconds = *budget
	result.CompileTimeoutSeconds = compileLimit.Seconds()
	result.RuntimeTimeoutSeconds = limit.Seconds()
	// held is every program's content hash, so a listed stop no program holds is seen after the run.
	var held map[string]bool
	var verifyProgramsError error
	result.Programs, held, verifyProgramsError = verifyPrograms(
		root,
		headTree,
		result.Head,
		manifest.Corpora,
		negatives,
		runtimeStops,
	)
	if verifyProgramsError != nil {
		return verifyProgramsError
	}
	result.Phases["manifest_and_verification"] = time.Since(phaseStarted).Seconds()
	phaseStarted = time.Now()
	lowerProgram := classifyPrograms(headTree, baseLower, headLower, result.Programs, *workers, *compileLimit)
	// A delta's native builds are release builds, under the run's own limit.
	retries := &aloneRetries{
		runLimit:   max(*aloneTimeout, *limit),
		buildLimit: max(*aloneBuildTimeout, *limit),
		lowerLimit: max(*aloneBuildTimeout, *compileLimit),
		budget:     *aloneTotal,
	}
	retries.lowerAgain(result.Programs, lowerProgram)
	judge := platformJudge{root: root, base: result.Base, head: result.Head, revisions: map[string]*revisionImports{}}
	var voids []string
	for index := range result.Programs {
		record := &result.Programs[index]
		stopped, stopError := judge.stop(record, record.Head, nil)
		if stopError != nil {
			return stopError
		}
		if stopped {
			if record.Class != "darwin" {
				result.Verdict = "fail"
			}
			continue
		}
		if leavingError := judge.leaving(record); leavingError != nil {
			return leavingError
		}
		if record.Head.Exit == 0 && record.Head.Error == "" {
			revision, revisionError := judge.revision(result.Head)
			if revisionError != nil {
				return revisionError
			}
			var appleError error
			record.AppleImport, appleError = revision.apple(record.Path)
			if appleError != nil {
				return appleError
			}
		}
		if record.Class == "newly-accepted" {
			result.Admitted++
		}
		// One the retries had no time for already says so.
		if record.Class == "compiler-timeout" && record.VoidReason == "" {
			record.VoidReason = "compile timeout"
			// Aggregate after native probes: a later darwin stop voids the whole row.
		}
	}
	result.Phases["classification"] = time.Since(phaseStarted).Seconds()
	selected, omitted := sample(result.Programs, seed, *budget, *limit)
	// The native build resolves clang as toolchain.Path does; without it every native observation would be a
	// compilation failure the change didn't cause, so nothing runs and the run is void.
	if len(selected) > 0 {
		if _, pathError := toolchain.Path("clang"); pathError != nil {
			voids = append(voids, "native toolchain missing: "+pathError.Error())
			selected = nil
		}
	}
	result.Omitted = omitted
	if omitted > 0 && result.Verdict == "pass" {
		result.Verdict = "sampled"
	}
	started := time.Now()
	runner := &programRunner{
		headTree:     headTree,
		scratch:      scratch,
		compiler:     headCompiler,
		limit:        *limit,
		negatives:    negatives,
		runtimeStops: runtimeStops,
		divergences:  divergences,
		jsonTypes:    jsonTypesTool(root, scratch, result.Head, *jsonTypesBinary),
	}
	// stopped names each program whose native build stopped for a missing platform, and stale each listed run-time
	// stop that now agrees.
	stopped, stale := map[int]bool{}, map[int]bool{}
	runOne := func(index int) error {
		record := &result.Programs[index]
		record.Sampled = true
		name := fmt.Sprintf("program-%d", index)
		if runner.alone != nil {
			name += "-alone"
		}
		timeouts, runProgramError := runner.runProgram(record, name)
		if runProgramError != nil {
			return runProgramError
		}
		var stopError error
		var judgeProgramError error
		stopped[index], stopError = judge.stop(record, *record.NativeCompile, func() observation {
			output := filepath.Join(scratch, fmt.Sprintf("base-native-%d", index))
			return execute(headTree, *limit, baseCompiler, "build", record.Path, "-o", output)
		})
		if stopError != nil || stopped[index] {
			return stopError
		}
		stale[index], judgeProgramError = runner.judgeProgram(record, index, timeouts)
		return judgeProgramError
	}
	befores := map[int]entry{}
	for _, index := range selected {
		befores[index] = result.Programs[index]
		if runError := runOne(index); runError != nil {
			return runError
		}
	}
	// Every program has had its ordinary run, so each set aside has the box to itself.
	for _, index := range selected {
		record := &result.Programs[index]
		if !record.runsAgain() {
			continue
		}
		if runError := retries.runAlone(runner, record, befores[index], record.TimedOut, func() error {
			return runOne(index)
		}); runError != nil {
			return runError
		}
	}
	for _, index := range selected {
		record := &result.Programs[index]
		if stopped[index] {
			if record.Class != "darwin" {
				result.Verdict = "fail"
			}
			continue
		}
		// A memory error is counted as no agreement and no ruling, and disagrees fails it below.
		if record.memoryError() != nil {
			record.MemoryUnsafe = true
			result.MemoryUnsafePaths = append(result.MemoryUnsafePaths, record.Path)
		} else {
			if *record.Agree {
				result.NodeAgreements++
			}
			if record.NegativeWitness {
				result.AcceptedWitnesses++
			}
			if stale[index] {
				result.StaleRuntimeStops = append(result.StaleRuntimeStops, record.Path)
				result.Verdict = "fail"
			}
			if record.RuledRuntimeStop {
				result.RuledRuntimeStops++
				result.RuledRuntimeStopPaths = append(result.RuledRuntimeStopPaths, record.Path)
			}
			if record.RuledBackendDivergence {
				result.RuledBackendDivergences++
				result.RuledBackendDivergencePaths = append(result.RuledBackendDivergencePaths, record.Path)
			}
			// A disagreement no other ruling passes is a held stop when a test holds it at its row's path with the
			// row's exact stderr, judged as the agreement mode judges a checked stop, so a stop the daily passes never
			// fails the gate, nor the other way round.
			if !*record.Agree && !record.ruled() && heldStops.holds(
				record.Path,
				headTree,
				*record.Node,
				*record.JavaScript,
				*record.Native,
			) {
				record.HeldStop = true
				result.HeldStops++
				result.HeldStopPaths = append(result.HeldStopPaths, record.Path)
			}
		}
		if record.disagrees() {
			if record.VoidReason != "" {
				voids = append(voids, record.Path+": "+record.VoidReason)
			} else {
				result.Verdict = "fail"
			}
		}
	}
	result.TimedOutRuns, result.RetriedRuns, result.StillTimedOutRuns =
		runner.timedOutRuns, runner.retriedRuns, runner.stillTimedOutRuns
	result.RanAgain = append([]ranAgain{}, retries.ran...)
	// A listed stop no program held is judged only in a run that holds every corpus. Its path holding other
	// bytes at head is an edit, stale as an agreeing stop is; a path absent at head is a program not landed
	// yet, said as pending.
	darwinRows := map[string]bool{}
	for _, record := range result.Programs {
		if record.Class == "darwin" {
			darwinRows[record.Path] = true
		}
	}
	if result.CompleteCorpus {
		for hash, stop := range runtimeStops.Stops {
			if held[hash] || darwinRows[stop.Path] {
				continue
			}
			source, readError := os.ReadFile(filepath.Join(headTree, stop.Path))
			if errors.Is(readError, os.ErrNotExist) {
				result.PendingRuntimeStops = append(result.PendingRuntimeStops, stop.Path)
			} else if readError != nil {
				return readError
			} else if contentHash(source) != hash {
				result.StaleRuntimeStops = append(result.StaleRuntimeStops, stop.Path)
				result.Verdict = "fail"
			}
		}
		sort.Strings(result.StaleRuntimeStops)
		sort.Strings(result.PendingRuntimeStops)
	}
	result.Admitted = 0
	result.AdmittedPaths = []string{}
	result.CrashFixedPaths = []string{}
	result.DarwinPaths = []string{}
	for _, record := range result.Programs {
		if record.Class == "compiler-timeout" {
			voids = append(voids, record.Path+": "+record.VoidReason)
		} else if strings.HasPrefix(record.Class, "compiler-") {
			result.Verdict = "fail"
		}
		if record.Class == "newly-accepted" {
			result.Admitted++
			result.AdmittedPaths = append(result.AdmittedPaths, record.Path)
		}
		if record.Class == "darwin" {
			result.DarwinPaths = append(result.DarwinPaths, record.Path)
		}
		if record.CrashFixed {
			result.CrashFixedPaths = append(result.CrashFixedPaths, record.Path)
		}
	}
	sort.Strings(result.DarwinPaths)
	sort.Strings(result.CrashFixedPaths)
	result.DarwinCount = len(result.DarwinPaths)
	sort.Strings(result.MemoryUnsafePaths)
	// summary is the run's counts and named programs for stderr, written at once below, so a stderr that can't take
	// them fails the run rather than leaving a reader a summary cut short.
	var summary strings.Builder
	fmt.Fprintf(&summary, "darwin: %d (unjudged here; judged by the darwin witnesses)\n", result.DarwinCount)
	fmt.Fprintf(&summary, "ruled run-time stops: %d\n", result.RuledRuntimeStops)
	fmt.Fprintf(&summary, "ruled backend divergences: %d\n", result.RuledBackendDivergences)
	fmt.Fprintf(&summary, "held stops passed: %d\n", result.HeldStops)
	fmt.Fprintf(
		&summary,
		"runtime timeouts: %d runs timed out, %d retried alone, %d timed out again\n",
		result.TimedOutRuns,
		result.RetriedRuns,
		result.StillTimedOutRuns,
	)
	for _, line := range retries.lines() {
		fmt.Fprintln(&summary, line)
	}
	for _, record := range result.Programs {
		if record.Hung != "" {
			fmt.Fprintf(&summary, "didn't finish %s: %s\n", record.Path, record.Hung)
		}
	}
	// diff_count is how many programs base..head added or changed, never how many differ from Node, so
	// the line says so (#zhgxzjg, a 24 read as differences).
	fmt.Fprintf(&summary, "changed programs: %d\n", result.DiffCount)
	// A fixed crash is said on its own line, never folded silently into admitted (Compiler on #ppgk12h).
	crashesFixed := map[string]entry{}
	for _, record := range result.Programs {
		if record.CrashFixed {
			crashesFixed[record.Path] = record
		}
	}
	fmt.Fprintf(&summary, "crashes fixed: %d\n", len(result.CrashFixedPaths))
	for _, path := range result.CrashFixedPaths {
		fmt.Fprintf(
			&summary,
			"crash fixed %s (%s): %s at head\n",
			path,
			crashesFixed[path].Corpus,
			crashesFixed[path].Class,
		)
	}
	// A memory error is printed with the whole report its run wrote.
	fmt.Fprintf(&summary, "memory errors: %d\n", len(result.MemoryUnsafePaths))
	for _, record := range result.Programs {
		if native := record.memoryError(); native != nil {
			line, where := record.memoryErrorRecord()
			wrote := strings.TrimRight(native.Stderr, "\n")
			fmt.Fprintf(&summary, "%s%s\n%s\n", disagreementLine(line, true), where, wrote)
		}
	}
	// admitted counts every corpus, not the diff alone, so each admitted program is named with how it was judged:
	// a caller that prints only the diff's rows can't then show fewer than the count (#1zscjp1, J-1x881sm).
	// The lines follow the sorted list, not the corpora's order, so two runs of one delta print them alike.
	sort.Strings(result.AdmittedPaths)
	admitted := map[string]entry{}
	for _, record := range result.Programs {
		if record.Class == "newly-accepted" {
			admitted[record.Path] = record
		}
	}
	fmt.Fprintf(&summary, "admitted: %d\n", result.Admitted)
	for _, path := range result.AdmittedPaths {
		fmt.Fprintf(&summary, "admitted %s (%s): %s\n", path, admitted[path].Corpus, admittedJudgment(admitted[path]))
	}
	if _, writeError := os.Stderr.WriteString(summary.String()); writeError != nil {
		return fmt.Errorf("writing the run's summary: %w", writeError)
	}
	result.SamplingSize = len(selected)
	result.BudgetUsedSeconds = time.Since(started).Seconds()
	result.Phases["runtime"] = result.BudgetUsedSeconds
	if !result.CompleteCorpus && result.Verdict == "pass" {
		result.Verdict = "partial"
	}
	result.VoidReason = strings.Join(voids, "; ")
	if len(voids) > 0 && result.Verdict != "fail" {
		result.Verdict, result.Void = "void", true
	}
	result.Phases["total"] = time.Since(startedAll).Seconds()
	if *asJson {
		if encodeError := json.NewEncoder(os.Stdout).Encode(result); encodeError != nil {
			return encodeError
		}
	} else {
		var text strings.Builder
		fmt.Fprintf(&text, "admitted: %d\nverdict: %s\n", result.Admitted, result.Verdict)
		for _, program := range result.Programs {
			fmt.Fprintf(&text, "%s %s\n", program.Class, program.Path)
		}
		if _, writeError := os.Stdout.WriteString(text.String()); writeError != nil {
			return fmt.Errorf("writing the report: %w", writeError)
		}
	}
	if result.Verdict == "fail" {
		return fmt.Errorf("admission delta failed")
	}
	if result.Void {
		return fmt.Errorf("%w: %s", errorVoid, result.VoidReason)
	}
	return nil
}

// wholeObjectDirectories is listed, the object directories --objects names separated as `PATH` is, each made whole,
// since the run's git runs in several directories and reads a relative one from each, joined again as
// GIT_ALTERNATE_OBJECT_DIRECTORIES reads them. One that isn't a directory refuses the run, which git would otherwise
// pass over with a warning and then fail to find the head in.
func wholeObjectDirectories(listed string) (string, error) {
	var whole []string
	for _, directory := range filepath.SplitList(listed) {
		absolute, absoluteError := filepath.Abs(directory)
		if absoluteError != nil {
			return "", absoluteError
		}
		information, statError := os.Stat(absolute)
		if statError != nil {
			return "", fmt.Errorf("--objects: %w", statError)
		}
		if !information.IsDir() {
			return "", fmt.Errorf("--objects: %s is not a directory", absolute)
		}
		whole = append(whole, absolute)
	}
	return strings.Join(whole, string(os.PathListSeparator)), nil
}

// verifyPrograms holds every program of corpora, in their order, to head: a path outside the checkout, a program
// that isn't a regular file, or a blob that isn't head's refuses the run. Each path makes one entry, its first
// listing's, and a path listed twice with two blobs refuses the run. held is every program's content hash.
func verifyPrograms(
	root, headTree, head string,
	corpora []corpus,
	negatives negativeWitnessList,
	runtimeStops runtimeNotYetStopList,
) ([]entry, map[string]bool, error) {
	programs := []entry{}
	seen := map[string]string{}
	held := map[string]bool{}
	for _, corpus := range corpora {
		for _, program := range corpus.Programs {
			clean := filepath.ToSlash(filepath.Clean(program.Path))
			if filepath.IsAbs(program.Path) || clean == ".." || strings.HasPrefix(clean, "../") {
				return nil, nil, fmt.Errorf("unsafe program path %q", program.Path)
			}
			info, statError := os.Lstat(filepath.Join(headTree, program.Path))
			if statError != nil {
				return nil, nil, statError
			}
			if !info.Mode().IsRegular() {
				return nil, nil, fmt.Errorf("program is not a regular file: %s", program.Path)
			}
			blob, gitError := git(root, "rev-parse", head+":"+program.Path)
			if gitError != nil {
				return nil, nil, gitError
			}
			if blob != program.Blob {
				return nil, nil, fmt.Errorf(
					"blob mismatch for %s: manifest %s head %s",
					program.Path,
					program.Blob,
					blob,
				)
			}
			if previous, exists := seen[program.Path]; exists {
				if previous != program.Blob {
					return nil, nil, fmt.Errorf("conflicting blob for %s", program.Path)
				}
				continue
			}
			seen[program.Path] = program.Blob
			source, readError := os.ReadFile(filepath.Join(headTree, program.Path))
			if readError != nil {
				return nil, nil, readError
			}
			held[contentHash(source)] = true
			programs = append(programs, entry{
				program:         program,
				Corpus:          corpus.Name,
				NegativeRelated: negativeRelated(program.Path, source, negatives),
				NotYetRelated:   runtimeNotYetRelated(program.Path, source, runtimeStops),
			})
		}
	}
	return programs, held, nil
}

// admittedJudgment says in words how an admitted program was judged: agreeing with Node, passing as a ruled
// exception, void, not run because the budget omitted it, or disagreeing.
func admittedJudgment(record entry) string {
	switch {
	case !record.Sampled:
		return "not run on Node, omitted by the budget"
	case record.VoidReason != "":
		return "void, " + record.VoidReason
	case record.Agree == nil:
		return "not judged"
	case record.memoryError() != nil:
		return "a memory error in its native run"
	case record.Hung != "":
		return record.Hung
	case *record.Agree:
		return "agrees with Node"
	case record.NegativeWitness:
		return "a ruled negative witness"
	case record.RuledRuntimeStop:
		return "a ruled run-time stop"
	case record.RuledBackendDivergence:
		return "a ruled backend divergence"
	case record.HeldStop:
		return "a held stop"
	}
	return "disagrees with Node"
}

// timedOut names every one of a run's commands that hit its timeout, in the order they run, or is empty.
func timedOut(node, jsCompile, javascript, nativeCompile, native observation) []string {
	var names []string
	for _, command := range []struct {
		name string
		run  observation
	}{
		{"node", node},
		{"javascript compile", jsCompile},
		{"javascript", javascript},
		{"native compile", nativeCompile},
		{"native", native},
	} {
		if command.run.Error == "timeout" {
			names = append(names, command.name)
		}
	}
	return names
}

// samplingSeed is the given hex seed's bytes, or head's SHA-256 when none is given, so one unit key always samples
// the same programs whatever head is. A seed shorter than the 8 bytes the shuffle reads is refused.
func samplingSeed(head, given string) ([]byte, error) {
	if given == "" {
		digest := sha256.Sum256([]byte(head))
		return digest[:], nil
	}
	seed, decodeStringError := hex.DecodeString(given)
	if decodeStringError != nil || len(seed) < 8 {
		return nil, fmt.Errorf("--seed %q must be hex of at least 8 bytes", given)
	}
	return seed, nil
}

// Each selected program reserves five command timeouts. Diff and witnesses override the budget.
func sample(programs []entry, seed []byte, seconds float64, limit time.Duration) ([]int, int) {
	diff := []int{}
	witnesses := []int{}
	others := []int{}
	for index, program := range programs {
		related := program.NegativeRelated || program.NotYetRelated
		if program.Class == "darwin" ||
			program.Class == "moved-into-darwin" ||
			program.Class == "platform-stop-without-apple" {
			continue
		}
		if program.Class != "newly-accepted" &&
			!((related || program.AppleImport) && program.Head.Exit == 0 && program.Head.Error == "") {
			continue
		}
		if program.Corpus == "diff" {
			diff = append(diff, index)
		} else if program.Corpus == "witnesses" || related || program.AppleImport {
			witnesses = append(witnesses, index)
		} else {
			others = append(others, index)
		}
	}
	sort.Slice(others, func(left, right int) bool { return programs[others[left]].Path < programs[others[right]].Path })
	random := rand.New(rand.NewSource(int64(binary.LittleEndian.Uint64(seed[:8]))))
	random.Shuffle(len(others), func(left, right int) { others[left], others[right] = others[right], others[left] })
	take := len(others)
	if seconds > 0 {
		capacity := int(seconds/(5*limit.Seconds())) - len(diff) - len(witnesses)
		if capacity < 0 {
			capacity = 0
		}
		if take > capacity {
			take = capacity
		}
	}
	return append(append(diff, witnesses...), others[:take]...), len(others) - take
}
func outputsAgree(left, right, observation observation) bool {
	return left.Error == "" &&
		right.Error == "" &&
		observation.Error == "" &&
		left.Exit >= 0 &&
		left.Exit == right.Exit &&
		left.Exit == observation.Exit &&
		left.Stdout == right.Stdout &&
		left.Stdout == observation.Stdout
}

// ruled says a run that disagrees with Node passes as a ruled exception: a negative witness, a run-time stop, a
// backend divergence, or, in the delta, a held stop.
func (record entry) ruled() bool {
	return record.NegativeWitness || record.RuledRuntimeStop || record.RuledBackendDivergence || record.HeldStop
}

// nativePasses says a native run may pass: it did what it was held to, held, and shows no sanitizer's report and no
// signal. Every road to a pass asks here, in every mode, so no agreement and no ruling passes a memory error.
func nativePasses(held bool, native observation) bool {
	return held && !memoryUnsafe(native)
}

// runsAgain says a program's run is set aside to run again alone: a command of it, or of its repair, timed out, and
// it showed no memory error, which is evidence whatever else timed out.
func (record entry) runsAgain() bool {
	return len(record.TimedOut) > 0 && record.memoryError() == nil
}

// memoryError is the native run, the program's or else its repair's, that shows a memory error, or nil.
func (record entry) memoryError() *observation {
	if record.Native != nil && !nativePasses(true, *record.Native) {
		return record.Native
	}
	return record.RepairNative
}

// memoryErrorRecord is record with the run memoryError names as its native run, for the line that prints it, and the
// words that say it was the repair's.
func (record entry) memoryErrorRecord() (entry, string) {
	where := ""
	if record.memoryError() == record.RepairNative {
		where = ", in its repair's run"
	}
	record.Native = record.memoryError()
	return record, where
}

// disagrees says a judged run neither agrees with Node nor passes as a ruled exception, or shows a memory error.
// Whether it is charged or void is VoidReason's to say.
func (record entry) disagrees() bool {
	return record.Agree != nil && (record.memoryError() != nil || !*record.Agree && !record.ruled())
}
