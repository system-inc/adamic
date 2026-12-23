package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// game/lay-toolchains.sh runs only as root on an image builder that can reach the network, and installs into
// /opt/bench-game, so these tests never run it. They read it as text, lift the lines each one holds out of it by their
// own shapes, as the script stands when the test runs, and run those alone under bash, with uname stood in to answer
// the machine the case names and curl, wget and apt-get stood in to refuse, so nothing is fetched and nothing needs
// root.

// layToolchainsLines are game/lay-toolchains.sh's lines, as the script stands.
func layToolchainsLines(test *testing.T) []string {
	test.Helper()
	// Reads: go/performance/game/lay-toolchains.sh
	source, readError := os.ReadFile(filepath.Join("game", "lay-toolchains.sh"))
	if readError != nil {
		test.Fatal(readError)
	}
	return strings.Split(string(source), "\n")
}

// liftedLines are the script's lines from the first that starts says is the start through the first after it that
// ends says is the end, as sed's /start/,/end/p prints them, and the test fails where the start or the end isn't there.
func liftedLines(test *testing.T, lines []string, starts, ends func(line string) bool) []string {
	test.Helper()
	start := slices.IndexFunc(lines, starts)
	if start < 0 {
		test.Fatal("game/lay-toolchains.sh holds no line the lift starts at")
	}
	end := slices.IndexFunc(lines[start+1:], ends)
	if end < 0 {
		test.Fatalf("game/lay-toolchains.sh holds no end after its line %d, %q", start+1, lines[start])
	}
	return lines[start : start+1+end+1]
}

// liftedFunction is the script's function whose first line is opening, through its closing brace at the line's start.
func liftedFunction(test *testing.T, lines []string, opening string) []string {
	test.Helper()
	return liftedLines(
		test,
		lines,
		func(line string) bool { return line == opening },
		func(line string) bool { return line == "}" },
	)
}

// liftedLine is the script's first line that starts with prefix, alone.
func liftedLine(test *testing.T, lines []string, prefix string) []string {
	test.Helper()
	index := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, prefix) })
	if index < 0 {
		test.Fatalf("game/lay-toolchains.sh holds no line that starts %q", prefix)
	}
	return lines[index : index+1]
}

// architectureLines are the script's refuse and architectureOf, which every case lifts.
func architectureLines(test *testing.T, lines []string) []string {
	test.Helper()
	return slices.Concat(
		liftedFunction(test, lines, "refuse() {"),
		liftedFunction(test, lines, "architectureOf() { # machine"),
	)
}

// pinLines are the script's lines from its architecture's read through rustComponents, which set each architecture's
// Go and Rust pins.
func pinLines(test *testing.T, lines []string) []string {
	test.Helper()
	return liftedLines(
		test,
		lines,
		func(line string) bool { return line == `architecture=$(architectureOf "$(uname -m)") || exit 1` },
		func(line string) bool { return strings.HasPrefix(line, "rustComponents=") },
	)
}

// liftedRun is what lifted said and how it ended, run under bash with `set -euo pipefail` on a machine whose
// `uname -m` answers machine, then the shell in then.
type liftedRun struct {
	stdout string
	stderr string
	failed bool
}

// runLifted runs lifted then the shell in then, under bash, uname stood in to answer machine, and curl, wget and
// apt-get stood in to refuse and to write down that they were asked, which the test fails on.
func runLifted(test *testing.T, lifted []string, machine, then string) liftedRun {
	test.Helper()
	directory := test.TempDir()
	bin := filepath.Join(directory, "bin")
	if createDirectoryError := os.Mkdir(bin, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	standIns := map[string]string{
		"uname": "#!/bin/sh\n[ \"${1:-}\" = -m ] || { echo \"stand-in uname asked: $*\" >&2; exit 2; }\n" +
			"echo \"$STAND_IN_MACHINE\"\n",
	}
	for _, fetcher := range []string{"curl", "wget", "apt-get"} {
		standIns[fetcher] = "#!/bin/sh\necho \"" + fetcher + " $*\" >> \"$STAND_IN_ASKED\"\nexit 2\n"
	}
	for name, script := range standIns {
		if writeError := child_guard.WriteProgram(filepath.Join(bin, name), []byte(script)); writeError != nil {
			test.Fatal(writeError)
		}
	}
	liftedPath, asked := filepath.Join(directory, "lifted.sh"), filepath.Join(directory, "asked")
	if writeError := os.WriteFile(liftedPath, []byte(strings.Join(lifted, "\n")+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	command := toolchain.Command("bash", "-c", `set -euo pipefail; . "$1"; eval "$2"`, "lifted", liftedPath, then)
	if command.Err != nil {
		test.Fatal(command.Err)
	}
	command.Dir = directory
	environment := command.Env
	if environment == nil {
		environment = os.Environ()
	}
	path := os.Getenv("PATH")
	kept := make([]string, 0, len(environment)+4)
	for _, variable := range environment {
		name, value, _ := strings.Cut(variable, "=")
		switch name {
		case "PATH":
			path = value
		case "LC_ALL", "STAND_IN_MACHINE", "STAND_IN_ASKED":
		default:
			kept = append(kept, variable)
		}
	}
	command.Env = append(
		kept,
		"PATH="+bin+string(os.PathListSeparator)+path,
		"LC_ALL=C",
		"STAND_IN_MACHINE="+machine,
		"STAND_IN_ASKED="+asked,
	)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	runError := command.Run()
	if fetched, readError := os.ReadFile(asked); readError == nil {
		test.Fatalf("the lifted lines asked a fetcher on %s:\n%s", machine, fetched)
	} else if !os.IsNotExist(readError) {
		test.Fatal(readError)
	}
	return liftedRun{stdout: stdout.String(), stderr: stderr.String(), failed: runError != nil}
}

// layToolchainsRefusal is what the script says on stderr on a builder whose `uname -m` reads riscv64.
const layToolchainsRefusal = "lay-toolchains.sh: this builder's uname -m reads 'riscv64', neither x86_64 nor aarch64\n"

// The script reads the builder's architecture in Go's word from its own `uname -m`: x86_64 is amd64 and aarch64 is
// arm64, and riscv64 is refused in the script's own words on stderr, with no word on stdout.
//
// Mutant: a riscv64 that maps (`riscv64) echo riscv64 ;;` added to architectureOf), red on riscv64.
func TestLayToolchainsMapsTheBuildersArchitecture(test *testing.T) {
	test.Parallel()
	lifted := architectureLines(test, layToolchainsLines(test))
	for _, testCase := range []struct{ machine, word string }{{"x86_64", "amd64"}, {"aarch64", "arm64"}} {
		run := runLifted(test, lifted, testCase.machine, `architectureOf "$(uname -m)"`)
		if run.failed || run.stdout != testCase.word+"\n" || run.stderr != "" {
			test.Errorf(
				"on %s, architectureOf said %q on stdout and %q on stderr, failed %v; want %q alone",
				testCase.machine,
				run.stdout,
				run.stderr,
				run.failed,
				testCase.word,
			)
		}
	}
	run := runLifted(test, lifted, "riscv64", `architectureOf "$(uname -m)"`)
	if !run.failed || run.stdout != "" || run.stderr != layToolchainsRefusal {
		test.Errorf(
			"on riscv64, architectureOf said %q on stdout and %q on stderr, failed %v; want it refused saying %q",
			run.stdout,
			run.stderr,
			run.failed,
			layToolchainsRefusal,
		)
	}
}

// Each architecture's Go and Rust pins, the sha256s go.dev/dl and static.rust-lang.org post for its tarballs, each with
// its Rust target and the components Rust installs for it. On riscv64 the whole read refuses before any pin is set.
//
// Mutants: arm64's Go sha256 changed (red on aarch64); aarch64 mapped to amd64 (red on aarch64, its pins amd64's).
func TestLayToolchainsPinsEachArchitecturesGoAndRust(test *testing.T) {
	test.Parallel()
	lines := layToolchainsLines(test)
	lifted := slices.Concat(architectureLines(test, lines), pinLines(test, lines))
	pins := `echo "$architecture $goSha256 $rustTarget $rustSha256 $rustComponents"`
	for _, testCase := range []struct{ machine, want string }{
		{
			"x86_64",
			"amd64 49bbb517cfa9eee677e1e7897f7cf9cfdbcf49e05f61984a2789136de359f9bd x86_64-unknown-linux-gnu " +
				"e4f3331794f1a32c56f837030912d80b5a3d9669f4b497c91611d65bd6ada97b " +
				"rustc,cargo,rust-std-x86_64-unknown-linux-gnu\n",
		},
		{
			"aarch64",
			"arm64 faec7f7f8ae53fda0f3d408f52182d942cc89ef5b7d3d9f23ff117437d4b2d2f aarch64-unknown-linux-gnu " +
				"5a4549888504a1a2336d6f6210af945a2c772b487555c432fa1fa08ea72e5b6a " +
				"rustc,cargo,rust-std-aarch64-unknown-linux-gnu\n",
		},
	} {
		run := runLifted(test, lifted, testCase.machine, pins)
		if run.failed || run.stdout != testCase.want || run.stderr != "" {
			test.Errorf(
				"on %s, the pins read %q on stdout and %q on stderr, failed %v; want %q",
				testCase.machine,
				run.stdout,
				run.stderr,
				run.failed,
				testCase.want,
			)
		}
	}
	run := runLifted(test, lifted, "riscv64", pins)
	if !run.failed || run.stdout != "" || run.stderr != layToolchainsRefusal {
		test.Errorf(
			"on riscv64, the pins read %q on stdout and %q on stderr, failed %v; want them refused saying %q",
			run.stdout,
			run.stderr,
			run.failed,
			layToolchainsRefusal,
		)
	}
}

// The script fetches Go's and Rust's tarballs for the builder's architecture, from go.dev and static.rust-lang.org at
// the versions it names, and holds the Go it lays to go version's linux/<architecture>. No amd64 tarball is written in
// beside them: x86_64-unknown-linux-gnu stands once, as amd64's rustTarget, and that one line is set aside before the
// look.
//
// Mutant: Go's tarball hard-coded to linux-amd64 (red on aarch64's URL and on the amd64 tarball written in).
func TestLayToolchainsFetchesEachArchitecturesTarballs(test *testing.T) {
	test.Parallel()
	lines := layToolchainsLines(test)
	lifted := slices.Concat(
		liftedLine(test, lines, "goVersion="),
		liftedLine(test, lines, "rustVersion="),
		architectureLines(test, lines),
		pinLines(test, lines),
		[]string{`fetch() { echo "$1"; }`, "work=/nonexistent"},
		liftedLine(test, lines, `fetch "https://go.dev/`),
		liftedLine(test, lines, `fetch "https://static.rust-lang.org/`),
	)
	for _, testCase := range []struct{ machine, want string }{
		{
			"x86_64",
			"https://go.dev/dl/go1.23.1.linux-amd64.tar.gz\n" +
				"https://static.rust-lang.org/dist/rust-1.84.1-x86_64-unknown-linux-gnu.tar.xz\n",
		},
		{
			"aarch64",
			"https://go.dev/dl/go1.23.1.linux-arm64.tar.gz\n" +
				"https://static.rust-lang.org/dist/rust-1.84.1-aarch64-unknown-linux-gnu.tar.xz\n",
		},
	} {
		run := runLifted(test, lifted, testCase.machine, ":")
		if run.failed || run.stdout != testCase.want || run.stderr != "" {
			test.Errorf(
				"on %s, the fetches named %q on stdout and %q on stderr, failed %v; want %q",
				testCase.machine,
				run.stdout,
				run.stderr,
				run.failed,
				testCase.want,
			)
		}
	}
	goRead := `[ "$goRead" = "go version go$goVersion linux/$architecture" ] || refuse `
	if !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, goRead) }) {
		test.Errorf("game/lay-toolchains.sh holds the Go it lays to no line that starts %q", goRead)
	}
	for number, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || line == "\t\trustTarget=x86_64-unknown-linux-gnu" {
			continue
		}
		for _, written := range []string{"linux-amd64", "linux/amd64", "x86_64-unknown"} {
			if strings.Contains(line, written) {
				test.Errorf("game/lay-toolchains.sh:%d writes %s in: %q", number+1, written, line)
			}
		}
	}
}

// The crates are vendored under their versions: -game tells a crate's rlib from another version's by the
// <package>-<version> directory in the .d file beside it (crateLibrary), and cargo vendor's bare names
// leave it none to find, so every entry that links one has no build.
func TestTheCratesAreVendoredUnderTheirVersions(test *testing.T) {
	test.Parallel()
	vendor := liftedLine(test, layToolchainsLines(test), `(cd "$crate" && CARGO_HOME=`)[0]
	if !strings.Contains(vendor, ` vendor --locked --versioned-dirs "$vendor"`) {
		test.Errorf("game/lay-toolchains.sh vendors the crates without --versioned-dirs: %q", vendor)
	}
}
