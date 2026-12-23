// Game measures Adamic against the Computer Language Benchmarks Game's own Go and Rust entries,
// vendored unchanged in go/performance/game, all four languages on one box.
//
//	go run ./go/performance -game -go <Go 1.23.1's go> -rustc <rustc 1.84.1> \
//		-crates <rust-deps' target/x86_64-unknown-linux-gnu/release/deps> \
//		[-pcre <prefix>] [-samples 15] [-only fasta,nbody] [-seed n]
//
// go/performance/game/programs.json names each program's runners: Adamic native, built by this checkout's
// adamic from the holdout port or the everyday source, Node running the same source, and the game's
// entries, each built as the game built it, with the game's toolchains, which are taken as flags and
// never guessed: Go 1.23.1 with GOAMD64=v2 and a bare go build, and rustc 1.84.1 with the game's
// flags, linked with --extern against the rlibs go/performance/game/rust-deps builds. The two regexredux
// entries link `PCRE`: with -pcre, the prefix libpcre and libpcre2 are unpacked under, their builds get
// its headers and libraries and their runs LD_LIBRARY_PATH at them; without it, the system's. Every
// build is a named step, bounded as compare.go bounds its steps; one that stops is a gap with the
// compiler's line. The report is printed whole either way, and the run then ends red when one of the
// game's entries has no timing, whether it didn't build, didn't run or didn't answer as Node did.
//
// Every runner's output is checked against Node's byte for byte, at the row's size, before any time
// counts, and again on every timed run: a runner whose output isn't Node's is a gap, never a timing.
// A program that reads fasta's output gets the file compare.go's makeInput makes, as the first
// argument for Adamic and Node, as the holdout ports read it, and on standard input for Go and Rust,
// with 0 as their argument, as the game runs them.
//
// Each sample runs the four floors, a program that only prints in each language, as often as it takes
// to time each at least floorRuns times over the samples, then each program's runners, in an order
// rotated one place every two samples and reversed on odd samples, so no runner always follows the
// same one. Every native binary gets fresh pages before each sample
// and every run an ADAMIC_BENCH_PAD of random length, as in compare.go. Each runner's wall, user and
// system time and peak resident set are each its own best of -samples runs, and a best within its
// language's floor is refused, as run.go refuses one. When perf can count, instructions:u come from
// perf stat runs made after the timed ones, each runner's median of three: perf's own start and
// resident set would land in a timed run's wall time and peak.
//
// The report is one table per basis: the game's fastest entry, its fastest entry that runs one
// thread, and, where the fastest needs an instruction set beyond the baseline, its fastest portable
// one. Every row says the basis it stands on and whether it's like for like, and the headline counts
// only one thread against one thread: Adamic's programs here run one thread, so an entry that runs
// several is reported and never headlined. The game's own elapsed time appears as a labeled sanity
// column, from its i5-3330 at its n, never beside ours as a comparison. A call is made on each
// runner's range of wall times, never its best alone: Adamic is faster than an entry only when its
// slowest run beats the entry's fastest, slower only when its fastest trails the entry's slowest, and
// otherwise within the noise. Losses and calls within the noise are listed beside the wins, then every
// gap. The rows are reported and never tuned against, as the holdout's rule says.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/internal/benchmark"
)

// gameSource is where the vendored files and the game's figures came from.
type gameSource struct {
	Archive      string `json:"archive"`
	Blob         string `json:"blob"`
	Sha256       string `json:"sha256"`
	Measurements string `json:"measurements"`
	Repository   string `json:"repository"`
	Commit       string `json:"commit"`
	GameMachine  string `json:"gameMachine"`
}

// gameGo is how the game built its Go entries: go build with this environment, at this version.
type gameGo struct {
	Version     string   `json:"version"`
	Environment []string `json:"environment"`
}

// gameRust is how the game built its Rust entries: rustc with these flags, at this version.
type gameRust struct {
	Version string   `json:"version"`
	Flags   []string `json:"flags"`
}

// A gameProgram is one of the game's programs as measured here.
type gameProgram struct {
	Name string `json:"name"`
	// Adamic is the source Adamic and Node run, a go/performance/ program named without its extension.
	Adamic string `json:"adamic"`
	// Size is n, every Go and Rust entry's first argument; 0 for a program that reads Input on
	// standard input, as the game passes it.
	Size  int           `json:"size"`
	Input *programInput `json:"input"`
	// GameSize is the n of the game's own figures, and Ours, when set, why ours differs from it.
	GameSize int         `json:"gameSize"`
	Ours     string      `json:"ours"`
	Entries  []gameEntry `json:"entries"`
}

// A gameEntry is one of the game's programs in Go or Rust, vendored unchanged.
type gameEntry struct {
	File     string `json:"file"` // under go/performance/game, as the archive names it
	Language string `json:"language"`
	// Bases is every basis the entry stands on for its language: fastest, one thread, portable.
	Bases []string `json:"bases"`
	// Threads is one or several: how many the entry keeps busy, read from the game's CPU time over
	// its elapsed time.
	Threads        string `json:"threads"`
	InstructionSet string `json:"instructionSet"` // what it needs beyond the baseline, when anything
	// Pcre says the entry links `PCRE`, Go's through go-pcre and Rust's through pcre2-sys, so -pcre's
	// headers and libraries are handed to its build and its runs.
	Pcre bool `json:"pcre"`
	// Crates is every crate a Rust entry is linked against with --extern, by package name: those its
	// build line passes with --extern, and those its source names that the game found through -L.
	Crates    []string `json:"crates"`
	BuildLine string   `json:"buildLine"` // the game's, as its program page prints it
	// GameElapsed and GameCpu are the game's own figures, in seconds at its n, for the sanity column.
	GameElapsed float64 `json:"gameElapsed"`
	GameCpu     float64 `json:"gameCpu"`
}

// A gameAbsence is a program with no row, and why.
type gameAbsence struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// A vendoredFile is a file under go/performance/game and its sha256 in the game's archive.
type vendoredFile struct {
	Path   string `json:"path"`
	Sha256 string `json:"sha256"`
}

// The bases an entry stands on. The fastest is the game's fastest entry for its language, mostly
// several threads; one thread is its fastest entry that runs one; portable is its fastest entry that
// needs no instruction set beyond the baseline, listed only where the fastest needs one.
const (
	fastestBasis   = "fastest"
	oneThreadBasis = "one thread"
	portableBasis  = "portable"
)

var gameBases = [...]string{fastestBasis, oneThreadBasis, portableBasis}

// The four languages a row runs in; each has its own floor.
const (
	adamicLanguage = "adamic"
	nodeLanguage   = "node"
	goLanguage     = "go"
	rustLanguage   = "rust"
)

var entryLanguages = [...]string{goLanguage, rustLanguage}

// How many threads an entry keeps busy.
const (
	oneThread      = "one"
	severalThreads = "several"
)

// A result's cells: Adamic, Node, then each entry in programs.json's order.
const (
	gameAdamic     = 0
	gameNode       = 1
	gameFirstEntry = 2
)

// instructionRounds is how many perf runs each runner gets once the timed runs are done; the median
// is reported.
const instructionRounds = 3

// A gameRunner is one way a row's program runs: Adamic native, Node, or one of the game's entries.
type gameRunner struct {
	name     string // adamic, node, or the entry's name in the game's words: go-2, rust-7
	language string // whose floor judges its runs
	command  []string
	input    string // a file on standard input, how the game hands a Go or Rust entry its input
	binary   string // the native binary, given fresh pages before each sample; none for Node
	// environment is what every run of it adds to the process's: LD_LIBRARY_PATH at -pcre's libraries
	// for an entry that links `PCRE`.
	environment []string
	failure     string // why it has no timing: its build stopped, its output isn't Node's, a run failed
	runs        []measurement
	// instructions holds each perf run's instructions:u, and instructionsFailure why one had none.
	instructions        []int64
	instructionsFailure string
}

// A gameResult is one program's measured cells, as the report reads them: Adamic, Node, then each
// entry in programs.json's order.
type gameResult struct {
	benchmark gameProgram
	cells     []gameCell
}

// A gameCell is one runner's figures, each its own best of the runs and judged against its floor, or
// the failure that makes it a gap, with its median instructions:u or why there are none. slowest is
// its slowest finished run, the other end of the range gameCall reads.
type gameCell struct {
	name         string
	language     string
	best         measurement
	slowest      measurement
	instructions string
}

// The three calls gameCall makes of Adamic against an entry.
const (
	adamicFaster   = "faster"
	adamicSlower   = "slower"
	withinTheNoise = "within the noise"
)

// measureGame prints the whole report, then returns an error when one of the game's entries has no
// timing, so the run that left it out ends red.
func measureGame(request gameRequest) error {
	if request.samples < 1 {
		fail(fmt.Errorf("-samples must be at least 1, not %d", request.samples))
	}
	if request.goBinary == "" || request.rustc == "" {
		fail(errors.New(
			"-game builds the game's entries with the game's toolchains and takes their paths, -go <Go 1.23.1's go> and -rustc <rustc 1.84.1>; neither is guessed",
		))
	}
	// The paths are made absolute before benchDirectory moves to the repository's root, so a relative
	// one still names what it named where -game was started.
	var absoluteToolError error
	if request.goBinary, absoluteToolError = absoluteTool(request.goBinary, "go"); absoluteToolError != nil {
		fail(absoluteToolError)
	}
	if request.rustc, absoluteToolError = absoluteTool(request.rustc, "rustc"); absoluteToolError != nil {
		fail(absoluteToolError)
	}
	var absoluteDirectoryError error
	if request.crates, absoluteDirectoryError = absoluteDirectory(
		request.crates,
		"crates",
	); absoluteDirectoryError != nil {
		fail(absoluteDirectoryError)
	}
	if request.pcre, absoluteDirectoryError = absoluteDirectory(request.pcre, "pcre"); absoluteDirectoryError != nil {
		fail(absoluteDirectoryError)
	}
	if request.goModules, absoluteDirectoryError = absoluteDirectory(
		request.goModules,
		"go-modules",
	); absoluteDirectoryError != nil {
		fail(absoluteDirectoryError)
	}
	root, directory, benchDirectoryError := benchDirectory()
	if benchDirectoryError != nil {
		fail(benchDirectoryError)
	}
	file, loadGameError := loadGame(filepath.Join(directory, "game", "programs.json"))
	if loadGameError != nil {
		fail(loadGameError)
	}
	benchmarks, selectGameProgramsError := selectGamePrograms(file, request.only)
	if selectGameProgramsError != nil {
		fail(selectGameProgramsError)
	}
	for _, benchmark := range benchmarks {
		for _, entry := range benchmark.Entries {
			if len(entry.Crates) > 0 && request.crates == "" {
				fail(fmt.Errorf(
					"%s's %s links against crates, so -game takes -crates <directory>: the rlibs `cargo build --release --target x86_64-unknown-linux-gnu` leaves in go/performance/game/rust-deps/target/x86_64-unknown-linux-gnu/release/deps, built with -rustc's toolchain",
					benchmark.Name,
					entryName(entry),
				))
			}
		}
	}
	goVersion, toolchainVersionError := toolchainVersion(request.goBinary, "version", file.Go.Version)
	if toolchainVersionError != nil {
		fail(toolchainVersionError)
	}
	rustVersion, toolchainVersionError := toolchainVersion(request.rustc, "--version", file.Rust.Version)
	if toolchainVersionError != nil {
		fail(toolchainVersionError)
	}
	work, temporaryDirectoryError := os.MkdirTemp("", "adamic-game-")
	if temporaryDirectoryError != nil {
		fail(temporaryDirectoryError)
	}
	defer removeWork(work)
	var buildReaperError error
	// Every runner, Go and Rust's as much as Adamic's, is measured through the reaper, so each peak is its
	// own and never bench's, which here holds the inputs (J-wme5jp2 read 1321.4 MB for every runner).
	if reaper, buildReaperError = benchmark.BuildReaper(work); buildReaperError != nil {
		fail(buildReaperError)
	}

	describeMachine(
		[]runtimeKind{{name: adamicLanguage}, {name: nodeLanguage}, {name: goLanguage}, {name: rustLanguage}},
	)
	if commit, outputError := exec.Command("git", "rev-parse", "HEAD").Output(); outputError == nil {
		printReport("adamic: %s", commit)
	}
	printReport("go: %s, %s\n", request.goBinary, goVersion)
	printReport("rustc: %s, %s\n", request.rustc, rustVersion)
	if request.pcre != "" {
		printReport(
			"pcre: %s, its headers and libraries handed to the entries that link PCRE, which run with LD_LIBRARY_PATH=%s\n",
			request.pcre,
			request.pcreLibraries(),
		)
	} else {
		printReport("pcre: the system's, with no -pcre\n")
	}
	printReport(
		"game: %s (blob %s, sha256 %s) at %s commit %s\n",
		file.Source.Archive,
		file.Source.Blob,
		file.Source.Sha256,
		file.Source.Repository,
		file.Source.Commit,
	)
	printReport("programs: %d; samples: %d\n", len(benchmarks), request.samples)
	printReport(
		"seed: %d, which draws every run's ADAMIC_BENCH_PAD length; -seed %d draws the same again\n",
		request.seed,
		request.seed,
	)
	printReport("load before: %s\n", loadAverage())
	printReport("processes over 5%% CPU at start: %s\n\n", busyProcesses())

	adamic := filepath.Join(work, "adamic")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", adamic, "./go/command/adamic")
	build.Dir = root
	if output, stepError := step("building adamic at this checkout", build); stepError != nil {
		fail(fmt.Errorf("building adamic: %w\n%s", stepError, output))
	}
	builder := gameBuilder{request: request, file: file, directory: directory, root: root, work: work, adamic: adamic}
	floors, floorsError := builder.floors()
	if floorsError != nil {
		fail(floorsError)
	}
	rows := []*gameRow{}
	for _, benchmark := range benchmarks {
		row, rowError := builder.row(benchmark)
		if rowError != nil {
			fail(rowError)
		}
		rows = append(rows, row)
	}
	// Each input is made once, by the generator built with this checkout's adamic, before any run.
	inputs := map[string]string{}
	for _, row := range rows {
		if row.benchmark.Input == nil {
			continue
		}
		key := fmt.Sprintf(
			"%s-%d",
			strings.ReplaceAll(row.benchmark.Input.Generator, "/", "_"),
			row.benchmark.Input.Size,
		)
		path, made := inputs[key]
		if !made {
			var makeInputError error
			path, makeInputError = makeInput(directory, work, adamic, *row.benchmark.Input, key)
			if makeInputError != nil {
				for _, runner := range row.runners {
					if runner.failure == "" {
						runner.failure = "it has no input: " + makeInputError.Error()
					}
				}
				continue
			}
			inputs[key] = path
			printReport("input %s: %s at size %d\n", path, row.benchmark.Input.Generator, row.benchmark.Input.Size)
		}
		row.attach(path)
	}
	for _, row := range rows {
		row.check(request.timeout)
	}

	random := rand.New(rand.NewPCG(request.seed, 0))
	for sample := 0; sample < request.samples; sample++ {
		for _, floor := range floors {
			if floor.binary != "" {
				if freshPagesError := freshPages(floor.binary); freshPagesError != nil {
					fail(freshPagesError)
				}
			}
		}
		for _, row := range rows {
			for _, runner := range row.ready() {
				if runner.binary != "" {
					if freshPagesError := freshPages(runner.binary); freshPagesError != nil {
						fail(freshPagesError)
					}
				}
			}
		}
		// Few samples still time each floor floorRuns times. An entry that does no work can still pass by luck
		// with few samples of its own; floorRuns says how often.
		for range floorsPerRound(request.samples) {
			for _, position := range gameOrder(sample, len(floors)) {
				floor := floors[position]
				result := runFrom(floor.command, "", request.timeout, padded(random, nil)...)
				floor.runs = append(floor.runs, result)
				printProgress("sample %d floor %s: %s\n", sample+1, floor.language, short(result))
			}
		}
		for _, row := range rows {
			ready := row.ready()
			for _, position := range gameOrder(sample, len(ready)) {
				runner := ready[position]
				result := runFrom(runner.command, runner.input, request.timeout, padded(random, runner.environment)...)
				printProgress(
					"sample %d %s %s: %s\n",
					sample+1,
					row.benchmark.Name,
					runner.name,
					short(result),
				)
				switch {
				case result.failure != "":
					runner.failure = fmt.Sprintf("in sample %d it %s", sample+1, result.failure)
				case result.stdout != row.answer:
					runner.failure = fmt.Sprintf(
						"in sample %d its output wasn't Node's: %s",
						sample+1,
						outputDifference(result.stdout, row.answer),
					)
				default:
					runner.runs = append(runner.runs, result)
				}
			}
		}
	}

	instructionsNote := countEveryRunner(work, floors, rows, request.timeout)

	resolution := clockResolution()
	floorSlowest := map[string]measurement{}
	floorCells := []string{}
	for _, floor := range floors {
		slowest := slowestOf(floor.runs)
		if slowest.failure != "" {
			fail(fmt.Errorf(
				"the %s floor, a program that only prints, did not run, so no %s runner can be judged: %s",
				floor.language,
				floor.language,
				slowest.failure,
			))
		}
		floorSlowest[floor.language] = slowest
		floorCells = append(
			floorCells,
			fmt.Sprintf("%s %s to %s", floor.language, seconds(bestOf(floor.runs).elapsed), seconds(slowest.elapsed)),
		)
	}
	results := judgeRows(rows, floorSlowest, resolution)

	printReport(
		"wall clock resolution: %s; floor, a program that only prints, fastest to slowest of every run: %s\n",
		resolution,
		strings.Join(floorCells, ", "),
	)
	printReport(
		"%d interleaved samples: each runs the four floors, often enough to time each at least 15 times in all, then each program's runners, in an order rotated one place every two samples and reversed on odd samples, so no runner always follows the same one. Every native binary gets fresh pages before each sample, and every run an ADAMIC_BENCH_PAD of random length. Each figure is its own best of the runs: wall clock, user and system time across every thread, and peak resident set. Adamic over an entry is Adamic's best wall time over the entry's, below 1.00x where Adamic's best is faster. A call is made on each runner's fastest to slowest run, never its best alone: Adamic is faster only when its slowest run beats the entry's fastest, slower only when its fastest trails the entry's slowest, and otherwise within the noise. Every runner's output was checked against Node's byte for byte before any time counted, and on every run. An entry that runs several threads uses every CPU this box has, where the game's had four.\n",
		request.samples,
	)
	printReport("instructions: %s\n\n", instructionsNote)
	var report bytes.Buffer
	printGameReport(&report, file, results)
	printReport("%s", report.String())
	printReport("\nload after: %s\n", loadAverage())
	return untimedError(results)
}

// judgeRows is each program's runners as the report prints them, each judged against its language's
// floor or carrying the failure that makes it a gap.
func judgeRows(rows []*gameRow, floorSlowest map[string]measurement, resolution time.Duration) []gameResult {
	results := []gameResult{}
	for _, row := range rows {
		result := gameResult{benchmark: row.benchmark}
		for _, runner := range row.runners {
			cell := gameCell{name: runner.name, language: runner.language, instructions: instructionsText(runner)}
			if runner.failure != "" {
				cell.best = measurement{failure: runner.failure}
				cell.slowest = cell.best
			} else {
				cell.best = judge(bestOfEach(runner.runs), floorSlowest[runner.language], resolution)
				cell.slowest = slowestOf(runner.runs)
			}
			result.cells = append(result.cells, cell)
		}
		results = append(results, result)
	}
	return results
}

// untimedError names every Go or Rust entry with no timing, or is nil when each has one: its build
// stopped, it wouldn't run, its output wasn't Node's, or it ran no slower than its floor. A program
// Adamic can't build yet is a gap the report names and expects, but the game's own entry going untimed
// means the box or the run is missing something the measurement needs, and a run that leaves it out
// mustn't read as a pass (J-rg3p9ng exited 0 with no crate found).
func untimedError(results []gameResult) error {
	untimed := []string{}
	for _, result := range results {
		for _, cell := range result.cells {
			entry := cell.language == goLanguage || cell.language == rustLanguage
			if entry && cell.best.failure != "" {
				untimed = append(untimed, result.benchmark.Name+" "+cell.name)
			}
		}
	}
	if len(untimed) == 0 {
		return nil
	}
	return fmt.Errorf(
		"%d of the game's entries have no timing, each with why under the gaps above: %s",
		len(untimed),
		strings.Join(untimed, ", "),
	)
}

// absoluteTool is a toolchain flag's path, found the way a shell finds it and made absolute.
func absoluteTool(name, flagName string) (string, error) {
	path, lookPathError := exec.LookPath(name)
	if lookPathError != nil {
		return "", fmt.Errorf("-%s %s: %w", flagName, name, lookPathError)
	}
	return filepath.Abs(path)
}

// absoluteDirectory is a directory flag's path made absolute, or empty when the flag wasn't given.
func absoluteDirectory(path, flagName string) (string, error) {
	if path == "" {
		return "", nil
	}
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		return "", absolutePathError
	}
	information, statError := os.Stat(absolute)
	if statError != nil {
		return "", fmt.Errorf("-%s: %w", flagName, statError)
	}
	if !information.IsDir() {
		return "", fmt.Errorf("-%s %s isn't a directory", flagName, absolute)
	}
	return absolute, nil
}

// toolchainVersion is a toolchain's first line of its version, and whether it's the game's. It's asked
// from the temporary directory with `GOTOOLCHAIN=local`, as the entries are built: from the repository,
// whose go.mod names a newer Go, -go's go version would switch to that one and report it.
func toolchainVersion(binary, versionFlag, want string) (string, error) {
	command := exec.Command(binary, versionFlag)
	command.Dir = os.TempDir()
	command.Env = append(benchmark.Environment(), "GOTOOLCHAIN=local")
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		return "", fmt.Errorf("%s %s: %w %s", binary, versionFlag, combinedOutputError, firstLine(string(output)))
	}
	line := firstLine(string(output))
	if !strings.Contains(line+" ", " "+want+" ") {
		return line + ", not the game's " + want, nil
	}
	return line + ", the game's", nil
}

// loadGame reads programs.json and checks it holds together, so a mistake in it is named before
// anything is built.
func loadGame(path string) (gameFile, error) {
	contents, readError := os.ReadFile(path)
	if readError != nil {
		return gameFile{}, readError
	}
	var file gameFile
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&file); decodeError != nil {
		return gameFile{}, fmt.Errorf("%s: %w", path, decodeError)
	}
	if validateError := file.validate(); validateError != nil {
		return gameFile{}, fmt.Errorf("%s: %w", path, validateError)
	}
	return file, nil
}

// selectGamePrograms is the programs -only names, or every one.
func selectGamePrograms(file gameFile, only string) ([]gameProgram, error) {
	if only == "" {
		return file.Programs, nil
	}
	selected := []gameProgram{}
	for _, name := range strings.Split(only, ",") {
		if name == "" {
			continue
		}
		index := slices.IndexFunc(file.Programs, func(benchmark gameProgram) bool { return benchmark.Name == name })
		if index >= 0 {
			selected = append(selected, file.Programs[index])
			continue
		}
		for _, absence := range append(slices.Clone(file.Absent), file.Refused...) {
			if absence.Name == name {
				return nil, fmt.Errorf("-only %s: %s has no row here: %s", name, name, absence.Why)
			}
		}
		known := []string{}
		for _, benchmark := range file.Programs {
			known = append(known, benchmark.Name)
		}
		return nil, fmt.Errorf(
			"-only %s: no program %s in go/performance/game/programs.json; there are %s",
			name,
			name,
			strings.Join(known, ", "),
		)
	}
	return selected, nil
}

// entryName is an entry's name in the game's words, its file's name without the program's and the
// language's extension: go-2 for fasta.go-2.go, go for fasta.go, rust for revcomp.rust.
func entryName(entry gameEntry) string {
	base := entry.File[strings.LastIndex(entry.File, "/")+1:]
	_, name, _ := strings.Cut(base, ".")
	if trimmed, found := strings.CutSuffix(name, "."+entry.Language); found {
		return trimmed
	}
	return name
}

// benchSource is a go/performance/ program's source, exactly one of <name>.ts and <name>.a.
func benchSource(directory, name string) (string, error) {
	sources := []string{}
	for _, extension := range []string{".ts", ".a"} {
		source := filepath.Join(directory, filepath.FromSlash(name)+extension)
		if _, statError := os.Stat(source); statError == nil {
			sources = append(sources, source)
		}
	}
	if len(sources) != 1 {
		return "", fmt.Errorf(
			"%s must be exactly one of go/performance/%s.ts and go/performance/%s.a; found %d",
			name,
			name,
			name,
			len(sources),
		)
	}
	return sources[0], nil
}

// crateLibrary is the rlib cargo built for a crate at its pinned version in the crates' directory. A
// crate's rlib is lib<name>-<hash>.rlib, and two versions of one crate are two such files, so they're
// told apart by the dependency file cargo writes beside each, <name>-<hash>.d, which lists the crate's
// sources under the registry's <package>-<version>/ directory.
func crateLibrary(directory, crate, version string) (string, error) {
	library := strings.ReplaceAll(crate, "-", "_")
	candidates, globError := filepath.Glob(filepath.Join(directory, "lib"+library+"-*.rlib"))
	if globError != nil {
		return "", globError
	}
	marker := "/" + crate + "-" + version + "/"
	found := []string{}
	for _, candidate := range candidates {
		hash := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(candidate), "lib"+library+"-"), ".rlib")
		dependencies, readError := os.ReadFile(filepath.Join(directory, library+"-"+hash+".d"))
		if readError != nil {
			continue
		}
		if strings.Contains(string(dependencies), marker) {
			found = append(found, candidate)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf(
			"%s %s: %d of the %d lib%s-*.rlib in %s are that version by the .d file beside each; want exactly one, as cargo build --release in go/performance/game/rust-deps leaves them",
			crate,
			version,
			len(found),
			len(candidates),
			library,
			directory,
		)
	}
	return found[0], nil
}

// printStopped prints a stopped build's whole output to the run's log, where the gap below the tables
// quotes one line of it: a toolchain's first line is often a progress line ("go: downloading ...") and
// the error that stopped it comes after (J-wme5jp2, regexredux go-5).
func printStopped(what string, output []byte) {
	printReport("bench: %s stopped, its whole output:\n%s\n", what, strings.TrimRight(string(output), "\n"))
}

// stopLine is the line of a build's output that says why it stopped: the first that begins with
// "error" when there is one, since rustc prints its warnings first, and otherwise the first that isn't
// a "#" heading, which go build prints above its errors, or go's "go: downloading" progress line.
func stopLine(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "error") {
			return line
		}
	}
	for _, line := range lines {
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "go: downloading ") {
			return line
		}
	}
	return ""
}

// gameOrder is the order a sample runs count runners in: rotated one place every two samples, and
// reversed on odd samples. A rotation alone keeps who runs just before whom, so a runner would always
// follow the same other (the rotation compare.go gave up, M3, J-d1emr4h); reversed, each follows the
// one it led instead, so of three or more runners each follows two different ones, and over 2n
// samples each runs in every position twice.
func gameOrder(sample, count int) []int {
	order := make([]int, count)
	if count == 0 {
		return order
	}
	rotation := (sample / 2) % count
	for position := range order {
		order[position] = (rotation + position) % count
	}
	if sample%2 == 1 {
		slices.Reverse(order)
	}
	return order
}

// outputDifference says where an output first parts from Node's, by line. A large output is kept as its
// first line and a digest (benchmark.Run keeps it so), so two large ones part at the digest's line.
func outputDifference(output, answer string) string {
	outputLines, answerLines := strings.Split(output, "\n"), strings.Split(answer, "\n")
	for index := 0; index < max(len(outputLines), len(answerLines)); index++ {
		outputLine, answerLine := "nothing", "nothing"
		if index < len(outputLines) {
			outputLine = clipped(outputLines[index])
		}
		if index < len(answerLines) {
			answerLine = clipped(answerLines[index])
		}
		if outputLine != answerLine {
			return fmt.Sprintf("line %d is %s where Node's is %s", index+1, outputLine, answerLine)
		}
	}
	return "the two differ"
}

// clipped is a line quoted, and cut to its first 100 bytes when it's longer.
func clipped(line string) string {
	if len(line) > 100 {
		return strconv.Quote(line[:100]) + "..."
	}
	return strconv.Quote(line)
}

// bestOfEach is each figure's own best over a runner's finished runs: the least wall, user and system
// time and the least peak, each possibly from a different run.
func bestOfEach(runs []measurement) measurement {
	if len(runs) == 0 {
		return measurement{failure: "not run"}
	}
	best := runs[0]
	for _, turn := range runs[1:] {
		best.elapsed = min(best.elapsed, turn.elapsed)
		best.user = min(best.user, turn.user)
		best.system = min(best.system, turn.system)
		best.peak = min(best.peak, turn.peak)
	}
	return best
}

// countEveryRunner runs every runner instructionRounds times under perf stat -e instructions:u, after
// the timed runs and in the same rotated order, and says how the counts were made, or why there are
// none. perf wraps only these runs: its own start and resident set would land in a timed run's wall
// time and peak.
func countEveryRunner(work string, floors []*gameRunner, rows []*gameRow, timeout time.Duration) string {
	perf, lookPathError := exec.LookPath("perf")
	if lookPathError != nil {
		return "none counted: perf isn't on this machine's PATH"
	}
	if _, why := countInstructions(perf, work, floors[0].command, "", nil, timeout); why != "" {
		return "none counted: perf stat -e instructions:u can't count here: " + why
	}
	for round := 0; round < instructionRounds; round++ {
		for _, row := range rows {
			ready := row.ready()
			for _, position := range gameOrder(round, len(ready)) {
				runner := ready[position]
				count, why := countInstructions(perf, work, runner.command, runner.input, runner.environment, timeout)
				if why != "" {
					runner.instructionsFailure = why
					continue
				}
				runner.instructions = append(runner.instructions, count)
			}
		}
	}
	return fmt.Sprintf(
		"instructions:u is each runner's median of %d runs under perf stat -e instructions:u, made after the timed runs, untimed",
		instructionRounds,
	)
}

// countInstructions runs a command under perf stat and reads its instructions:u, or why there are none.
func countInstructions(
	perf, work string,
	command []string,
	input string,
	settings []string,
	timeout time.Duration,
) (int64, string) {
	report, temporaryFileError := os.CreateTemp(work, "perf-")
	if temporaryFileError != nil {
		return 0, temporaryFileError.Error()
	}
	defer func() {
		if removeError := os.Remove(report.Name()); removeError != nil {
			printProgress("bench: removing %s: %v\n", report.Name(), removeError)
		}
	}()
	// perf writes the report by name, so the file is only made here, and closed before perf opens it.
	if closeError := report.Close(); closeError != nil {
		return 0, closeError.Error()
	}
	counted := append([]string{perf, "stat", "-e", "instructions:u", "-x", ",", "-o", report.Name(), "--"}, command...)
	if result := runFrom(counted, input, timeout, settings...); result.failure != "" {
		return 0, "under perf it " + result.failure
	}
	contents, readError := os.ReadFile(report.Name())
	if readError != nil {
		return 0, readError.Error()
	}
	return perfInstructions(string(contents))
}

// perfInstructions reads perf stat's comma-separated report: the count is the first field of each
// line whose event names instructions, summed, since a machine with two kinds of core reports one
// line for each. A count perf couldn't make reads as <not supported> or <not counted>.
func perfInstructions(report string) (int64, string) {
	total, counted, reasons := int64(0), false, []string{}
	for _, line := range strings.Split(report, "\n") {
		fields := strings.Split(line, ",")
		if strings.HasPrefix(line, "#") || len(fields) < 3 || !strings.Contains(fields[2], "instructions") {
			continue
		}
		count, parseError := strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
		if parseError != nil {
			reasons = append(reasons, fields[2]+" read "+strings.TrimSpace(fields[0]))
			continue
		}
		total += count
		counted = true
	}
	if counted {
		return total, ""
	}
	if len(reasons) > 0 {
		return 0, strings.Join(reasons, "; ")
	}
	return 0, "perf wrote no instructions line"
}

// instructionsText is a runner's median instructions:u, or why it has none, or nothing when none were
// counted at all, which the header says.
func instructionsText(runner *gameRunner) string {
	if len(runner.instructions) > 0 {
		sorted := slices.Clone(runner.instructions)
		slices.Sort(sorted)
		return thousands(sorted[len(sorted)/2]) + " instructions:u"
	}
	if runner.instructionsFailure != "" {
		return "no instructions:u, " + runner.instructionsFailure
	}
	return ""
}

// printGameReport writes one table per basis, each with its losses and its calls within the noise
// beside its wins, then the headline, one thread against one thread only, then every gap. out is the
// report made whole in memory, which its caller writes once.
func printGameReport(out *bytes.Buffer, file gameFile, results []gameResult) {
	for _, basis := range gameBases {
		rows := []gameResult{}
		for _, result := range results {
			if entryOn(result.benchmark, goLanguage, basis) >= 0 ||
				entryOn(result.benchmark, rustLanguage, basis) >= 0 {
				rows = append(rows, result)
			}
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(out, "the %s basis:\n\n", basis)
		fmt.Fprintf(
			out,
			"| program | Adamic | Node | Go | Rust | Adamic / Go | Adamic / Rust | Adamic / Node | basis | %s, elapsed at its n: a sanity check, never a comparison |\n",
			file.Source.GameMachine,
		)
		fmt.Fprintln(out, "|---|---|---|---|---|---|---|---|---|---|")
		for _, result := range rows {
			goIndex := entryOn(result.benchmark, goLanguage, basis)
			rustIndex := entryOn(result.benchmark, rustLanguage, basis)
			cells := []string{
				fmt.Sprintf("%s (%s)", result.benchmark.Name, gameSizeText(result.benchmark)),
				cellText(result.cells[gameAdamic]),
				cellText(result.cells[gameNode]),
				entryCellText(result, goIndex),
				entryCellText(result, rustIndex),
				entryRatio(result, goIndex),
				entryRatio(result, rustIndex),
				ratio(result.cells[gameAdamic].best, result.cells[gameNode].best),
				basisText(basis, result.benchmark, goIndex, rustIndex),
				sanityText(result.benchmark, goIndex, rustIndex),
			}
			fmt.Fprintln(out, "| "+strings.Join(cells, " | ")+" |")
		}
		losses, wins, ties := lossesWinsAndTies(rows, basis)
		fmt.Fprintf(out, "\nlosses on the %s basis, where Adamic's fastest run trails the entry's slowest:\n", basis)
		printList(out, losses)
		fmt.Fprintf(out, "wins on the %s basis, where Adamic's slowest run beats the entry's fastest:\n", basis)
		printList(out, wins)
		fmt.Fprintf(
			out,
			"within the noise on the %s basis, where the two runners' fastest-to-slowest ranges overlap:\n",
			basis,
		)
		printList(out, ties)
		fmt.Fprintln(out)
	}
	fmt.Fprintln(
		out,
		"headline, one thread against one thread only: Adamic's programs here run one thread, so an entry that runs several is never counted, whatever basis it stands on:",
	)
	printList(out, gameHeadline(results))
	fmt.Fprintln(out, "\ngaps, where a program or a runner has no timing:")
	printList(out, gameGaps(file, results))
}

// entryOn is the index of a program's entry in a language on a basis, or -1 when the game has none.
func entryOn(benchmark gameProgram, language, basis string) int {
	return slices.IndexFunc(benchmark.Entries, func(entry gameEntry) bool {
		return entry.Language == language && slices.Contains(entry.Bases, basis)
	})
}

// gameSizeText is a row's size as the runners get it, marked ours where the game's differs.
func gameSizeText(benchmark gameProgram) string {
	size := "n = " + thousands(int64(benchmark.Size))
	if benchmark.Input != nil {
		size = fmt.Sprintf("%s's output for %s", benchmark.Input.Generator, thousands(int64(benchmark.Input.Size)))
	}
	if benchmark.Ours != "" {
		size += ", ours"
	}
	return size
}

// cellText is a runner's figures, or a pointer to its gap below.
func cellText(cell gameCell) string {
	if cell.best.failure != "" {
		return "gap, below"
	}
	text := fmt.Sprintf(
		"%s, user %s, sys %s, %s",
		seconds(cell.best.elapsed),
		seconds(cell.best.user),
		seconds(cell.best.system),
		megabytes(cell.best.peak),
	)
	if cell.instructions != "" {
		text += ", " + cell.instructions
	}
	return text
}

// entryCellText is an entry's cell, named and with its threads, or why there's none on the basis.
func entryCellText(result gameResult, index int) string {
	if index < 0 {
		return "no entry on this basis"
	}
	entry := result.benchmark.Entries[index]
	return fmt.Sprintf("%s, %s: %s", entryName(entry), threadsText(entry), cellText(result.cells[gameFirstEntry+index]))
}

// entryRatio is Adamic's best wall time over an entry's.
func entryRatio(result gameResult, index int) string {
	if index < 0 {
		return ""
	}
	return ratio(result.cells[gameAdamic].best, result.cells[gameFirstEntry+index].best)
}

// threadsText is how many threads an entry runs, and the instruction set it needs, if any.
func threadsText(entry gameEntry) string {
	text := "one thread"
	if entry.Threads == severalThreads {
		text = "several threads"
	}
	if entry.InstructionSet != "" {
		text += ", needs " + entry.InstructionSet
	}
	return text
}

// basisText says the basis a row stands on and whether it's like for like: Adamic's program runs one
// thread, so a row with an entry that runs several isn't.
func basisText(basis string, benchmark gameProgram, goIndex, rustIndex int) string {
	several := []string{}
	for _, index := range []int{goIndex, rustIndex} {
		if index >= 0 && benchmark.Entries[index].Threads == severalThreads {
			several = append(several, entryName(benchmark.Entries[index]))
		}
	}
	if len(several) == 0 {
		return basis + ", like for like: one thread each"
	}
	verb := "runs"
	if len(several) > 1 {
		verb = "run"
	}
	return fmt.Sprintf(
		"%s, not like for like: %s %s several threads, Adamic one",
		basis,
		strings.Join(several, " and "),
		verb,
	)
}

// sanityText is the game's own elapsed time for the row's entries, at the game's n, labeled by the
// column; ours is never set beside it.
func sanityText(benchmark gameProgram, goIndex, rustIndex int) string {
	figures := []string{}
	for _, index := range []int{goIndex, rustIndex} {
		if index >= 0 {
			figures = append(
				figures,
				fmt.Sprintf("%s %.3f s", entryName(benchmark.Entries[index]), benchmark.Entries[index].GameElapsed),
			)
		}
	}
	if len(figures) == 0 {
		return ""
	}
	text := strings.Join(figures, ", ") + " at n = " + thousands(int64(benchmark.GameSize))
	if benchmark.Ours != "" {
		text += "; ours is " + benchmark.Ours
	}
	return text
}

// gameCall is Adamic against an entry on wall time: faster only when Adamic's slowest run beats the
// entry's fastest, slower only when Adamic's fastest trails the entry's slowest, and otherwise within the
// noise, since the two runners' fastest-to-slowest ranges overlap. It assumes nothing about how the runs
// are spread, so it needs no model of the noise to be right. Best against best alone called J-1ee69rp's
// spectralnorm a win over Go at 1.00x, 0.328 s against 0.328 s, and a raw best with no margin isn't a
// call. Both cells have finished runs; a caller skips a failure first.
func gameCall(adamic, other gameCell) string {
	switch {
	case adamic.slowest.elapsed < other.best.elapsed:
		return adamicFaster
	case adamic.best.elapsed > other.slowest.elapsed:
		return adamicSlower
	default:
		return withinTheNoise
	}
}

// lossesWinsAndTies lists, for a basis, every entry gameCall says Adamic is slower than, every one it's
// faster than, and every one within the noise, so a win is never read without the losses and the ties
// beside it.
func lossesWinsAndTies(rows []gameResult, basis string) ([]string, []string, []string) {
	losses, wins, ties := []string{}, []string{}, []string{}
	for _, result := range rows {
		for _, language := range entryLanguages {
			index := entryOn(result.benchmark, language, basis)
			if index < 0 {
				continue
			}
			adamic, other := result.cells[gameAdamic], result.cells[gameFirstEntry+index]
			if adamic.best.failure != "" || other.best.failure != "" {
				continue
			}
			entry := result.benchmark.Entries[index]
			line := fmt.Sprintf(
				"- %s: Adamic %s against %s's %s (%s), %s",
				result.benchmark.Name,
				seconds(adamic.best.elapsed),
				entryName(entry),
				seconds(other.best.elapsed),
				threadsText(entry),
				ratio(adamic.best, other.best),
			)
			switch gameCall(adamic, other) {
			case adamicSlower:
				losses = append(losses, line)
			case adamicFaster:
				wins = append(wins, line)
			default:
				ties = append(ties, line)
			}
		}
	}
	return losses, wins, ties
}

// gameHeadline counts, for each language, the entries that run one thread that gameCall says Adamic is
// faster than, slower than, and within the noise of. An entry that runs several threads is never
// counted, on any basis: Adamic's program runs one, so beating or trailing it says nothing like for like.
func gameHeadline(results []gameResult) []string {
	lines := []string{}
	for _, language := range entryLanguages {
		faster, slower, ties := []string{}, []string{}, []string{}
		for _, result := range results {
			for index, entry := range result.benchmark.Entries {
				if entry.Language != language || entry.Threads != oneThread {
					continue
				}
				adamic, other := result.cells[gameAdamic], result.cells[gameFirstEntry+index]
				if adamic.best.failure != "" || other.best.failure != "" {
					continue
				}
				named := fmt.Sprintf(
					"%s %s %s",
					result.benchmark.Name,
					entryName(entry),
					ratio(adamic.best, other.best),
				)
				switch gameCall(adamic, other) {
				case adamicFaster:
					faster = append(faster, named)
				case adamicSlower:
					slower = append(slower, named)
				default:
					ties = append(ties, named)
				}
			}
		}
		lines = append(lines, fmt.Sprintf(
			"- against %s's one-thread entries: faster on %d of %d (%s), slower on %d (%s), within the noise on %d (%s)",
			languageName(language),
			len(faster),
			len(faster)+len(slower)+len(ties),
			joinedOrNone(faster),
			len(slower),
			joinedOrNone(slower),
			len(ties),
			joinedOrNone(ties),
		))
	}
	return lines
}

// gameGaps is every program and runner without a timing, and why: the programs with no Go or Rust
// entry, the ones Adamic refuses, the bases the game has no entry on, and each runner's failure.
func gameGaps(file gameFile, results []gameResult) []string {
	gaps := []string{}
	for _, absence := range file.Absent {
		gaps = append(gaps, fmt.Sprintf("- %s: no Go or Rust entry: %s", absence.Name, absence.Why))
	}
	for _, refusal := range file.Refused {
		gaps = append(gaps, fmt.Sprintf("- %s: refused by Adamic, never timed: %s", refusal.Name, refusal.Why))
	}
	for _, basis := range []string{fastestBasis, oneThreadBasis} {
		for _, result := range results {
			for _, language := range entryLanguages {
				if entryOn(result.benchmark, language, basis) < 0 {
					gaps = append(gaps, fmt.Sprintf(
						"- %s: the game has no %s entry on the %s basis",
						result.benchmark.Name,
						languageName(language),
						basis,
					))
				}
			}
		}
	}
	for _, result := range results {
		for _, cell := range result.cells {
			if cell.best.failure != "" {
				gaps = append(gaps, fmt.Sprintf("- %s %s: %s", result.benchmark.Name, cell.name, cell.best.failure))
			}
		}
	}
	return gaps
}

func languageName(language string) string {
	if language == goLanguage {
		return "Go"
	}
	return "Rust"
}

func joinedOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
