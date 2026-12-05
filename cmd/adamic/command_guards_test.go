package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/toolchain"
)

func TestUsageExitStatus(t *testing.T) {
	t.Parallel()
	code, output, diagnostic := runGuardCommand(t, nil)
	if code != 2 || output != "" || diagnostic != usage+"\n" {
		t.Fatalf("bad usage: got exit %d, stdout %q, stderr %q; want exit 2 and usage text", code, output, diagnostic)
	}
}

// A build with every word but -o <out> in the wrong place exits 2 with one line naming the order, not the usage
// (#emdbhh1). A build with no -o, or ending on it, has no <out> to move and still prints the usage. Mutants:
// buildOutputMisplaced always false, and each misordered row prints the usage; its value check dropped, and the
// ending-on-it row prints the order line.
func TestBuildOutputMisplacedNamesTheOrder(t *testing.T) {
	t.Parallel()
	if !strings.Contains(buildOutputOrder, "<file.a|file.ts> -o <out> [flags]") {
		t.Fatalf("the order line doesn't show the form to copy: %q", buildOutputOrder)
	}
	for _, arguments := range [][]string{
		{"build", "missing.a", "--sanitize", "-o", "out"},
		{"build", "missing.a", "--count", "-o", "out"},
		{"build", "-o", "out", "missing.a"},
		{"build", "--target", "wasm32-wasi", "missing.a", "--count", "-o", "out.wasm"},
		{"build", "--reactor", "missing.a", "-o", "out.wasm"},
	} {
		if code, output, diagnostic := runGuardCommand(t, arguments); code != 2 || output != "" || diagnostic != buildOutputOrder+"\n" {
			t.Errorf("%v: got exit %d, stdout %q, stderr %q; want exit 2 and %q", arguments, code, output, diagnostic, buildOutputOrder)
		}
	}
	for _, arguments := range [][]string{
		{"build", "missing.a"},
		{"build", "missing.a", "--sanitize", "-o"},
		{"build", "-o"},
	} {
		if code, output, diagnostic := runGuardCommand(t, arguments); code != 2 || output != "" || diagnostic != usage+"\n" {
			t.Errorf("%v: got exit %d, stdout %q, stderr %q; want exit 2 and usage text", arguments, code, output, diagnostic)
		}
	}
}

// Usage asked for is no usage error: --help and -h print it to stdout and exit 0. Mutant: print it to stderr and
// return 2, as before #a733mfq.
func TestHelpPrintsUsageToStdout(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--help", "-h"} {
		code, output, diagnostic := runGuardCommand(t, []string{flag})
		if code != 0 || output != usage+"\n" || diagnostic != "" {
			t.Errorf("%s: got exit %d, stdout %q, stderr %q; want exit 0 and usage on stdout", flag, code, output, diagnostic)
		}
	}
}

// --version names the commit, the Go and the clang, a line each, on stdout with exit 0. The clang line is read here
// apart from the command's own: the path toolchain.Path finds and the first line of its --version. Mutant: drop
// writeVersion's clang line.
func TestVersionNamesCommitGoAndClang(t *testing.T) {
	t.Parallel()
	information, ok := debug.ReadBuildInfo()
	clang := ""
	if compiler, err := toolchain.Path("clang"); err != nil {
		clang = "clang: not found (" + err.Error() + ")"
	} else if report, err := toolchain.Command(compiler, "--version").Output(); err != nil {
		clang = "clang: not found (" + err.Error() + ")"
	} else {
		clang = "clang " + compiler + ": " + strings.TrimSpace(strings.SplitN(string(report), "\n", 2)[0])
	}
	want := versionLine(releaseVersion, revision(information, ok)) + "\ngo " + runtime.Version() + "\n" + clang + "\n"
	code, output, diagnostic := runGuardCommand(t, []string{"--version"})
	if code != 0 || output != want || diagnostic != "" {
		t.Fatalf("--version: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, output, diagnostic, want)
	}
}

// --version is for bug reports, so a clang it can't find is a line, not a failure. Mutant: return 1 from --version
// when toolchain.Path fails.
func TestVersionWithoutClangStillExitsZero(t *testing.T) {
	t.Parallel()
	environment := []string{"PATH=" + t.TempDir(), "ADAMIC_TOOLS=" + t.TempDir()}
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if name != "PATH" && name != "ADAMIC_TOOLS" && name != "ADAMIC_SANDBOX" {
			environment = append(environment, variable)
		}
	}
	code, output, diagnostic := runGuardCommandIn(t, environment, []string{"--version"})
	lines := strings.Split(output, "\n")
	want := `clang: not found (exec: "clang": executable file not found in $PATH)`
	if code != 0 || len(lines) != 4 || lines[2] != want || diagnostic != "" {
		t.Fatalf("--version without clang: got exit %d, stdout %q, stderr %q; want exit 0 and a third line %q", code, output, diagnostic, want)
	}
}

// --version's first line names a release build's version, `0.7.<block>`, as its second word, and a dev build's commit
// alone. TestVersionNamesCommitGoAndClang holds the whole output to versionLine. Mutants: versionLine
// ignoring its version, so a release prints `adamic <commit>`; or putting the commit second.
func TestVersionLineNamesTheReleaseAsItsSecondWord(t *testing.T) {
	t.Parallel()
	commit := "89c1c7958a9cc358b95fa641a97cca31dd3b718d"
	for _, test := range []struct {
		version, want, second string
	}{
		{"0.7.4123", "adamic 0.7.4123 (" + commit + ")", "0.7.4123"},
		{"", "adamic " + commit, commit},
	} {
		got := versionLine(test.version, commit)
		if got != test.want {
			t.Errorf("versionLine(%q, commit) = %q, want %q", test.version, got, test.want)
		}
		if words := strings.Fields(got); len(words) < 2 || words[1] != test.second {
			t.Errorf("versionLine(%q, commit) = %q, whose second word isn't %q", test.version, got, test.second)
		}
	}
}

// revision reads go build's stamp: the commit, (modified) for a changed tree, unknown with no stamp or no build info.
func TestRevisionReadsTheStamp(t *testing.T) {
	t.Parallel()
	stamped := func(settings ...debug.BuildSetting) *debug.BuildInfo { return &debug.BuildInfo{Settings: settings} }
	commit := debug.BuildSetting{Key: "vcs.revision", Value: "89c1c7958a9cc358b95fa641a97cca31dd3b718d"}
	for _, test := range []struct {
		information *debug.BuildInfo
		ok          bool
		want        string
	}{
		{stamped(commit), true, commit.Value},
		{stamped(commit, debug.BuildSetting{Key: "vcs.modified", Value: "false"}), true, commit.Value},
		{stamped(commit, debug.BuildSetting{Key: "vcs.modified", Value: "true"}), true, commit.Value + " (modified)"},
		{stamped(debug.BuildSetting{Key: "vcs.modified", Value: "true"}), true, "unknown"},
		{nil, false, "unknown"},
	} {
		if got := revision(test.information, test.ok); got != test.want {
			t.Errorf("revision(%v, %v) = %q, want %q", test.information, test.ok, got, test.want)
		}
	}
}

func TestBuildWASISanitizeTargetBeforeSource(t *testing.T) {
	t.Parallel()
	source := "testdata/build_target.a"
	assertWASISanitizeRefusal(t, source, []string{"build", "--target", "wasm32-wasi", source, "-o", filepath.Join(t.TempDir(), "out.wasm"), "--sanitize"})
}

func TestBuildWASISanitizeTargetAfterSource(t *testing.T) {
	t.Parallel()
	source := "testdata/build_target.a"
	assertWASISanitizeRefusal(t, source, []string{"build", source, "-o", filepath.Join(t.TempDir(), "out.wasm"), "--target", "wasm32-wasi", "--sanitize"})
}

// --debug is refused on wasm32-wasi rather than ignored: the module would carry no line table. Mutant: drop
// ValidateOptions' Debug refusal, and the build goes on to WASI_SYSROOT or the SDK.
func TestBuildWASIDebugTarget(t *testing.T) {
	t.Parallel()
	source := "testdata/build_target.a"
	assertWASITargetRefusal(t, source, []string{"build", "--target", "wasm32-wasi", source, "-o", filepath.Join(t.TempDir(), "out.wasm"), "--debug"}, "adamic: native: debug builds are not supported for wasm32-wasi\n")
}

func assertWASISanitizeRefusal(t *testing.T, source string, arguments []string) {
	t.Helper()
	assertWASITargetRefusal(t, source, arguments, "adamic: native: sanitizers are not supported for wasm32-wasi\n")
}

func assertWASITargetRefusal(t *testing.T, source string, arguments []string, want string) {
	t.Helper()
	// A failed load must not stand in for the unsupported-options refusal.
	if code, _, diagnostic := runGuardCommand(t, []string{"types", source}); code != 0 || diagnostic != "" {
		t.Fatalf("fixture must load: got exit %d and stderr %q", code, diagnostic)
	}
	code, output, diagnostic := runGuardCommand(t, arguments)
	if code != 1 || output != "" || diagnostic != want {
		t.Fatalf("%v: got exit %d, stdout %q, stderr %q; want exit 1 and stderr %q", arguments, code, output, diagnostic, want)
	}
}

func runGuardCommand(t *testing.T, arguments []string) (int, string, string) {
	t.Helper()
	return runGuardCommandIn(t, os.Environ(), arguments)
}

// runGuardCommandIn is runGuardCommand under an environment of the test's own.
func runGuardCommandIn(t *testing.T, environment []string, arguments []string) (int, string, string) {
	t.Helper()
	// Reuse the CLI test driver, which exits with run's status in an isolated process.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestExplainChecksDriver$", "--"}, arguments...)...)
	command.Env = append(environment, "ADAMIC_EXPLAIN_TEST_DRIVER=1")
	var output, diagnostic bytes.Buffer
	command.Stdout, command.Stderr = &output, &diagnostic
	code := 0
	if err := command.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			t.Fatal(err)
		}
	}
	return code, output.String(), programStderr(t, diagnostic.String())
}

// The two lines Go's coverage runtime writes when a covered process can't finish writing its meta file or its counter
// file, each ending a line the program did not write.
const (
	coverageMetaEmitFailure    = "error: coverage meta-data emit failed: "
	coverageCounterEmitFailure = "error: coverage counter data emit failed: "
)

var coverageEmitFailures = []string{coverageMetaEmitFailure, coverageCounterEmitFailure}

// coverageMessagesEndingInNewline begin the messages of Go's coverage runtime (internal/coverage/cfile/emit.go) whose
// own text ends in a newline, so the line Go prints after the prefix is followed by an empty line: the renames and
// writes ("writing <file>: ..."), and the two clashes between packages' counter modes and granularities. Every other
// message (closing a file, creating a file, an output directory that is missing or not one, mode unavailable) ends
// without one, so an empty line after it is the program's.
var coverageMessagesEndingInNewline = []string{"writing ", "coverage counter mode clash: ", "coverage counter granularity clash: "}

// programStderr is a covered child's stderr as the program wrote it. Go's coverage runtime names the meta temp file
// by the nanosecond with no pid, so a covered child of a test binary can write that error into the shared coverage
// directory as it exits, and an exact-stderr test would go red on a line that is not the program's (#r09q15d). Each
// line it drops is logged, so the unit's log keeps the evidence.
func programStderr(t *testing.T, stderr string) string {
	t.Helper()
	kept, dropped := withoutCoverageEmitFailures(stderr)
	for _, line := range dropped {
		t.Logf("dropped a line Go's coverage runtime wrote to the child's stderr: %q", line)
	}
	return kept
}

// withoutCoverageEmitFailures returns stderr without each line that begins exactly with a coverageEmitFailures prefix,
// and the lines it dropped, each without its newline. When the message after the prefix is one that ends in a newline
// of its own (coverageMessagesEndingInNewline), the one empty line right after it is Go's too: it is dropped and the
// record ends with " + blank line". A line is dropped only at its start, so a program line that merely mentions a
// failure stays, and every other byte is kept.
func withoutCoverageEmitFailures(stderr string) (string, []string) {
	var kept strings.Builder
	var dropped []string
	lines := strings.SplitAfter(stderr, "\n")
	for index := 0; index < len(lines); index++ {
		message, found := coverageEmitFailureMessage(lines[index])
		if !found {
			kept.WriteString(lines[index])
			continue
		}
		record := strings.TrimSuffix(lines[index], "\n")
		if coverageMessageEndsInNewline(message) && index+1 < len(lines) && lines[index+1] == "\n" {
			index++
			record += " + blank line"
		}
		dropped = append(dropped, record)
	}
	return kept.String(), dropped
}

// coverageEmitFailureMessage is what follows a coverageEmitFailures prefix at the start of line, and whether one starts it.
func coverageEmitFailureMessage(line string) (string, bool) {
	for _, prefix := range coverageEmitFailures {
		if message, found := strings.CutPrefix(line, prefix); found {
			return message, true
		}
	}
	return "", false
}

func coverageMessageEndsInNewline(message string) bool {
	for _, prefix := range coverageMessagesEndingInNewline {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return false
}

// A covered child's stderr loses only the lines Go's coverage runtime wrote, and the empty line after a message that
// ends in a newline of its own. Mutants: the filter returning its input unchanged; the line-start match replaced by a
// substring match; the empty-line drop removed; the counter prefix removed from coverageEmitFailures.
func TestWithoutCoverageEmitFailures(t *testing.T) {
	t.Parallel()
	failure := coverageMetaEmitFailure + "writing covmeta.0123: rename from tmp.covmeta.0123456 failed: rename a b: no such file or directory"
	unitFailure := coverageMetaEmitFailure + "writing /x/covmeta.0123: rename from /x/tmp.covmeta.01234567 failed: rename /x/tmp.covmeta.01234567 /x/covmeta.0123: no such file or directory"
	closing := coverageMetaEmitFailure + "closing meta data temp file: file already closed"
	counter := coverageCounterEmitFailure + "writing /x/covcounters.0123.45.678: rename from /x/tmp.covcounters.0123 failed: rename /x/tmp.covcounters.0123 /x/covcounters.0123.45.678: no such file or directory"
	counterClosing := coverageCounterEmitFailure + "closing counter data file: file already closed"
	clash := coverageMetaEmitFailure + "coverage counter mode clash: package a uses mode=1, but package b uses mode=set"
	for _, test := range []struct {
		name, stderr, wantKept string
		wantDropped            []string
	}{
		{"only the usage text", usage + "\n", usage + "\n", nil},
		{"the usage text then the Go line", usage + "\n" + failure + "\n", usage + "\n", []string{failure}},
		{"the Go line between two program lines", "first\n" + failure + "\nsecond\n", "first\nsecond\n", []string{failure}},
		{"a program line that mentions the failure", "adamic: saw " + coverageMetaEmitFailure + "x\n", "adamic: saw " + coverageMetaEmitFailure + "x\n", nil},
		{"a program line that mentions the counter failure", "adamic: saw " + coverageCounterEmitFailure + "x\n", "adamic: saw " + coverageCounterEmitFailure + "x\n", nil},
		{"the prefix without its colon and space", "error: coverage meta-data emit failed\n", "error: coverage meta-data emit failed\n", nil},
		{"the prefix with its colon and no space", "error: coverage meta-data emit failed:x\n", "error: coverage meta-data emit failed:x\n", nil},
		{"the counter prefix without its colon and space", "error: coverage counter data emit failed\n", "error: coverage counter data emit failed\n", nil},
		{"empty", "", "", nil},
		{"a final Go line with no newline", "first\n" + failure, "first\n", []string{failure}},
		{"a final program line with no newline", "first\nlast", "first\nlast", nil},
		{"the real shape: usage, a writing failure and its blank line", usage + "\n" + unitFailure + "\n\n", usage + "\n", []string{unitFailure + " + blank line"}},
		{"a writing failure then a program line that is not empty", usage + "\n" + unitFailure + "\nlast\n", usage + "\nlast\n", []string{unitFailure}},
		{"a writing failure as the last line with no blank line", usage + "\n" + unitFailure + "\n", usage + "\n", []string{unitFailure}},
		{"a writing failure then two blank lines", usage + "\n" + unitFailure + "\n\n\n", usage + "\n\n", []string{unitFailure + " + blank line"}},
		{"a blank line after a program line after a failure", unitFailure + "\nlast\n\n", "last\n\n", []string{unitFailure}},
		{"a failure that is not a writing one, then an empty line", closing + "\n\n", "\n", []string{closing}},
		{"a clash message and its blank line", usage + "\n" + clash + "\n\n", usage + "\n", []string{clash + " + blank line"}},
		{"a counter writing failure and its blank line", usage + "\n" + counter + "\n\n", usage + "\n", []string{counter + " + blank line"}},
		{"a counter writing failure with no blank line", usage + "\n" + counter + "\n", usage + "\n", []string{counter}},
		{"a counter failure that is not a writing one, then an empty line", counterClosing + "\n\n", "\n", []string{counterClosing}},
		{"a meta and a counter failure together", usage + "\n" + unitFailure + "\n\n" + counter + "\n\n", usage + "\n", []string{unitFailure + " + blank line", counter + " + blank line"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			kept, dropped := withoutCoverageEmitFailures(test.stderr)
			if kept != test.wantKept || !slices.Equal(dropped, test.wantDropped) {
				t.Errorf("withoutCoverageEmitFailures(%q) = %q and %q, want %q and %q", test.stderr, kept, dropped, test.wantKept, test.wantDropped)
			}
		})
	}
}
