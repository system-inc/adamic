package fuzz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/system-inc/adamic/internal/ccjobserver"
	"github.com/system-inc/adamic/internal/childguard"
	"github.com/system-inc/adamic/internal/leakcheck"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
)

// Checkout is a compiler under test: a checkout of the repository, with its own adamic command built
// and its own runtime compiled per feature set under the sanitizers. The fuzzer drives a checkout
// through its command line rather than in process, so it can run against any commit, an old one
// included, to prove it finds a bug that commit had.
type Checkout struct {
	Root        string
	directory   string
	adamic      string
	runtime     string // Optional supplied archive for featureless fixture tools.
	tsanRuntime string
	TSan        string
}

// Prepare builds a checkout's adamic command into directory and prepares it for per-program runtime builds.
// The cache is shared with native.Build, while another checkout keeps its own runtime bytes.
func Prepare(root string, directory string) (*Checkout, error) {
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	adamic := filepath.Join(directory, "adamic")
	// CommandIn sets PWD with Dir: go builds root's spelling from PWD into the binary (no -trimpath here).
	build := toolchain.CommandIn(root, "go", "build", "-o", adamic, "./cmd/adamic")
	if output, combinedOutputError := build.CombinedOutput(); combinedOutputError != nil {
		return nil, fmt.Errorf("fuzz: building adamic in %s: %w\n%s", root, combinedOutputError, output)
	}
	return PrepareBuilt(root, adamic, directory)
}

// PrepareBuilt is Prepare for a checkout whose adamic command is already built, at adamic: how a test
// drives this tree through the shared compiler product (buildcache.Adamic) rather than a go build of
// its own.
func PrepareBuilt(root string, adamic string, directory string) (*Checkout, error) {
	absoluteRoot, absolutePathError := filepath.Abs(root)
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	checkout := &Checkout{Root: absoluteRoot, directory: directory, adamic: adamic}
	// TSan is a separate build. A machine without it still runs; the report says so.
	tsanRuntime, tsanError := native_runtime.RuntimeLibrary(
		filepath.Join(absoluteRoot, "internal", "native_runtime", "c"),
		native_runtime.Options{ThreadSanitize: true},
	)
	if tsanError != nil {
		checkout.TSan = tsanError.Error()
	} else {
		checkout.tsanRuntime = tsanRuntime
		checkout.TSan = "ready"
	}
	return checkout, nil
}

// Run is one execution's observable behavior, as the oracle compares it.
type Run struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	TimedOut bool
}

// Verdict is what came of trying one program.
type Verdict string

const (
	// Agreed: all three ways agree, and the sanitizers found nothing.
	Agreed Verdict = "agreed"
	// Invalid: the checker refused the program, so the generator wrote something that isn't Adamic.
	Invalid Verdict = "invalid"
	// NotYet: stage 0 said it can't lower something yet. Not a finding, but counted, since the
	// generator should stay inside what stage 0 lowers.
	NotYet Verdict = "not yet"
	// Checked: native and the JavaScript backend stopped at the same inserted check where the source
	// on Node runs on. That's Adamic meaning what it says, not a bug. The panic line has to be one of
	// the inserted checks' (insertedCheck), not just any stop the two backends share.
	Checked Verdict = "checked"
	Refused Verdict = "refused"
	// Unfit: the program misbehaved on Node itself (it never ended, or printed megabytes), which is
	// the generator's fault.
	Unfit Verdict = "unfit"
	// Finding: a disagreement, a sanitizer report, a leak, a compiler crash, or C that clang refused.
	Finding Verdict = "finding"
	// Flaked: an execution failure under load disappeared on one exclusive rerun.
	Flaked Verdict = "flaked under load"
)

// Outcome is a verdict with what it rests on. Key names the kind of finding, so shrinking can keep a
// candidate only when it still fails the same way.
type Outcome struct {
	Verdict Verdict
	Key     string
	Detail  string
	Node    Run
	Native  Run
	Backend Run
	retry   bool // execution failures that need one exclusive confirmation
}

// programRuns covers all checkouts in this process, including shrinking and
// reduction. A waiting confirmation blocks new attempts until it has run alone.
var programRuns sync.RWMutex

func confirm(run func() Outcome) Outcome {
	first := func() Outcome {
		programRuns.RLock()
		defer programRuns.RUnlock()
		return run()
	}()
	if first.Verdict != Finding || !first.retry {
		return first
	}
	programRuns.Lock()
	defer programRuns.Unlock()
	second := run()
	if second.Verdict == Agreed {
		first.Verdict = Flaked
		return first
	}
	// The exclusive attempt is authoritative; retain both diagnostics when it
	// produces a different failure rather than losing the initial evidence.
	second.Detail = fmt.Sprintf("first attempt: %s %s\n%s\nexclusive rerun: %s %s\n%s",
		first.Verdict, first.Key, first.Detail, second.Verdict, second.Key, second.Detail)
	return second
}

func runnerDied(run Run) bool { return run.ExitCode < 0 || run.TimedOut }

// Try runs a program's source three ways in a directory of its own, the way the oracle does.
func (checkout *Checkout) Try(source string, directory string) Outcome {
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: createDirectoryError.Error()}
	}
	path := filepath.Join(directory, "program.a")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: writeError.Error()}
	}
	return checkout.TryFile(path, directory)
}

// TryFile runs a program file three ways, building in directory.
func (checkout *Checkout) TryFile(path string, directory string) Outcome {
	return confirm(func() Outcome { return checkout.tryFile(path, directory) })
}

// clangWarning is the warning -Werror made an error, by its flag, so two kinds of bad C stay apart.
var clangWarning = regexp.MustCompile(`\[-Werror,(-W[a-z-]+)\]`)

func (checkout *Checkout) tryFile(path string, directory string) Outcome {
	// The refusal a program expects, and whether it reaches a task boundary, are in its comments.
	contents, readError := os.ReadFile(path)
	if readError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: readError.Error()}
	}
	source := string(contents)
	// The C first: the checker's and stage 0's refusals come from here.
	lowered := execute(directory, nil, 30*time.Second, checkout.adamic, "c", path)
	expected := parallelRefusal(source)
	moveWhat, moveFix := moveRefusal(source)
	if (moveWhat == "") != (moveFix == "") || (moveWhat != "" &&
		moveFix != "return it through the results" &&
		moveFix != "don't use it after the parallelMap") {
		return Outcome{Verdict: Finding, Key: "invalid move expectation"}
	}
	if lowered.ExitCode != 0 || lowered.TimedOut {
		var outcome Outcome
		switch {
		case moveWhat != "":
			outcome = judgeMoveRefusal(moveWhat, moveFix, lowered)
		case expected == "":
			outcome = compilerRefusal(lowered)
		default:
			outcome = judgeParallelRefusal(expected, compilerRefusal(lowered), lowered)
		}
		outcome.retry = outcome.Verdict == Finding && (runnerDied(lowered) || !recognizedRefusal(lowered))
		return outcome
	}
	if expected != "" || moveWhat != "" {
		if moveWhat != "" {
			expected = moveWhat + "; " + moveFix
		}
		return Outcome{
			Verdict: Finding,
			Key:     "compiler accepted a program it must refuse",
			Detail:  "expected a refusal containing " + expected,
		}
	}
	if writeError := os.WriteFile(filepath.Join(directory, "main.c"), lowered.Stdout, 0o644); writeError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: writeError.Error()}
	}
	javascript := execute(directory, nil, 30*time.Second, checkout.adamic, "js", path)
	if javascript.ExitCode != 0 || javascript.TimedOut {
		return Outcome{
			Verdict: Finding,
			Key:     "javascript backend failed",
			Detail:  string(javascript.Stderr),
			retry:   true,
		}
	}
	if writeError := os.WriteFile(
		filepath.Join(directory, "program.mjs"),
		javascript.Stdout,
		0o644,
	); writeError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: writeError.Error()}
	}
	binary := filepath.Join(directory, "program")
	options := native_runtime.Options{Sanitize: true}
	library, runtimeForError := checkout.runtimeFor(directory, options, checkout.runtime)
	if runtimeForError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: runtimeForError.Error()}
	}
	arguments := append(
		native_runtime.SourceFlags(string(lowered.Stdout), options),
		"-I",
		filepath.Dir(library),
		"-o",
		binary,
		filepath.Join(directory, "main.c"),
	)
	arguments = append(arguments, native_runtime.RuntimeLinkFlags(library)...)
	arguments = append(arguments, "-lm")
	if output, combinedOutputError := toolchain.Command(
		"clang",
		arguments...,
	).CombinedOutput(); combinedOutputError != nil {
		key := "clang refused the C"
		if warning := clangWarning.FindSubmatch(output); warning != nil {
			key += ": " + string(warning[1])
		}
		detail := strings.TrimSpace(string(output))
		if detail == "" {
			detail = combinedOutputError.Error()
		}
		return Outcome{Verdict: Finding, Key: key, Detail: detail, retry: true}
	}

	oracle := filepath.Join(checkout.Root, "oracle", "node.mjs")
	outcome := Outcome{
		Node:   execute(directory, nil, 20*time.Second, "node", "--disable-warning=ExperimentalWarning", oracle, path),
		Native: executeIsolated(directory, nativeEnvironment(""), 20*time.Second, binary),
		Backend: execute(
			directory,
			nil,
			20*time.Second,
			"node",
			"--disable-warning=ExperimentalWarning",
			oracle,
			filepath.Join(directory, "program.mjs"),
		),
	}
	judged := checkout.judge(outcome, binary, directory)
	if judged.Verdict != Agreed && judged.Verdict != Checked {
		return judged
	}
	if !strings.Contains(source, "parallelMap(") {
		return judged
	}
	return checkout.parallelRuns(judged, binary, directory)
}

// sanitizerReport finds the kind of report a sanitizer wrote, if any: ASan's error name, or UBSan's
// "runtime error" with its words, numbers taken out so the same bug at another address is the same.
var sanitizerReport = regexp.MustCompile(
	`ERROR: AddressSanitizer: ([a-z-]+)|runtime error: ([^\n]*)|WARNING: ThreadSanitizer: ([^\n]+)|ERROR: ThreadSanitizer: ([^\n]+)|ERROR: LeakSanitizer`,
)

// insertedCheck is the panic line of a check Adamic inserts where JavaScript doesn't stop: it goes
// on with undefined or null a call put back after a narrowing (ir.Defined, ir.Unwrap), with the
// holes of an array a map's or a find's callback shrank, with an array a write past its end grew or
// a fractional index gave a property, and with an object an as cast doesn't look at (ir.CheckedCast).
// A check whose words are JavaScript's own (TypeError: Cannot read properties of undefined, and the
// rest) is where Node throws too, so Node's run stops there and the two agree; a shared stop on one
// of those, or on anything else, while Node runs on, is a finding.
var insertedCheck = regexp.MustCompile(
	`^adamic: panic: (?:(?:undefined|null) where the checker narrowed it away: a call since the narrowing put it back|map: the array shrank while it was being mapped|[A-Za-z]+: the array shrank while it was being searched|(?:find|findIndex|findLast|findLastIndex): index [0-9]+ is undefined; element type [^\n]+ does not admit undefined|index [^ ]+ is outside an array of length [0-9]+|cast failed: this .+ is not a .+)\n$`,
)

var digits = regexp.MustCompile(`[0-9]+|0x[0-9a-f]+`)

// javascriptError is how oracle/adamic.mjs reports an exception the program didn't mean: a panic
// carries the program's own words, and anything else is a JavaScript error with its class's name.
var javascriptError = regexp.MustCompile(
	`^adamic: panic: (RangeError|TypeError|ReferenceError|SyntaxError|Error|InternalError)\b`,
)

func (checkout *Checkout) judge(outcome Outcome, binary string, directory string) Outcome {
	outcome.retry = runnerDied(outcome.Node) || runnerDied(outcome.Native) || runnerDied(outcome.Backend)
	switch {
	case outcome.Node.TimedOut:
		outcome.Verdict, outcome.Key, outcome.Detail = Unfit, "node never finished", ""
		return outcome
	case len(outcome.Node.Stdout) > 1<<20:
		// A program that prints megabytes isn't one a person can read a difference in, and Node can
		// fail writing that much to a pipe before it's read.
		outcome.Verdict, outcome.Key, outcome.Detail = Unfit, "node printed more than a megabyte", ""
		return outcome
	}
	if match := sanitizerReport.FindSubmatch(outcome.Native.Stderr); match != nil {
		kind := string(match[1])
		if kind == "" && match[2] != nil {
			kind = "undefined behavior: " + digits.ReplaceAllString(string(match[2]), "N")
		}
		outcome.Verdict, outcome.Key, outcome.Detail = Finding, "sanitizer: "+
			kind, firstLines(string(outcome.Native.Stderr), 20)
		return outcome
	}
	var differences []string
	nativeDifference := difference(outcome.Node, outcome.Native)
	backendDifference := difference(outcome.Node, outcome.Backend)
	if javascriptError.Match(outcome.Node.Stderr) {
		// Node threw where the library throws (repeat(-1)), or where the checker's types were wrong (a
		// narrowing a call undid). Adamic panics there too, and the oracle holds it to stdout and the
		// exit code, not to V8's words (docs/0.1.md).
		nativeDifference = differenceBesidesStderr(outcome.Node, outcome.Native)
		backendDifference = differenceBesidesStderr(outcome.Node, outcome.Backend)
	}
	if nativeDifference != "" &&
		backendDifference != "" &&
		difference(outcome.Backend, outcome.Native) == "" &&
		outcome.Native.ExitCode == 70 {
		// Both of Adamic's backends stopped at the same place, where Node didn't stop: an inserted
		// check, as long as the panic says it is one and what was printed before it is what Node
		// printed.
		if insertedCheck.Match(outcome.Native.Stderr) && bytes.HasPrefix(outcome.Node.Stdout, outcome.Native.Stdout) {
			outcome.Verdict, outcome.Key, outcome.Detail = Checked, "inserted check", firstLines(
				string(outcome.Native.Stderr),
				1,
			)
			return outcome
		}
	}
	if nativeDifference != "" {
		differences = append(differences, "native "+nativeDifference)
	}
	if backendDifference != "" {
		differences = append(differences, "javascript backend "+backendDifference)
	}
	if len(differences) > 0 {
		sort.Strings(differences)
		outcome.Verdict, outcome.Key = Finding, strings.Join(differences, ", ")
		outcome.Detail = fmt.Sprintf(
			"node:    exit %d, stdout %q, stderr %q\nnative:  exit %d, stdout %q, stderr %q\nbackend: exit %d, stdout %q, stderr %q",
			outcome.Node.ExitCode,
			tail(outcome.Node.Stdout),
			outcome.Node.Stderr,
			outcome.Native.ExitCode,
			tail(outcome.Native.Stdout),
			outcome.Native.Stderr,
			outcome.Backend.ExitCode,
			tail(outcome.Backend.Stdout),
			outcome.Backend.Stderr,
		)
		return outcome
	}
	// Every finished program runs the shared platform leak check.
	if outcome.Node.ExitCode == 0 {
		code, readError := os.ReadFile(filepath.Join(directory, "main.c"))
		if readError != nil {
			return Outcome{Verdict: Finding, Key: "fuzzer", Detail: readError.Error()}
		}
		report, checkError := leakcheck.Check(leakcheck.Program{
			C: string(code), Sanitized: binary, Counted: filepath.Join(directory, "program-counted"),
			Execute: func(environment []string, name string, arguments ...string) leakcheck.Run {
				result := execute(directory, environment, 20*time.Second, name, arguments...)
				outcome.retry = outcome.retry || runnerDied(result)
				return leakcheck.Run{Stdout: result.Stdout, Stderr: result.Stderr, ExitCode: result.ExitCode}
			},
		})
		if checkError != nil {
			report, outcome.retry = checkError.Error(), true
		}
		if report != "" {
			outcome.Verdict, outcome.Key, outcome.Detail = Finding, "leak", firstLines(report, 20)
			return outcome
		}
	}

	outcome.Verdict = Agreed
	return outcome
}

// recognizedRefusal identifies deterministic compiler rejections. Without one,
// even a normal exit can be a load failure: Go panics and out-of-memory errors exit 2.
func recognizedRefusal(lowered Run) bool {
	stderr := string(lowered.Stderr)
	return strings.Contains(stderr, "Adamic 0.1 refuses") ||
		(strings.Contains(stderr, "can't lower") && strings.Contains(stderr, "yet"))
}

// compilerRefusal sorts the compiler's refusal: the checker's (the generator's fault), stage 0's
// "not yet" (counted), or anything else, a crash among them, which is a finding.
func compilerRefusal(lowered Run) Outcome {
	stderr := string(lowered.Stderr)
	switch {
	case lowered.TimedOut:
		return Outcome{Verdict: Finding, Key: "compiler never finished"}
	case strings.Contains(stderr, "can't lower") && strings.Contains(stderr, "yet"):
		// The where is the file and line; the what is the part worth counting.
		what := stderr
		if index := strings.Index(stderr, "can't lower "); index >= 0 {
			what = strings.TrimSpace(stderr[index+len("can't lower "):])
		}
		return Outcome{Verdict: NotYet, Key: "not yet: " + firstLines(what, 1), Detail: stderr}
	case strings.Contains(stderr, "Adamic 0.1 refuses"):
		return Outcome{Verdict: Invalid, Key: "refused: " + firstLines(stderr, 1), Detail: stderr}
	case strings.Contains(stderr, "panic:") || strings.Contains(stderr, "goroutine "):
		return Outcome{Verdict: Finding, Key: "compiler crashed", Detail: firstLines(stderr, 20)}
	case strings.Contains(stderr, ": error TS") || strings.Contains(stderr, " TS"):
		return Outcome{Verdict: Invalid, Key: "checker", Detail: firstLines(stderr, 4)}
	}
	return Outcome{Verdict: Finding, Key: "compiler failed", Detail: firstLines(stderr, 20)}
}

func judgeParallelRefusal(expected string, refusal Outcome, lowered Run) Outcome {
	stderr := string(lowered.Stderr)
	if lowered.TimedOut || strings.Contains(stderr, "panic:") || strings.Contains(stderr, "goroutine ") {
		return refusal
	}
	if strings.Contains(stderr, "can't lower") && strings.Contains(stderr, "yet") {
		return Outcome{Verdict: Finding, Key: "expected a refusal, stage 0 said not yet", Detail: firstLines(stderr, 6)}
	}
	if strings.Contains(stderr, expected) {
		return Outcome{Verdict: Refused, Key: expected, Detail: firstLines(stderr, 4)}
	}
	return Outcome{
		Verdict: Finding,
		Key:     "refusal did not name the path",
		Detail:  "expected " + expected + "\n" + firstLines(stderr, 8),
	}
}

// parallelRuns holds an accepted parallel program to one thread, the default pool, and ThreadSanitizer
// when that runtime built. Any of those disagreeing with Node, or with each other, is a finding.
func (checkout *Checkout) parallelRuns(outcome Outcome, binary string, directory string) Outcome {
	one := executeIsolated(directory, nativeEnvironment("1"), 20*time.Second, binary)
	if kind := sanitizerKind(one.Stderr); kind != "" {
		return Outcome{Verdict: Finding, Key: "sanitizer: " + kind, Detail: firstLines(string(one.Stderr), 20)}
	}
	reference := outcome.Node
	if outcome.Verdict == Checked {
		// An inserted check already disagrees with Node. The thread counts still have to agree with each other.
		reference = outcome.Native
	} else if diff := difference(outcome.Node, one); diff != "" {
		return threadFinding("ADAMIC_THREADS=1 "+diff, outcome.Node, one)
	}
	if diff := difference(outcome.Native, one); diff != "" {
		return threadFinding("threads differ: "+diff, outcome.Native, one)
	}
	if outcome.Verdict == Agreed && outcome.Node.ExitCode == 0 {
		report, leaksError := checkout.leaks(binary, directory, "1")
		if leaksError != nil {
			report = leaksError.Error()
		}
		if report != "" {
			return Outcome{Verdict: Finding, Key: "leak at ADAMIC_THREADS=1", Detail: firstLines(report, 20)}
		}

	}
	if checkout.tsanRuntime == "" {
		return outcome
	}
	tsanBinary := filepath.Join(directory, "program-tsan")
	tsanRuntime, runtimeForError := checkout.runtimeFor(
		directory,
		native_runtime.Options{ThreadSanitize: true},
		checkout.tsanRuntime,
	)
	if runtimeForError != nil {
		return Outcome{Verdict: Finding, Key: "fuzzer", Detail: runtimeForError.Error()}
	}
	if linkError := checkout.link(
		tsanBinary,
		directory,
		native_runtime.Options{ThreadSanitize: true},
		tsanRuntime,
	); linkError != nil {
		return Outcome{Verdict: Finding, Key: "clang refused the TSan build", Detail: linkError.Error()}
	}
	for _, threads := range []string{"", "1"} {
		label := "default"
		if threads == "1" {
			label = "ADAMIC_THREADS=1"
		}
		observed := executeIsolated(directory, tsanEnvironment(threads), 45*time.Second, tsanBinary)
		if kind := sanitizerKind(observed.Stderr); kind != "" {
			return Outcome{
				Verdict: Finding,
				Key:     "sanitizer: " + kind + " (" + label + ")",
				Detail:  firstLines(string(observed.Stderr), 20),
			}
		}
		if observed.TimedOut {
			return Outcome{Verdict: Finding, Key: "thread sanitizer never finished (" + label + ")"}
		}
		if reference.ExitCode != observed.ExitCode || !bytes.Equal(reference.Stdout, observed.Stdout) {
			return threadFinding("thread sanitizer "+label+" disagrees", reference, observed)
		}
		if len(observed.Stderr) != 0 && !bytes.Equal(reference.Stderr, observed.Stderr) {
			return threadFinding("thread sanitizer "+label+" stderr differs", reference, observed)
		}
	}
	return outcome
}

// runtimeFor is the runtime a program's C links against: the one built with the features its main.c
// defines (closure convention, canonical closures and the rest change struct layouts the runtime
// allocates), or prebuilt when the program defines none.
func (checkout *Checkout) runtimeFor(
	directory string,
	options native_runtime.Options,
	prebuilt string,
) (string, error) {
	source, readError := os.ReadFile(filepath.Join(directory, "main.c"))
	if readError != nil {
		return "", readError
	}
	if prebuilt != "" && len(native_runtime.Features(string(source))) == 0 {
		return prebuilt, nil
	}
	return native_runtime.RuntimeLibraryForSource(
		filepath.Join(checkout.Root, "internal", "native_runtime", "c"),
		string(source),
		options,
	)
}

func (checkout *Checkout) link(binary string, directory string, options native_runtime.Options, runtime string) error {
	source, readError := os.ReadFile(filepath.Join(directory, "main.c"))
	if readError != nil {
		return readError
	}
	return native.BuildWithRuntime(string(source), binary, options, runtime)
}

func threadFinding(key string, expected Run, actual Run) Outcome {
	return Outcome{
		Verdict: Finding,
		Key:     key,
		Detail: fmt.Sprintf("expected: exit %d, stdout %q, stderr %q\nactual:   exit %d, stdout %q, stderr %q",
			expected.ExitCode, tail(expected.Stdout), expected.Stderr,
			actual.ExitCode, tail(actual.Stdout), actual.Stderr),
	}
}

func sanitizerKind(stderr []byte) string {
	match := sanitizerReport.FindSubmatch(stderr)
	if match == nil {
		return ""
	}
	switch {
	case len(match) > 1 && len(match[1]) > 0:
		return string(match[1])
	case len(match) > 2 && len(match[2]) > 0:
		return "undefined behavior: " + digits.ReplaceAllString(string(match[2]), "N")
	case len(match) > 3 && len(match[3]) > 0:
		return "thread: " + strings.TrimSpace(digits.ReplaceAllString(string(match[3]), "N"))
	case len(match) > 4 && len(match[4]) > 0:
		return "thread: " + strings.TrimSpace(digits.ReplaceAllString(string(match[4]), "N"))
	default:
		return "leak"
	}
}

// Native comparison disables Linux leak detection; the shared check runs it separately.
func nativeEnvironment(threads string) []string {
	var extra []string
	if runtime.GOOS == "linux" {
		// No exception to "under sanitizers means leaks too" (#anpw271): judge and parallelRuns ask every program
		// Node finishes with exit 0 through leakcheck.Check, a run of its own, so only that run has leaks on.
		extra = append(extra, "ASAN_OPTIONS=detect_leaks=0")
	}
	if threads != "" {
		extra = append(extra, "ADAMIC_THREADS="+threads)
	}
	return isolatedEnvironment(extra)
}

// Preserve the fuzzer's isolated environment, deadline and one-worker witness in every leak run.
func (checkout *Checkout) leaks(binary, directory, threads string) (string, error) {
	report, _, leaksRunError := checkout.leaksRun(binary, directory, threads)
	return report, leaksRunError
}

// leaksRun is leaks that also says whether a run of the check was killed by a signal, so a
// leak runner that died under load is tried again alone rather than reported as a leak.
func (checkout *Checkout) leaksRun(binary, directory, threads string) (string, bool, error) {
	code, readError := os.ReadFile(filepath.Join(directory, "main.c"))
	if readError != nil {
		return "", false, readError
	}
	timedOut, died := false, false
	report, checkError := leakcheck.Check(leakcheck.Program{
		C: string(code), Sanitized: binary, Counted: filepath.Join(directory, "program-counted"),
		Execute: func(environment []string, name string, arguments ...string) leakcheck.Run {
			extra := append([]string{}, environment...)
			if threads != "" {
				extra = append(extra, "ADAMIC_THREADS="+threads)
			}
			result := executeIsolated(directory, isolatedEnvironment(extra), 20*time.Second, name, arguments...)
			timedOut = timedOut || result.TimedOut
			died = died || runnerDied(result)
			return leakcheck.Run{Stdout: result.Stdout, Stderr: result.Stderr, ExitCode: result.ExitCode}
		},
	})
	if timedOut {
		return "", true, fmt.Errorf("leak check never finished")
	}
	return report, died, checkError
}

func tsanEnvironment(threads string) []string {
	extra := []string{"TSAN_OPTIONS=halt_on_error=1"}
	if threads != "" {
		extra = append(extra, "ADAMIC_THREADS="+threads)
	}
	return isolatedEnvironment(extra)
}

// isolatedEnvironment drops a parent shell's thread and sanitizer settings, then adds extra.
// The default pool is the unset variable, not whatever the fuzzer itself was launched with.
func isolatedEnvironment(extra []string) []string {
	var environment []string
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "ADAMIC_THREADS=") ||
			strings.HasPrefix(entry, "ASAN_OPTIONS=") ||
			strings.HasPrefix(entry, "TSAN_OPTIONS=") {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment, extra...)
}

// differenceBesidesStderr is difference, without comparing what was written to stderr.
func differenceBesidesStderr(expected Run, actual Run) string {
	actual.Stderr = expected.Stderr
	return difference(expected, actual)
}

func difference(expected Run, actual Run) string {
	switch {
	case actual.TimedOut:
		return "never finished"
	case expected.ExitCode != actual.ExitCode:
		return "exit code differs"
	case !bytes.Equal(expected.Stdout, actual.Stdout):
		return "stdout differs"
	case !bytes.Equal(expected.Stderr, actual.Stderr):
		return "stderr differs"
	}
	return ""
}

// execute limits child CPU time, with a wall backstop for blocked children.
// Cancellation kills the whole process group so descendants are not orphaned.
// A bare name (node) is the program toolchain.Path resolves, and every child, node and the built
// program alike, runs with toolchain.Env plus environment, so a verdict doesn't rest on what the
// caller's environment held (NODE_OPTIONS, ASAN_OPTIONS).
func execute(directory string, environment []string, limit time.Duration, name string, arguments ...string) Run {
	return executeIsolated(directory, toolchain.Env(environment...), limit, name, arguments...)
}

func executeIsolated(
	directory string,
	environment []string,
	limit time.Duration,
	name string,
	arguments ...string,
) Run {
	path, pathError := toolchain.Path(name)
	if pathError != nil {
		return Run{ExitCode: -1, Stderr: []byte(pathError.Error())}
	}
	working, absolutePathError := filepath.Abs(directory)
	if absolutePathError != nil {
		return Run{ExitCode: -1, Stderr: []byte(absolutePathError.Error())}
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// Set both limits so children that ignore `SIGXCPU` (including Go programs)
	// are still stopped by the kernel. Some kernels send `SIGKILL` at the hard
	// limit; distinguish that CPU death using the child's recorded CPU usage.
	// The portable shell interface accepts whole seconds, rounded up.
	seconds := limit / time.Second
	if limit%time.Second != 0 {
		seconds++
	}
	// The soft limit is set first (a hard limit below the current soft one is refused), and the hard
	// limit sits one second past it, so a child that ignores `SIGXCPU` is killed a
	// full second after its budget, and the `SIGKILL` check below compares against the soft limit:
	// rusage is tick-sampled and can read a hair under the hard limit the kernel enforced
	// (TestExecuteCpuLimit/infinite on 6f16a169's whole gate, "TimedOut:false").
	script := fmt.Sprintf(`ulimit -S -t %d && ulimit -H -t %d || exit; exec "$0" "$@"`, seconds, seconds+1)
	command := exec.CommandContext(timeoutContext, "/bin/sh", append([]string{"-c", script, path}, arguments...)...)
	command.Dir = directory
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		return syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	}
	// With Env set, exec no longer sets PWD from Dir: the child sees its directory spelled as given, as before.
	command.Env = append(environment, "PWD="+working)
	stdout, stderr, captureError := childguard.Capture(timeoutContext, command)
	run := Run{Stdout: stdout, Stderr: stderr, TimedOut: timeoutContext.Err() != nil}
	var exitError *exec.ExitError
	switch {
	case captureError == nil || errors.As(captureError, &exitError):
		run.ExitCode = command.ProcessState.ExitCode()
		if status, ok := command.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			cpu := command.ProcessState.UserTime() + command.ProcessState.SystemTime()
			if status.Signal() == syscall.SIGXCPU ||
				(status.Signal() == syscall.SIGKILL && cpu >= seconds*time.Second) {
				run.TimedOut = true
			}
		}
	default:
		run.ExitCode = -1
		run.Stderr = append(run.Stderr, []byte(captureError.Error())...)
	}
	return run
}

func firstLines(text string, count int) string {
	lines := strings.SplitN(text, "\n", count+1)
	if len(lines) > count {
		lines = lines[:count]
	}
	return strings.Join(lines, "\n")
}

// tail is the end of a long output, which is where two runs that drift apart usually differ.
func tail(output []byte) []byte {
	if len(output) > 400 {
		return output[len(output)-400:]
	}
	return output
}
