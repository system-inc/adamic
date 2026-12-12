// Command adamic-performance writes Performance.jsonc, Adamic's performance at one commit as a single snapshot:
//
//	adamic-performance -adamic <adamic> -out <path> [-previous <path>] -commit <40-hex sha>
//		[-rounds 5] [-execute-rounds 3] [-held-quiet]
//	adamic-performance -out <path> -previous <path> -commit <40-hex sha> -unmeasured "<why>"
//
// The line runs it from the repository's root in every landing commit and commits what it writes, so git's history of
// the file is the series and each landing's diff shows what moved (#hed1mkb). It measures two halves, each number the
// median of its rounds with their minimum and maximum. The compile half: a cold build of hello, then warm builds and
// adamic c of four programs, interleaved over -rounds. The execute half, after it on the same caches: bench's everyday
// programs and primes_parallel, each run natively and on Node as bench runs them, through go/internal/benchmark's
// reaper, interleaved over -execute-rounds, every run's answer held to Node's (measureExecute). Every child gets a
// temporary directory's caches, so the cold build is cold and nothing touches this machine's, and Node must be on
// `PATH`.
//
// The note compares against -previous: a number moved only when its new range doesn't overlap the old one, and a
// different machine, tool or round count is named, never compared (compareNote). The second form measures nothing: it
// keeps -previous's numbers under the new commit and says why (unmeasuredSnapshot).
//
// Nothing that builds or tests reads the file, which is written after the gate; the no_reader package holds that.
package main

import (
	"bytes"
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/benchmark"
)

// fullCommit is a commit as -commit takes it: all 40 hex digits, so the file names one commit forever.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// printedLines is how many of a failed child's first lines its error carries.
const printedLines = 12

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(arguments []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("adamic-performance", flag.ContinueOnError)
	flags.SetOutput(stderr)
	adamic := flags.String("adamic", "", "the built adamic binary to measure")
	out := flags.String("out", "", "where to write the snapshot")
	previousPath := flags.String(
		"previous",
		"",
		"the snapshot before this one, to compare against, or whose numbers -unmeasured keeps",
	)
	commit := flags.String("commit", "", "the 40-hex commit the snapshot is of")
	rounds := flags.Int("rounds", 5, "how many interleaved rounds of warm builds and of adamic c")
	executeRounds := flags.Int(
		"execute-rounds",
		3,
		"how many interleaved rounds of every execute program, natively and on Node",
	)
	heldQuiet := flags.Bool("held-quiet", false, "the machine was held quiet for the measure")
	unmeasured := flags.String("unmeasured", "", "measure nothing, keep -previous's numbers, and say why")
	if parseError := flags.Parse(arguments); parseError != nil {
		return 2
	}
	unmeasuredGiven := false
	flags.Visit(func(set *flag.Flag) {
		if set.Name == "unmeasured" {
			unmeasuredGiven = true
		}
	})
	if writeError := write(writeRequest{
		log:             stderr,
		adamic:          *adamic,
		out:             *out,
		previous:        *previousPath,
		commit:          *commit,
		rounds:          *rounds,
		executeRounds:   *executeRounds,
		heldQuiet:       *heldQuiet,
		unmeasured:      *unmeasured,
		unmeasuredGiven: unmeasuredGiven,
	}); writeError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(stderr, "adamic-performance:", writeError)
		return 1
	}
	return 0
}

// A writeRequest is the command's flags, and log, where it says what it did beside the file.
type writeRequest struct {
	log             io.Writer
	adamic          string
	out             string
	previous        string
	commit          string
	rounds          int
	executeRounds   int
	heldQuiet       bool
	unmeasured      string
	unmeasuredGiven bool
}

// write makes the snapshot the request asks for and writes it to its out, or writes nothing: a file with a number
// missing is never written.
func write(request writeRequest) error {
	if request.out == "" {
		return errors.New("-out names where to write the snapshot")
	}
	if !fullCommit.MatchString(request.commit) {
		return fmt.Errorf("-commit takes a full 40-hex commit, and %q isn't one", request.commit)
	}
	var previous *snapshot
	if request.previous != "" {
		data, readError := os.ReadFile(request.previous)
		if readError != nil {
			return readError
		}
		read, decodeSnapshotError := decodeSnapshot(data)
		if decodeSnapshotError != nil {
			return fmt.Errorf("-previous %s: %w", request.previous, decodeSnapshotError)
		}
		previous = &read
	}
	var written snapshot
	if request.unmeasuredGiven {
		if strings.TrimSpace(request.unmeasured) == "" {
			return errors.New("-unmeasured takes why the commit wasn't measured")
		}
		if previous == nil {
			return errors.New("-unmeasured keeps -previous's numbers, so it needs -previous")
		}
		written = unmeasuredSnapshot(*previous, request.commit, request.unmeasured)
	} else {
		measured, measureSnapshotError := measureSnapshot(request, previous)
		if measureSnapshotError != nil {
			return measureSnapshotError
		}
		written = measured
	}
	data, encodeSnapshotError := encodeSnapshot(written)
	if encodeSnapshotError != nil {
		return encodeSnapshotError
	}
	return replaceFile(request.out, data)
}

// replaceFile writes data to path whole or not at all: to a temporary file beside it, then renamed over it, so a write
// that fails partway (a full disk) leaves the old file, never half of the new one.
func replaceFile(path string, data []byte) (replaceError error) {
	temporary, temporaryFileError := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if temporaryFileError != nil {
		return temporaryFileError
	}
	// The temporary file is gone once the rename lands it at path, so only a failed write leaves one to remove.
	defer func() {
		if removeError := os.Remove(temporary.Name()); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			replaceError = errors.Join(replaceError, removeError)
		}
	}()
	if _, writeError := temporary.Write(data); writeError != nil {
		return errors.Join(writeError, temporary.Close())
	}
	if chmodError := temporary.Chmod(0o644); chmodError != nil {
		return errors.Join(chmodError, temporary.Close())
	}
	if closeError := temporary.Close(); closeError != nil {
		return closeError
	}
	return os.Rename(temporary.Name(), path)
}

// measureSnapshot measures this commit from the repository's root, the working directory, and notes it against
// previous.
func measureSnapshot(request writeRequest, previous *snapshot) (snapshot, error) {
	if request.adamic == "" {
		return snapshot{}, errors.New("-adamic names the built adamic binary to measure")
	}
	if request.rounds < 1 {
		return snapshot{}, fmt.Errorf("-rounds is at least 1, and it's %d", request.rounds)
	}
	if request.executeRounds < 1 {
		return snapshot{}, fmt.Errorf("-execute-rounds is at least 1, and it's %d", request.executeRounds)
	}
	// Every child runs in its program's own directory, so a relative binary would name another file there.
	adamic, absolutePathError := filepath.Abs(request.adamic)
	if absolutePathError != nil {
		return snapshot{}, absolutePathError
	}
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return snapshot{}, workingDirectoryError
	}
	if module, readError := os.ReadFile(
		filepath.Join(root, "go.mod"),
	); readError != nil || !strings.Contains(string(module), "module github.com/system-inc/adamic\n") {
		return snapshot{}, fmt.Errorf(
			"adamic-performance runs from the adamic repository's root, and %s isn't it",
			root,
		)
	}
	// The tools are read first, so a toolchain that can't answer fails before minutes of measuring.
	versions, readToolsError := readTools(adamic)
	if readToolsError != nil {
		return snapshot{}, readToolsError
	}
	if versions.Node == "" {
		return snapshot{}, errors.New("the execute half runs every program on Node too, and there is no node on PATH")
	}
	name, hostnameError := os.Hostname()
	if hostnameError != nil {
		return snapshot{}, hostnameError
	}
	work, temporaryDirectoryError := os.MkdirTemp("", "adamic-performance-")
	if temporaryDirectoryError != nil {
		return snapshot{}, temporaryDirectoryError
	}
	defer func() {
		if removeError := os.RemoveAll(work); removeError != nil && request.log != nil {
			// Ignored: the numbers stand whether or not their temporary directory went, and the log is the only place
			// left to say one was left behind.
			fmt.Fprintf(request.log, "adamic-performance: leaving %s: %v\n", work, removeError)
		}
	}()

	started := time.Now()
	loadBefore, loadAverageError := loadAverage()
	if loadAverageError != nil {
		return snapshot{}, loadAverageError
	}
	compiling := compileRequest{root: root, work: work, rounds: request.rounds}
	measured, measureCompileError := measureCompile(compiling, adamicRunner(adamic))
	if measureCompileError != nil {
		return snapshot{}, measureCompileError
	}
	// The reaper is built here, after the compile half and before anything in the execute half is timed, into work, so
	// it goes when work does. Built before the compile half, its untimed clang run would warm clang's pages for the
	// cold build of hello, whose number would then read faster for a reason that isn't the commit's.
	reaper, buildReaperError := benchmark.BuildReaper(work)
	if buildReaperError != nil {
		return snapshot{}, buildReaperError
	}
	// The execute half runs here, before work is removed, since tokenizer's and trees' binaries are its warm builds'.
	executed, archivesBuilt, measureExecuteError := measureExecute(
		executeRequest{compile: compiling, rounds: request.executeRounds},
		adamicRunner(adamic),
		reaperTimer(reaper, executeEnvironment()),
	)
	if measureExecuteError != nil {
		return snapshot{}, measureExecuteError
	}
	if line := archivesLine(archivesBuilt); line != "" && request.log != nil {
		// Ignored: the line tells a watcher which runtime archives the measure built, which the snapshot never holds,
		// so a log that can't take it changes no number.
		fmt.Fprint(request.log, line)
	}
	loadAfter, loadAverageError := loadAverage()
	if loadAverageError != nil {
		return snapshot{}, loadAverageError
	}

	current := snapshot{
		Schema:         schemaVersion,
		Commit:         request.commit,
		MeasuredCommit: request.commit,
		MeasuredAt:     started.UTC().Format(time.RFC3339),
		Machine: machine{
			Name:       name,
			Cpu:        cpuModel(),
			Cores:      runtime.NumCPU(),
			LoadBefore: loadBefore,
			LoadAfter:  loadAfter,
			HeldQuiet:  request.heldQuiet,
		},
		Tools:   versions,
		Compile: measured,
		Execute: executed,
	}
	current.Note = compareNote(previous, current)
	return current, nil
}

// readTools reads the versions the numbers depend on. clang's is the one native_runtime keys the runtime archive by,
// read through it, so this command names no C compiler of its own (go/internal/compiler_census); the adamic binary's Go
// is from its build information; Node's is left out where there is none on `PATH`.
func readTools(adamic string) (tools, error) {
	information, readFileError := buildinfo.ReadFile(adamic)
	if readFileError != nil {
		return tools{}, fmt.Errorf("reading %s's build information: %w", adamic, readFileError)
	}
	_, _, _, clangVersion, runtimeInputsError := native_runtime.RuntimeInputs("", native_runtime.Options{}, nil)
	if runtimeInputsError != nil {
		return tools{}, runtimeInputsError
	}
	versions := tools{Adamic: information.GoVersion, Clang: firstLine(clangVersion)}
	if node, lookPathError := exec.LookPath("node"); lookPathError == nil {
		output, outputError := exec.Command(node, "--version").Output()
		if outputError != nil {
			return tools{}, fmt.Errorf("%s --version: %w", node, outputError)
		}
		versions.Node = firstLine(string(output))
	}
	return versions, nil
}

// adamicRunner runs children of the adamic binary at adamic, each clocked by wall time around its process. A child's
// environment is this process's, without the settings the measure gives its own, so a log or a cache set where this
// runs never reaches a child the measure didn't hand one.
func adamicRunner(adamic string) runner {
	return func(child child) (childResult, error) {
		command := exec.Command(adamic, child.arguments...)
		command.Dir = child.directory
		command.Env = append(environment(), child.environment...)
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		command.Stderr = &stderr
		if child.keepOutput {
			command.Stdout = &stdout
		} else {
			// The null device is a file, so the child writes to it directly and nothing copies its output.
			discard, openError := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
			if openError != nil {
				return childResult{}, openError
			}
			// Ignored: the null device keeps nothing, so a close that fails loses nothing the measure reads.
			defer discard.Close()
			command.Stdout = discard
		}
		started := time.Now()
		runError := command.Run()
		elapsed := time.Since(started)
		if runError != nil {
			return childResult{}, fmt.Errorf(
				"adamic %s in %s: %w\n%s",
				strings.Join(child.arguments, " "),
				child.directory,
				runError,
				firstLines(stderr.String()+stdout.String(), printedLines),
			)
		}
		return childResult{elapsed: elapsed, stdout: stdout.Bytes()}, nil
	}
}

// measureSettings are the variables the measure sets for its children itself, a build's log and its two caches.
var measureSettings = []string{"ADAMIC_BUILD_LOG", "ADAMIC_BUILD_CACHE_DIR", "XDG_CACHE_HOME"}

// environment is this process's, without measureSettings.
func environment() []string {
	kept := []string{}
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if slices.Contains(measureSettings, name) {
			continue
		}
		kept = append(kept, variable)
	}
	return kept
}

// loadAverage is the machine's 1, 5 and 15 minute load, from /proc/loadavg on Linux and sysctl on macOS.
func loadAverage() ([3]float64, error) {
	text := ""
	if contents, readError := os.ReadFile("/proc/loadavg"); readError == nil {
		text = string(contents)
	} else if output, outputError := exec.Command("sysctl", "-n", "vm.loadavg").Output(); outputError == nil {
		text = strings.Trim(strings.TrimSpace(string(output)), "{} ")
	} else {
		return [3]float64{}, errors.New("no load average: neither /proc/loadavg nor sysctl vm.loadavg answered")
	}
	fields := strings.Fields(text)
	if len(fields) < 3 {
		return [3]float64{}, fmt.Errorf("the load average %q isn't three numbers", text)
	}
	var load [3]float64
	for index := range load {
		value, parseError := strconv.ParseFloat(fields[index], 64)
		if parseError != nil {
			return [3]float64{}, fmt.Errorf("the load average %q isn't three numbers", text)
		}
		load[index] = value
	}
	return load, nil
}

// cpuModel is the processor's name, as go/performance/run.go's cpuModel reads it.
func cpuModel() string {
	if runtime.GOOS == "darwin" {
		if output, outputError := exec.Command(
			"sysctl",
			"-n",
			"machdep.cpu.brand_string",
		).Output(); outputError == nil {
			return strings.TrimSpace(string(output))
		}
	}
	if contents, readError := os.ReadFile("/proc/cpuinfo"); readError == nil {
		for _, line := range strings.Split(string(contents), "\n") {
			if name, found := strings.CutPrefix(line, "model name"); found {
				return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), ":"))
			}
		}
	}
	return "unknown processor"
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

// firstLines is text's first count lines, so a failed child's error says what it printed without all of it.
func firstLines(text string, count int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[:min(count, len(lines))], "\n")
}
