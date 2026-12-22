package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func TestUsageExitStatus(test *testing.T) {
	test.Parallel()
	code, output, diagnostic := runGuardCommand(test, nil)
	if code != 2 || output != "" || diagnostic != usage+"\n" {
		test.Fatalf(
			"bad usage: got exit %d, stdout %q, stderr %q; want exit 2 and usage text",
			code,
			output,
			diagnostic,
		)
	}
}

// A build with every word but -o <out> in the wrong place exits 2 with one line naming the order, not the usage
// (#emdbhh1). A build with no -o, or ending on it, has no <out> to move and still prints the usage. Mutants:
// buildOutputMisplaced always false, and each misordered row prints the usage; its value check dropped, and the
// ending-on-it row prints the order line.
func TestBuildOutputMisplacedNamesTheOrder(test *testing.T) {
	test.Parallel()
	if !strings.Contains(buildOutputOrder, "<file.a|file.ts> -o <out> [flags]") {
		test.Fatalf("the order line doesn't show the form to copy: %q", buildOutputOrder)
	}
	for _, arguments := range [][]string{
		{"build", "missing.a", "--sanitize", "-o", "out"},
		{"build", "missing.a", "--count", "-o", "out"},
		{"build", "-o", "out", "missing.a"},
		{"build", "--target", "wasm32-wasi", "missing.a", "--count", "-o", "out.wasm"},
		{"build", "--reactor", "missing.a", "-o", "out.wasm"},
	} {
		if code, output, diagnostic := runGuardCommand(
			test,
			arguments,
		); code != 2 || output != "" || diagnostic != buildOutputOrder+"\n" {
			test.Errorf(
				"%v: got exit %d, stdout %q, stderr %q; want exit 2 and %q",
				arguments,
				code,
				output,
				diagnostic,
				buildOutputOrder,
			)
		}
	}
	for _, arguments := range [][]string{
		{"build", "missing.a"},
		{"build", "missing.a", "--sanitize", "-o"},
		{"build", "-o"},
	} {
		if code, output, diagnostic := runGuardCommand(
			test,
			arguments,
		); code != 2 || output != "" || diagnostic != usage+"\n" {
			test.Errorf(
				"%v: got exit %d, stdout %q, stderr %q; want exit 2 and usage text",
				arguments,
				code,
				output,
				diagnostic,
			)
		}
	}
}

// Usage asked for is no usage error: --help and -h print it, then the reference, to stdout and exit 0. Mutant: print
// it to stderr and return 2, as before #a733mfq.
func TestHelpPrintsUsageToStdout(test *testing.T) {
	test.Parallel()
	for _, flag := range []string{"--help", "-h"} {
		code, output, diagnostic := runGuardCommand(test, []string{flag})
		if code != 0 || output != usage+"\n\n"+reference+"\n" || diagnostic != "" {
			test.Errorf(
				"%s: got exit %d, stdout %q, stderr %q; want exit 0 and usage on stdout",
				flag,
				code,
				output,
				diagnostic,
			)
		}
	}
}

// --version names the commit, the Go and the clang, a line each, on stdout with exit 0. The clang line is read here
// apart from the command's own: the clang toolchain.Path finds here is linked into a `PATH` of the test's own, which
// holds no adamic, so an adamic installed where the test runs adds no line, and the line names that link and the first
// line of its --version. Mutant: drop writeVersion's clang line.
func TestVersionNamesCommitGoAndClang(test *testing.T) {
	test.Parallel()
	information, ok := debug.ReadBuildInfo()
	path := test.TempDir()
	compilerLine := `clang: not found (exec: "clang": executable file not found in $PATH)`
	if compiler, pathError := toolchain.Path("clang"); pathError == nil {
		link := filepath.Join(path, "clang")
		if linkError := os.Symlink(compiler, link); linkError != nil {
			test.Fatal(linkError)
		}
		if report, outputError := toolchain.Command(link, "--version").Output(); outputError != nil {
			compilerLine = "clang: not found (" + outputError.Error() + ")"
		} else {
			compilerLine = "clang " + link + ": " + strings.TrimSpace(strings.SplitN(string(report), "\n", 2)[0])
		}
	}
	want := versionLine(releaseVersion, revision(information, ok)) + "\ngo " + runtime.Version() + "\n" +
		compilerLine + "\n"
	code, output, diagnostic := runGuardCommandIn(test, versionEnvironment(test, path), []string{"--version"})
	test.Logf("--version under a PATH holding only clang:\n%s", output)
	if code != 0 || output != want || diagnostic != "" {
		test.Fatalf(
			"--version: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
}

// --version is for bug reports, so a clang it can't find is a line, not a failure. Mutant: return 1 from --version
// when toolchain.Path fails.
func TestVersionWithoutClangStillExitsZero(test *testing.T) {
	test.Parallel()
	code, output, diagnostic := runGuardCommandIn(test, versionEnvironment(test, test.TempDir()), []string{"--version"})
	lines := strings.Split(output, "\n")
	want := `clang: not found (exec: "clang": executable file not found in $PATH)`
	if code != 0 || len(lines) != 4 || lines[2] != want || diagnostic != "" {
		test.Fatalf(
			"--version without clang: got exit %d, stdout %q, stderr %q; want exit 0 and a third line %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
}

// versionEnvironment is the test's environment with path as its `PATH` and an empty ADAMIC_TOOLS, so --version finds
// no clang and no adamic but those path names.
func versionEnvironment(test *testing.T, path string) []string {
	test.Helper()
	environment := []string{"PATH=" + path, "ADAMIC_TOOLS=" + test.TempDir()}
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if name != "PATH" && name != "ADAMIC_TOOLS" && name != "ADAMIC_SANDBOX" {
			environment = append(environment, variable)
		}
	}
	return environment
}

// versionWithoutOthers is what --version prints under versionEnvironment when no other adamic is on the `PATH`: the
// version line, the Go and the clang it can't find.
func versionWithoutOthers() string {
	information, ok := debug.ReadBuildInfo()
	return versionLine(releaseVersion, revision(information, ok)) + "\ngo " + runtime.Version() + "\n" +
		`clang: not found (exec: "clang": executable file not found in $PATH)` + "\n"
}

// adamicDirectory is a new directory holding an adamic made by create, which is handed the adamic's path.
func adamicDirectory(test *testing.T, create func(string) error) string {
	test.Helper()
	directory := test.TempDir()
	if createError := create(filepath.Join(directory, "adamic")); createError != nil {
		test.Fatal(createError)
	}
	return directory
}

// executableAdamic writes an adamic that is an executable regular file. --version never runs it.
func executableAdamic(path string) error {
	return os.WriteFile(path, []byte("#!/bin/sh\necho other adamic\n"), 0o755)
}

// linkToRunning makes a link at path to the binary the guard commands run, which is the adamic --version runs as.
func linkToRunning(test *testing.T) func(string) error {
	test.Helper()
	running, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	return func(path string) error { return os.Symlink(running, path) }
}

// --version names each other adamic on the `PATH`, once and in `PATH` order, marking the ones a shell finds before the
// one running, and never names the one running, even through a link (#yy228xp). Mutants: the running one not
// excluded; each resolved file not named once, so the link to the first is named again; the mark on every line.
func TestVersionNamesEveryOtherAdamicOnThePath(test *testing.T) {
	test.Parallel()
	first := adamicDirectory(test, executableAdamic)
	running := adamicDirectory(test, linkToRunning(test))
	last := adamicDirectory(test, executableAdamic)
	linkToFirst := adamicDirectory(test, func(path string) error {
		return os.Symlink(filepath.Join(first, "adamic"), path)
	})
	path := strings.Join([]string{first, "", running, last, linkToFirst}, string(os.PathListSeparator))
	code, output, diagnostic := runGuardCommandIn(test, versionEnvironment(test, path), []string{"--version"})
	want := versionWithoutOthers() +
		"also on PATH: " + filepath.Join(first, "adamic") + " (before this one)\n" +
		"also on PATH: " + filepath.Join(last, "adamic") + "\n"
	if code != 0 || output != want || diagnostic != "" {
		test.Fatalf(
			"--version with other adamics: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
}

// A file named adamic that isn't executable, and a directory named adamic, aren't adamics, so --version names neither
// and prints what it prints with no other adamic. Mutant: the executable check dropped.
func TestVersionNamesNoAdamicThatCannotRun(test *testing.T) {
	test.Parallel()
	unexecutable := adamicDirectory(test, func(path string) error {
		return os.WriteFile(path, []byte("#!/bin/sh\n"), 0o644)
	})
	directory := adamicDirectory(test, func(path string) error { return os.Mkdir(path, 0o755) })
	running := adamicDirectory(test, linkToRunning(test))
	path := strings.Join([]string{unexecutable, directory, running}, string(os.PathListSeparator))
	code, output, diagnostic := runGuardCommandIn(test, versionEnvironment(test, path), []string{"--version"})
	if want := versionWithoutOthers(); code != 0 || output != want || diagnostic != "" {
		test.Fatalf(
			"--version with no adamic that can run: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
}

// copyRunning copies the binary the guard commands run to path, executable, making the directories it lies in. A link
// would not do: os.Executable names the file a link resolves to.
func copyRunning(test *testing.T, path string) {
	test.Helper()
	running, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	contents, readError := os.ReadFile(running)
	if readError != nil {
		test.Fatal(readError)
	}
	if makeError := os.MkdirAll(filepath.Dir(path), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := writeExecutable(path, contents); writeError != nil {
		test.Fatal(writeError)
	}
}

// writeExecutable writes contents to path, executable, holding syscall.ForkLock for reading from the open to the
// close. os/exec forks holding it for writing, so no other test's child can be forked while the file is open. A child
// forked then would inherit the open file until it execs, and Linux refuses to exec a file open for writing, so the
// test running the copy would fail with `ETXTBSY` (text file busy, golang/go#22315).
func writeExecutable(path string, contents []byte) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, contents, 0o755)
}

// npmInstall lays out an npm install under a new prefix as npm does: the native binary, a copy of the running one, in
// the platform package at platform, a launcher script in the package at launcher, and <prefix>/bin/adamic linking to
// the launcher. Both paths are under <prefix>/lib/node_modules. It returns the prefix and the copied binary.
func npmInstall(test *testing.T, platform string, launcher string) (string, string) {
	test.Helper()
	prefix := test.TempDir()
	modules := filepath.Join(prefix, "lib", "node_modules")
	binary := filepath.Join(modules, platform, "bin", "adamic")
	copyRunning(test, binary)
	script := filepath.Join(modules, launcher, "launcher.cjs")
	if makeError := os.MkdirAll(filepath.Dir(script), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(script, []byte("#!/usr/bin/env node\n"), 0o755); writeError != nil {
		test.Fatal(writeError)
	}
	if makeError := os.Mkdir(filepath.Join(prefix, "bin"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if linkError := os.Symlink(script, filepath.Join(prefix, "bin", "adamic")); linkError != nil {
		test.Fatal(linkError)
	}
	return prefix, binary
}

// Run the way npm installs it, through the launcher npm links onto the `PATH`, --version names that launcher as the
// one that runs it, not as another adamic, and takes its place on the `PATH` as this one's, in both of npm's layouts:
// the platform package nested under the adamic package, and hoisted beside @system-inc/adamic. An adamic before it is
// marked, and another npm prefix's launcher after it is another adamic. Mutants: the launcher rule dropped; the
// installs' roots not compared, so the other prefix's launcher is named as this one's.
func TestVersionNamesTheNpmLauncherThatRunsIt(test *testing.T) {
	test.Parallel()
	for _, layout := range []struct {
		name, platform, launcher string
	}{
		{"nested", "adamic/node_modules/@system-inc/adamic-linux-x64", "adamic"},
		{"hoisted", "@system-inc/adamic-linux-x64", "@system-inc/adamic"},
	} {
		test.Run(layout.name, func(test *testing.T) {
			test.Parallel()
			first := adamicDirectory(test, executableAdamic)
			prefix, binary := npmInstall(test, layout.platform, layout.launcher)
			otherPrefix, _ := npmInstall(test, layout.platform, layout.launcher)
			path := strings.Join(
				[]string{first, filepath.Join(prefix, "bin"), filepath.Join(otherPrefix, "bin")},
				string(os.PathListSeparator),
			)
			code, output, diagnostic := runGuardBinaryIn(
				test,
				binary,
				versionEnvironment(test, path),
				[]string{"--version"},
			)
			want := versionWithoutOthers() +
				"also on PATH: " + filepath.Join(first, "adamic") + " (before this one)\n" +
				"npm launcher on PATH: " + filepath.Join(prefix, "bin", "adamic") + " (runs this one)\n" +
				"also on PATH: " + filepath.Join(otherPrefix, "bin", "adamic") + "\n"
			test.Logf("--version run from the %s npm layout:\n%s", layout.name, output)
			if code != 0 || output != want || diagnostic != "" {
				test.Fatalf(
					"--version from npm's %s layout: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
					layout.name,
					code,
					output,
					diagnostic,
					want,
				)
			}
		})
	}
}

// With no adamic on the `PATH`, --version prints the three lines it always has, and nothing after them.
func TestVersionWithNoOtherAdamicIsUnchanged(test *testing.T) {
	test.Parallel()
	code, output, diagnostic := runGuardCommandIn(test, versionEnvironment(test, test.TempDir()), []string{"--version"})
	if want := versionWithoutOthers(); code != 0 || output != want || diagnostic != "" {
		test.Fatalf(
			"--version with no other adamic: got exit %d, stdout %q, stderr %q; want exit 0 and stdout %q",
			code,
			output,
			diagnostic,
			want,
		)
	}
}

// --version's first line names a release build's version, `0.7.<block>`, as its second word, and a dev build's commit
// alone. TestVersionNamesCommitGoAndClang holds the whole output to versionLine. Mutants: versionLine
// ignoring its version, so a release prints `adamic <commit>`; or putting the commit second.
func TestVersionLineNamesTheReleaseAsItsSecondWord(test *testing.T) {
	test.Parallel()
	commit := "89c1c7958a9cc358b95fa641a97cca31dd3b718d"
	for _, testCase := range []struct {
		version, want, second string
	}{
		{"0.7.4123", "adamic 0.7.4123 (" + commit + ")", "0.7.4123"},
		{"", "adamic " + commit, commit},
	} {
		got := versionLine(testCase.version, commit)
		if got != testCase.want {
			test.Errorf("versionLine(%q, commit) = %q, want %q", testCase.version, got, testCase.want)
		}
		if words := strings.Fields(got); len(words) < 2 || words[1] != testCase.second {
			test.Errorf(
				"versionLine(%q, commit) = %q, whose second word isn't %q",
				testCase.version,
				got,
				testCase.second,
			)
		}
	}
}

// revision reads go build's stamp: the commit, (modified) for a changed tree, unknown with no stamp or no build info.
func TestRevisionReadsTheStamp(test *testing.T) {
	test.Parallel()
	stamped := func(settings ...debug.BuildSetting) *debug.BuildInfo { return &debug.BuildInfo{Settings: settings} }
	commit := debug.BuildSetting{Key: "vcs.revision", Value: "89c1c7958a9cc358b95fa641a97cca31dd3b718d"}
	for _, testCase := range []struct {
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
		if got := revision(testCase.information, testCase.ok); got != testCase.want {
			test.Errorf("revision(%v, %v) = %q, want %q", testCase.information, testCase.ok, got, testCase.want)
		}
	}
}

func TestBuildWasiSanitizeTargetBeforeSource(test *testing.T) {
	test.Parallel()
	source := "testdata/build_target.a"
	assertWasiSanitizeRefusal(test, source, []string{
		"build",
		"--target",
		"wasm32-wasi",
		source,
		"-o",
		filepath.Join(test.TempDir(), "out.wasm"),
		"--sanitize",
	})
}

func TestBuildWasiSanitizeTargetAfterSource(test *testing.T) {
	test.Parallel()
	source := "testdata/build_target.a"
	assertWasiSanitizeRefusal(test, source, []string{
		"build",
		source,
		"-o",
		filepath.Join(test.TempDir(), "out.wasm"),
		"--target",
		"wasm32-wasi",
		"--sanitize",
	})
}

// --debug is refused on wasm32-wasi rather than ignored: the module would carry no line table. Mutant: drop
// ValidateOptions' Debug refusal, and the build goes on to WASI_SYSROOT or the SDK.
func TestBuildWasiDebugTarget(test *testing.T) {
	test.Parallel()
	source := "testdata/build_target.a"
	assertWasiTargetRefusal(test, source, []string{
		"build",
		"--target",
		"wasm32-wasi",
		source,
		"-o",
		filepath.Join(test.TempDir(), "out.wasm"),
		"--debug",
	}, "adamic: native: debug builds are not supported for wasm32-wasi\n")
}

func assertWasiSanitizeRefusal(test *testing.T, source string, arguments []string) {
	test.Helper()
	assertWasiTargetRefusal(test, source, arguments, "adamic: native: sanitizers are not supported for wasm32-wasi\n")
}

func assertWasiTargetRefusal(test *testing.T, source string, arguments []string, want string) {
	test.Helper()
	// A failed load must not stand in for the unsupported-options refusal.
	if code, _, diagnostic := runGuardCommand(test, []string{"types", source}); code != 0 || diagnostic != "" {
		test.Fatalf("fixture must load: got exit %d and stderr %q", code, diagnostic)
	}
	code, output, diagnostic := runGuardCommand(test, arguments)
	if code != 1 || output != "" || diagnostic != want {
		test.Fatalf(
			"%v: got exit %d, stdout %q, stderr %q; want exit 1 and stderr %q",
			arguments,
			code,
			output,
			diagnostic,
			want,
		)
	}
}

func runGuardCommand(test *testing.T, arguments []string) (int, string, string) {
	test.Helper()
	return runGuardCommandIn(test, os.Environ(), arguments)
}

// runGuardCommandIn is runGuardCommand under an environment of the test's own.
func runGuardCommandIn(test *testing.T, environment []string, arguments []string) (int, string, string) {
	test.Helper()
	return runGuardBinaryIn(test, os.Args[0], environment, arguments)
}

// runGuardBinaryIn is runGuardCommandIn running binary, a copy of the test binary, in place of the test binary itself.
func runGuardBinaryIn(test *testing.T, binary string, environment []string, arguments []string) (int, string, string) {
	test.Helper()
	if refusal := guardArgumentRefusal(arguments); refusal != nil {
		test.Fatal(refusal)
	}
	// Reuse the CLI test driver, which exits with run's status in an isolated process.
	command := exec.CommandContext(
		test.Context(),
		binary,
		append([]string{"-test.run=^TestExplainChecksDriver$", "--"}, arguments...)...,
	)
	command.Env = append(environment, "ADAMIC_EXPLAIN_TEST_DRIVER=1")
	output, diagnostic, captureError := child_guard.Capture(test_deadline.Context(test), command)
	code := 0
	if captureError != nil {
		if exit, ok := captureError.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			test.Fatal(captureError)
		}
	}
	return code, string(output), programStderr(test, string(diagnostic))
}

// guardArgumentRefusal is why a guard command can't be run with arguments, nil when it can. An argument that names a
// path, one holding a slash or naming a file that exists, must lie under the package's testdata, or under a temporary
// directory and outside the module's tree, so a guard command reads no file of the tree but the package's own
// fixtures. The temporary directories are os.TempDir() and, when it is set, `GOTMPDIR`, where testing makes every
// test.TempDir(). The value of a flag written `-name=value` is read as an argument; a path through `..` is refused
// whole, since `..` after a link names another directory than the one it reads as. A relative path resolves against
// the test's working directory, which is the child's own since runGuardBinaryIn sets no `command.Dir`; a wrapper that
// sets one must resolve against it here too.
func guardArgumentRefusal(arguments []string) error {
	workingDirectory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return workingDirectoryError
	}
	testdata, testdataError := resolvedThroughLinks(filepath.Join(workingDirectory, "testdata"))
	if testdataError != nil {
		return testdataError
	}
	var temporaries []string
	for _, temporary := range []string{os.TempDir(), os.Getenv("GOTMPDIR")} {
		if temporary == "" {
			continue
		}
		resolved, resolveError := resolvedThroughLinks(temporary)
		if resolveError != nil {
			return resolveError
		}
		temporaries = append(temporaries, resolved)
	}
	tree, treeError := moduleRoot(workingDirectory)
	if treeError != nil {
		return treeError
	}
	for _, argument := range arguments {
		value := argument
		if strings.HasPrefix(argument, "-") {
			_, flagValue, hasValue := strings.Cut(argument, "=")
			if !hasValue {
				continue
			}
			value = flagValue
		}
		if value == "" {
			continue
		}
		_, statError := os.Lstat(value)
		if !strings.ContainsRune(value, '/') && !strings.ContainsRune(value, filepath.Separator) && statError != nil {
			continue
		}
		if slices.Contains(strings.Split(filepath.ToSlash(value), "/"), "..") {
			return fmt.Errorf("the guard command's argument %q names a path through a `..` element", argument)
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(workingDirectory, value)
		}
		resolved, resolveError := resolvedThroughLinks(value)
		if resolveError != nil {
			return fmt.Errorf("the guard command's argument %q: %w", argument, resolveError)
		}
		temporary := slices.ContainsFunc(temporaries, func(directory string) bool {
			return pathWithin(resolved, directory)
		})
		if !pathWithin(resolved, testdata) && (!temporary || pathWithin(resolved, tree)) {
			return fmt.Errorf(
				"the guard command's argument %q names %s, outside the package's testdata and the temporary directories %q",
				argument,
				resolved,
				temporaries,
			)
		}
	}
	return nil
}

// resolvedThroughLinks is the absolute path with the links of its longest existing ancestor resolved, so a path not
// made yet, an output, resolves as the directory it would be made in.
func resolvedThroughLinks(absolute string) (string, error) {
	existing, missing := absolute, ""
	for {
		resolved, resolveError := filepath.EvalSymlinks(existing)
		if resolveError == nil {
			return filepath.Join(resolved, missing), nil
		}
		parent := filepath.Dir(existing)
		if !errors.Is(resolveError, fs.ErrNotExist) || parent == existing {
			return "", resolveError
		}
		missing = filepath.Join(filepath.Base(existing), missing)
		existing = parent
	}
}

// moduleRoot is the directory, links resolved, of the go.mod nearest above directory: the tree a guard command must
// read no file of.
func moduleRoot(directory string) (string, error) {
	for current := directory; ; current = filepath.Dir(current) {
		if _, statError := os.Stat(filepath.Join(current, "go.mod")); statError == nil {
			return resolvedThroughLinks(current)
		}
		if filepath.Dir(current) == current {
			return "", fmt.Errorf("no go.mod above %s", directory)
		}
	}
}

// pathWithin says whether path is directory or lies below it.
func pathWithin(path string, directory string) bool {
	relative, relativeError := filepath.Rel(directory, path)
	return relativeError == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// A guard command takes the package's testdata fixtures, test.TempDir() paths, made or not yet, and words, and refuses
// any other path: a file of the package outside testdata, another package's file, a path through .., a flag's value
// naming one, and a link in a temporary directory to a file of the tree. The build floor's row for runGuardCommandIn
// says its arguments name no file of the tree but these, and this holds it for every caller. Mutants: the check
// dropped, and every refused row passes; testdata widened to the package's directory, and its own main.go passes.
func TestAGuardCommandTakesNoPathOutsideTestdataAndTemporaryDirectories(test *testing.T) {
	test.Parallel()
	temporary := test.TempDir()
	// The guard asks whether the file is there and refuses it for its place, so nothing opens it.
	// Reads paths: go/command/adamic_gate/main.go
	otherPackage, absoluteError := filepath.Abs(filepath.Join("..", "adamic_gate", "main.go"))
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	ownFile, ownError := filepath.Abs("main.go")
	if ownError != nil {
		test.Fatal(ownError)
	}
	link := filepath.Join(temporary, "link.a")
	if linkError := os.Symlink(ownFile, link); linkError != nil {
		test.Fatal(linkError)
	}
	for _, arguments := range [][]string{
		nil,
		{"--help"},
		{"upgrade", "0.7.1", "extra"},
		{"build", "missing.a", "--sanitize", "-o", "out"},
		{"types", "testdata/build_target.a", "testdata/types/second.a"},
		{"types", "testdata/types/abstract_field.a", "testdata/types/declare_field.a"},
		{"build", "--target", "wasm32-wasi", "testdata/build_target.a", "-o", filepath.Join(temporary, "out.wasm")},
		{"build", "testdata/build_target.a", "-o", filepath.Join(temporary, "not", "made", "yet")},
		{"c", commonJsProgram(test), "--module-format", "commonjs-bundle"},
	} {
		if refusal := guardArgumentRefusal(arguments); refusal != nil {
			test.Errorf("%q: refused (%v), want it taken", arguments, refusal)
		}
	}
	// The guard asks whether README.md is there and refuses it for its `..`, so nothing opens it.
	// Reads paths: README.md
	for _, arguments := range [][]string{
		{"types", "main.go"},
		{"types", otherPackage},
		{"types", "../../../README.md"},
		{"types", "testdata/../main.go"},
		{"build", "testdata/build_target.a", "-o", "../out"},
		{"build", "testdata/build_target.a", "--output=" + otherPackage},
		{"types", link},
	} {
		if refusal := guardArgumentRefusal(arguments); refusal == nil {
			test.Errorf("%q: taken, want it refused for a path outside testdata and the temporary directory", arguments)
		}
	}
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
var coverageMessagesEndingInNewline = []string{
	"writing ",
	"coverage counter mode clash: ",
	"coverage counter granularity clash: ",
}

// programStderr is a covered child's stderr as the program wrote it. Go's coverage runtime names the meta temp file
// by the nanosecond with no pid, so a covered child of a test binary can write that error into the shared coverage
// directory as it exits, and an exact-stderr test would go red on a line that is not the program's (#r09q15d). Each
// line it drops is logged, so the unit's log keeps the evidence.
func programStderr(test *testing.T, stderr string) string {
	test.Helper()
	kept, dropped := withoutCoverageEmitFailures(stderr)
	for _, line := range dropped {
		test.Logf("dropped a line Go's coverage runtime wrote to the child's stderr: %q", line)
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

// coverageEmitFailureMessage is what follows a coverageEmitFailures prefix at the start of line, and whether one
// starts it.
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
func TestWithoutCoverageEmitFailures(test *testing.T) {
	test.Parallel()
	failure := coverageMetaEmitFailure +
		"writing covmeta.0123: rename from tmp.covmeta.0123456 failed: rename a b: no such file or directory"
	unitFailure := coverageMetaEmitFailure +
		"writing /x/covmeta.0123: rename from /x/tmp.covmeta.01234567 failed: " +
		"rename /x/tmp.covmeta.01234567 /x/covmeta.0123: no such file or directory"
	closing := coverageMetaEmitFailure + "closing meta data temp file: file already closed"
	counter := coverageCounterEmitFailure +
		"writing /x/covcounters.0123.45.678: rename from /x/tmp.covcounters.0123 failed: " +
		"rename /x/tmp.covcounters.0123 /x/covcounters.0123.45.678: no such file or directory"
	counterClosing := coverageCounterEmitFailure + "closing counter data file: file already closed"
	clash := coverageMetaEmitFailure + "coverage counter mode clash: package a uses mode=1, but package b uses mode=set"
	for _, scenario := range []struct {
		name, stderr, wantKept string
		wantDropped            []string
	}{
		{"only the usage text", usage + "\n", usage + "\n", nil},
		{"the usage text then the Go line", usage + "\n" + failure + "\n", usage + "\n", []string{failure}},
		{
			"the Go line between two program lines",
			"first\n" + failure + "\nsecond\n",
			"first\nsecond\n",
			[]string{failure},
		},
		{
			"a program line that mentions the failure",
			"adamic: saw " + coverageMetaEmitFailure + "x\n",
			"adamic: saw " + coverageMetaEmitFailure + "x\n",
			nil,
		},
		{
			"a program line that mentions the counter failure",
			"adamic: saw " + coverageCounterEmitFailure + "x\n",
			"adamic: saw " + coverageCounterEmitFailure + "x\n",
			nil,
		},
		{
			"the prefix without its colon and space",
			"error: coverage meta-data emit failed\n",
			"error: coverage meta-data emit failed\n",
			nil,
		},
		{
			"the prefix with its colon and no space",
			"error: coverage meta-data emit failed:x\n",
			"error: coverage meta-data emit failed:x\n",
			nil,
		},
		{
			"the counter prefix without its colon and space",
			"error: coverage counter data emit failed\n",
			"error: coverage counter data emit failed\n",
			nil,
		},
		{"empty", "", "", nil},
		{"a final Go line with no newline", "first\n" + failure, "first\n", []string{failure}},
		{"a final program line with no newline", "first\nlast", "first\nlast", nil},
		{
			"the real shape: usage, a writing failure and its blank line",
			usage + "\n" + unitFailure + "\n\n",
			usage + "\n",
			[]string{unitFailure + " + blank line"},
		},
		{
			"a writing failure then a program line that is not empty",
			usage + "\n" + unitFailure + "\nlast\n",
			usage + "\nlast\n",
			[]string{unitFailure},
		},
		{
			"a writing failure as the last line with no blank line",
			usage + "\n" + unitFailure + "\n",
			usage + "\n",
			[]string{unitFailure},
		},
		{
			"a writing failure then two blank lines",
			usage + "\n" + unitFailure + "\n\n\n",
			usage + "\n\n",
			[]string{unitFailure + " + blank line"},
		},
		{
			"a blank line after a program line after a failure",
			unitFailure + "\nlast\n\n",
			"last\n\n",
			[]string{unitFailure},
		},
		{"a failure that is not a writing one, then an empty line", closing + "\n\n", "\n", []string{closing}},
		{
			"a clash message and its blank line",
			usage + "\n" + clash + "\n\n",
			usage + "\n",
			[]string{clash + " + blank line"},
		},
		{
			"a counter writing failure and its blank line",
			usage + "\n" + counter + "\n\n",
			usage + "\n",
			[]string{counter + " + blank line"},
		},
		{
			"a counter writing failure with no blank line",
			usage + "\n" + counter + "\n",
			usage + "\n",
			[]string{counter},
		},
		{
			"a counter failure that is not a writing one, then an empty line",
			counterClosing + "\n\n",
			"\n",
			[]string{counterClosing},
		},
		{
			"a meta and a counter failure together",
			usage + "\n" + unitFailure + "\n\n" + counter + "\n\n",
			usage + "\n",
			[]string{unitFailure + " + blank line", counter + " + blank line"},
		},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			test.Parallel()
			kept, dropped := withoutCoverageEmitFailures(scenario.stderr)
			if kept != scenario.wantKept || !slices.Equal(dropped, scenario.wantDropped) {
				test.Errorf(
					"withoutCoverageEmitFailures(%q) = %q and %q, want %q and %q",
					scenario.stderr,
					kept,
					dropped,
					scenario.wantKept,
					scenario.wantDropped,
				)
			}
		})
	}
}
