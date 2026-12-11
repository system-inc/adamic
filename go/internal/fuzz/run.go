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
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Prepare builds a checkout's adamic command into directory and prepares it for per-program runtime builds.
// The cache is shared with native.Build, while another checkout keeps its own runtime bytes.
func Prepare(root string, directory string) (*Checkout, error) {
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	adamic := filepath.Join(directory, "adamic")
	// CommandIn sets PWD with Dir: go builds root's spelling from PWD into the binary (no -trimpath here).
	build := toolchain.CommandIn(root, "go", "build", "-o", adamic, "./go/command/adamic")
	if output, combinedOutputError := build.CombinedOutput(); combinedOutputError != nil {
		return nil, fmt.Errorf("fuzz: building adamic in %s: %w\n%s", root, combinedOutputError, output)
	}
	return PrepareBuilt(root, adamic, directory)
}

// PrepareBuilt is Prepare for a checkout whose adamic command is already built, at adamic: how a test
// drives this tree through the shared compiler product (build_cache.Adamic) rather than a go build of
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
		filepath.Join(absoluteRoot, "go", "compiler", "native_runtime", "c"),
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
	// CpuLimited says the CPU limit ended the run (`SIGXCPU`, or `SIGKILL` at the hard limit), not the wall backstop.
	// TimedOut is set with it, and no verdict reads it: it tells a caller which limit fired.
	CpuLimited bool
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

// clangWarning is the warning -Werror made an error, by its flag, so two kinds of bad C stay apart.
var clangWarning = regexp.MustCompile(`\[-Werror,(-W[a-z-]+)\]`)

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

// javascriptError is how go/tests/oracle/node/adamic.mjs reports an exception the program didn't mean: a panic
// carries the program's own words, and anything else is a JavaScript error with its class's name.
var javascriptError = regexp.MustCompile(
	`^adamic: panic: (RangeError|TypeError|ReferenceError|SyntaxError|Error|InternalError)\b`,
)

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
		// Node finishes with exit 0 through leak_check.Check, a run of its own, so only that run has leaks on.
		extra = append(extra, "ASAN_OPTIONS=detect_leaks=0")
	}
	if threads != "" {
		extra = append(extra, "ADAMIC_THREADS="+threads)
	}
	return isolatedEnvironment(extra)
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
// program alike, runs with toolchain.Environment plus environment, so a verdict doesn't rest on what the
// caller's environment held (NODE_OPTIONS, ASAN_OPTIONS).
func execute(directory string, environment []string, limit time.Duration, name string, arguments ...string) Run {
	return executeIsolated(directory, toolchain.Environment(environment...), limit, name, arguments...)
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
	stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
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
				run.CpuLimited = true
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
