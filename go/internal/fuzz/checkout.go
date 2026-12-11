package fuzz

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/leak_check"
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

	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: go/tests/oracle/node/node.mjs
	// Reads: go/tests/oracle/node/adamic.mjs
	// Reads: go/tests/oracle/node/json_decode.mjs
	// Reads: go/tests/oracle/node/json_encode.mjs
	oracle := filepath.Join(checkout.Root, "go", "tests", "oracle", "node", "node.mjs")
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
		// exit code, not to V8's words (documentation/0.1.md).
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
		report, checkError := leak_check.Check(leak_check.Program{
			C: string(code), Sanitized: binary, Counted: filepath.Join(directory, "program-counted"),
			Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
				result := execute(directory, environment, 20*time.Second, name, arguments...)
				outcome.retry = outcome.retry || runnerDied(result)
				return leak_check.Run{Stdout: result.Stdout, Stderr: result.Stderr, ExitCode: result.ExitCode}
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
		filepath.Join(checkout.Root, "go", "compiler", "native_runtime", "c"),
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
	report, checkError := leak_check.Check(leak_check.Program{
		C: string(code), Sanitized: binary, Counted: filepath.Join(directory, "program-counted"),
		Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
			extra := append([]string{}, environment...)
			if threads != "" {
				extra = append(extra, "ADAMIC_THREADS="+threads)
			}
			result := executeIsolated(directory, isolatedEnvironment(extra), 20*time.Second, name, arguments...)
			timedOut = timedOut || result.TimedOut
			died = died || runnerDied(result)
			return leak_check.Run{Stdout: result.Stdout, Stderr: result.Stderr, ExitCode: result.ExitCode}
		},
	})
	if timedOut {
		return "", true, fmt.Errorf("leak check never finished")
	}
	return report, died, checkError
}

// Observe runs a program in directory as the kind of signature needs: the compiler alone for a
// refusal or a crash, all three ways for a panic or a mismatch. kind "" runs it all three ways.
func (checkout *Checkout) Observe(source string, name string, directory string, kind string) Observation {
	var observation Observation
	outcome := confirm(func() Outcome {
		var result Outcome
		observation, result = checkout.observe(source, name, directory, kind)
		return result
	})
	observation.Verdict = outcome.Verdict
	return observation
}

func (checkout *Checkout) observe(source string, name string, directory string, kind string) (Observation, Outcome) {
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		return Observation{Verdict: Finding, Lines: map[string]string{}}, Outcome{Verdict: Finding}
	}
	path := filepath.Join(directory, name)
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		return Observation{Verdict: Finding, Lines: map[string]string{}}, Outcome{Verdict: Finding}
	}
	lowered := execute(directory, nil, 30*time.Second, checkout.adamic, "c", path)
	observation := Observation{Lines: map[string]string{}, Checker: checkerCodes(string(lowered.Stderr))}
	if lowered.ExitCode != 0 || lowered.TimedOut {
		outcome := compilerRefusal(lowered)
		outcome.retry = outcome.Verdict == Finding
		observation.Verdict = outcome.Verdict
		observation.Lines["crash"] = crashLine(string(lowered.Stderr))
		observation.Lines["refusal"] = refusalLine(string(lowered.Stderr))
		return observation, outcome
	}
	if kind == "refusal" || kind == "crash" {
		observation.Verdict = Agreed
		return observation, Outcome{Verdict: Agreed}
	}
	outcome := checkout.tryFile(path, directory)
	observation.Verdict = outcome.Verdict
	observation.Lines["panic"] = panicLine(outcome)
	observation.Lines["mismatch"] = mismatchLine(outcome)
	return observation, outcome
}
