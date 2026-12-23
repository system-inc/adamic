// Command bench times Adamic's native binaries against Node and Bun on the same programs.
//
//	go run ./go/performance [-rounds 5] [-timeout 120s] [-only nbody,trees]
//	go run ./go/performance -compare <baseline sha> <candidate sha> -suite everyday [-samples 15] [-seed n]
//	go run ./go/performance -game -go <go> -rustc <rustc> -crates <dir> [-pcre <prefix>] [-go-modules <dir>] \
//		[-samples 15] [-only fasta,nbody]
//
// The second form compares two commits of Adamic on a suite of go/performance/suites.json, and is described
// in compare.go; the third measures Adamic against the Benchmarks Game's own Go and Rust entries, and
// is described in game.go; what follows is the first.
//
// Every program in go/performance/ is a fair one: the same source, as it stands, runs on all three, and all
// three must print the same answer or the row says so. Each is built natively the way a user
// builds it (adamic build: clang -O2, no sanitizers), and once more counted (adamic build --count),
// run once untimed, so every row carries the allocations and the retain and release traffic that
// explain it. The runs are interleaved, a round at a time (native, Node, Bun, native, ...), so a
// machine that slows down part way through slows all three alike, and the best of the rounds is
// reported, the run least disturbed by everything else on the machine. Beside its wall time, each
// run reports its user time, the CPU time it spent in user mode across every thread, so a parallel
// program shows what its speed cost. Peak memory is the process's maximum resident set, from the
// operating system, read on Linux through go/internal/benchmark's reaper (BuildReaper says why). The
// machine and its load, before and after, are printed with the numbers, because numbers without them
// aren't worth reading.
//
// A run that measured nothing is refused, and its cell says why instead of giving a number: one
// that exited nonzero or printed nothing, one at or below the wall clock's resolution, and one no
// slower than starting its runtime with nothing to do (the floor: a program that only prints, timed
// at least floorRuns times across the rounds, at its slowest), which is what a loop the optimizer
// deleted looks like from outside the process. The clock's resolution and every runtime's floor print with the numbers.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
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

	"github.com/system-inc/adamic/go/internal/benchmark"
)

// A runtime is one way to run a program.
type runtimeKind struct {
	name        string
	environment []string
	command     func(program program) []string
}

// A program is one benchmark: its source, and the native binaries built from it.
type program struct {
	name    string
	source  string
	native  string
	counted string
	adamic  bool
}

// A measurement is one run's wall time, user and system time and peak resident memory, or why there
// isn't one, as benchmark.Run measures it.
type measurement struct {
	elapsed time.Duration
	user    time.Duration // CPU time in user mode, summed over every thread
	system  time.Duration // CPU time in the kernel on its behalf, summed over every thread
	peak    int64         // bytes
	stdout  string
	failure string
}

// reaper is benchmark.BuildReaper's binary, which run starts every program through, or empty when
// there is none and run starts the program itself.
var reaper string

// floorRuns is the fewest times the default mode times each runtime's floor. A program that does no
// work times as its runtime starting does, so the best of its n runs beats the slowest of m floor runs
// by chance alone, n!m!/(n+m)! of the time: 1 in 252 at five of each, which gave such a program a
// number that often, and 1 in 15,504 at five against fifteen. A floor run takes milliseconds, so the
// floor is timed more often than the programs are. The programs' own runs count too: at one of them
// it's still 1 in 16, at two 1 in 136 and at three 1 in 816, so so few rounds or samples are a smoke
// test.
const floorRuns = 15

// floorsPerRound spreads at least floorRuns floor runs over the rounds, so the floor meets the same
// load the programs do.
func floorsPerRound(rounds int) int {
	return (floorRuns + rounds - 1) / rounds
}

var countsLine = regexp.MustCompile(
	`adamic: counts: allocations (\d+) frees (\d+) retains (\d+) releases (\d+) peak (\d+) regions (\d+)`,
)

func main() {
	rounds := flag.Int("rounds", 5, "how many interleaved rounds; the best of them is reported")
	timeout := flag.Duration(
		"timeout",
		120*time.Second,
		"how long one run may take before it's reported as not finishing",
	)
	only := flag.String("only", "", "comma-separated benchmark names to run (default: all)")
	threads := flag.String(
		"threads",
		"",
		"comma-separated native thread counts, interleaved within each round (default: pool default)",
	)
	baseline := flag.String(
		"compare",
		"",
		"compare two commits: -compare <baseline sha> <candidate sha> (see compare.go)",
	)
	suiteName := flag.String(
		"suite",
		"everyday",
		"with -compare, the suite in go/performance/suites.json to compare on",
	)
	samples := flag.Int(
		"samples",
		15,
		"with -compare, how many interleaved samples, at least 6; with -game, how many interleaved runs each runner's best is taken from",
	)
	plant := flag.String(
		"plant",
		"",
		"with -compare, \"candidate\" appends a fixed busy loop of -plant-ms to every candidate program, to prove the comparison can fail",
	)
	plantInMilliseconds := flag.Int("plant-ms", 25, "with -plant candidate, the plant's milliseconds of busy CPU")
	seed := flag.Uint64(
		"seed",
		0,
		"with -compare or -game, the seed that draws every run's ADAMIC_BENCH_PAD length (default: the time)",
	)
	game := flag.Bool(
		"game",
		false,
		"measure Adamic against the Benchmarks Game's own Go and Rust entries in go/performance/game (see game.go)",
	)
	goBinary := flag.String(
		"go",
		"",
		"with -game, the go binary that builds the Go entries: the game's Go 1.23.1, never guessed",
	)
	rustc := flag.String(
		"rustc",
		"",
		"with -game, the rustc that builds the Rust entries: the game's 1.84.1, never guessed",
	)
	crates := flag.String(
		"crates",
		"",
		"with -game, the rlibs go/performance/game/rust-deps builds with that rustc: its target/release/deps",
	)
	pcre := flag.String(
		"pcre",
		"",
		"with -game, the prefix libpcre and libpcre2 are unpacked under with dpkg -x, for the regexredux entries (default: the system's)",
	)
	goModules := flag.String(
		"go-modules",
		"",
		"with -game, a module cache holding every module the Go entries import, read offline (default: -go's own cache and proxy)",
	)
	flag.Parse()

	if *game {
		if *baseline != "" {
			fail(errors.New("-game and -compare are two different measurements; give one"))
		}
		if flag.NArg() > 0 {
			fail(fmt.Errorf("-game takes no arguments, and these are left over: %s", strings.Join(flag.Args(), " ")))
		}
		if !flagGiven("seed") {
			*seed = uint64(time.Now().UnixNano())
		}
		if measureGameError := measureGame(gameRequest{
			goBinary:  *goBinary,
			rustc:     *rustc,
			crates:    *crates,
			pcre:      *pcre,
			goModules: *goModules,
			samples:   *samples,
			only:      *only,
			timeout:   *timeout,
			seed:      *seed,
		}); measureGameError != nil {
			fail(measureGameError)
		}
		return
	}

	if *baseline != "" {
		// The candidate is the argument after the baseline, and flag stops at it, so the flags after it
		// are parsed again from there.
		if flag.NArg() == 0 {
			fail(errors.New("-compare takes two commits: -compare <baseline sha> <candidate sha>"))
		}
		candidate := flag.Arg(0)
		if parseError := flag.CommandLine.Parse(flag.Args()[1:]); parseError != nil {
			fail(parseError)
		}
		if flag.NArg() > 0 {
			fail(fmt.Errorf("-compare takes two commits, and these are left over: %s", strings.Join(flag.Args(), " ")))
		}
		if !flagGiven("seed") {
			*seed = uint64(time.Now().UnixNano())
		}
		compareCommits(compareRequest{
			baseline:            *baseline,
			candidate:           candidate,
			suite:               *suiteName,
			samples:             *samples,
			plant:               *plant,
			plantInMilliseconds: *plantInMilliseconds,
			only:                *only,
			timeout:             *timeout,
			seed:                *seed,
		})
		return
	}

	root, directory, benchDirectoryError := benchDirectory()
	if benchDirectoryError != nil {
		fail(benchDirectoryError)
	}
	work, temporaryDirectoryError := os.MkdirTemp("", "adamic-bench-")
	if temporaryDirectoryError != nil {
		fail(temporaryDirectoryError)
	}
	defer removeWork(work)
	var buildReaperError error
	if reaper, buildReaperError = benchmark.BuildReaper(work); buildReaperError != nil {
		fail(buildReaperError)
	}

	programs, findProgramsError := findPrograms(directory, *only)
	if findProgramsError != nil {
		fail(findProgramsError)
	}
	// Bun uses ordinary package resolution; its shim is outside the repository and never changes source.
	modules := filepath.Join(work, "node_modules")
	packageDirectory := filepath.Join(modules, "adamic")
	if createDirectoryError := os.MkdirAll(packageDirectory, 0o755); createDirectoryError != nil {
		fail(createDirectoryError)
	}
	if writeError := os.WriteFile(
		filepath.Join(packageDirectory, "package.json"),
		[]byte(`{"type":"module","exports":"./index.mjs"}`),
		0o644,
	); writeError != nil {
		fail(writeError)
	}
	shim := "export * from " + strconv.Quote(adamicModule(root)) + ";\n"
	if writeError := os.WriteFile(
		filepath.Join(packageDirectory, "index.mjs"),
		[]byte(shim),
		0o644,
	); writeError != nil {
		fail(writeError)
	}
	runtimes := availableRuntimes(*threads, modules, root)

	describeMachine(runtimes)
	if commit, outputError := exec.Command("git", "rev-parse", "--short", "HEAD").Output(); outputError == nil {
		printReport("adamic: %s", commit)
	}
	printReport("load before: %s\n\n", loadAverage())

	adamic := filepath.Join(work, "adamic")
	if output, combinedOutputError := exec.Command(
		"go",
		"build",
		"-o",
		adamic,
		"./go/command/adamic",
	).CombinedOutput(); combinedOutputError != nil {
		fail(fmt.Errorf("building adamic: %w\n%s", combinedOutputError, output))
	}
	floorSource := filepath.Join(work, "floor.ts")
	if writeError := os.WriteFile(floorSource, []byte("console.log(\"0\");\n"), 0o644); writeError != nil {
		fail(writeError)
	}
	floor := program{name: "floor", source: floorSource, native: filepath.Join(work, "floor")}
	if output, combinedOutputError := exec.Command(
		adamic,
		"build",
		floor.source,
		"-o",
		floor.native,
	).CombinedOutput(); combinedOutputError != nil {
		fail(fmt.Errorf("adamic build %s: %w\n%s", floor.source, combinedOutputError, output))
	}
	for index := range programs {
		program := &programs[index]
		program.native = filepath.Join(work, program.name)
		program.counted = filepath.Join(work, program.name+".counted")
		for _, build := range [][]string{
			{"build", program.source, "-o", program.native},
			{"build", program.source, "-o", program.counted, "--count"},
		} {
			if output, combinedOutputError := exec.Command(
				adamic,
				build...,
			).CombinedOutput(); combinedOutputError != nil {
				fail(fmt.Errorf("adamic %s: %w\n%s", strings.Join(build, " "), combinedOutputError, output))
			}
		}
	}

	// results[program][runtime] holds every round's measurement.
	results := make([][][]measurement, len(programs))
	for index := range results {
		results[index] = make([][]measurement, len(runtimes))
	}
	// floors[runtime] holds every run of the floor program, timed first in each round.
	floors := make([][]measurement, len(runtimes))
	for round := 0; round < *rounds; round++ {
		for range floorsPerRound(*rounds) {
			for runtimeIndex, kind := range runtimes {
				result := run(kind.command(floor), *timeout, kind.environment...)
				floors[runtimeIndex] = append(floors[runtimeIndex], result)
				printProgress("round %d floor %s: %s\n", round+1, kind.name, short(result))
			}
		}
		for programIndex, program := range programs {
			for runtimeIndex, kind := range runtimes {
				previous := results[programIndex][runtimeIndex]
				// A runtime that didn't finish once won't in later rounds either; don't spend them.
				if len(previous) > 0 && previous[0].failure != "" {
					continue
				}
				result := run(kind.command(program), *timeout, kind.environment...)
				results[programIndex][runtimeIndex] = append(previous, result)
				printProgress("round %d %s %s: %s\n", round+1, program.name, kind.name, short(result))
			}
		}
	}

	resolution := clockResolution()
	floorSlowest := make([]measurement, len(runtimes))
	floorCells := []string{}
	for runtimeIndex, kind := range runtimes {
		floorSlowest[runtimeIndex] = slowestOf(floors[runtimeIndex])
		if floorSlowest[runtimeIndex].failure != "" {
			fail(fmt.Errorf(
				"%s's floor, a program that only prints, did not run, so no row of its can be judged: %s",
				kind.name,
				floorSlowest[runtimeIndex].failure,
			))
		}
		floorCells = append(floorCells, fmt.Sprintf(
			"%s %s to %s",
			kind.name,
			seconds(bestOf(floors[runtimeIndex]).elapsed),
			seconds(floorSlowest[runtimeIndex].elapsed),
		))
	}
	printReport(
		"wall clock resolution: %s; floor, a program that only prints, fastest to slowest of %d: %s\n",
		resolution,
		len(floors[0]),
		strings.Join(floorCells, ", "),
	)
	printReport(
		"best of %d interleaved rounds; time is wall clock, user is that run's CPU time in user mode across every thread, memory is peak resident\n\n",
		*rounds,
	)
	header := []string{"benchmark"}
	for _, kind := range runtimes {
		header = append(header, kind.name+" time", kind.name+" user", kind.name+" memory")
	}
	header = append(header, runtimes[0].name+" vs node", "same answer")
	printReport("| %s |\n", strings.Join(header, " | "))
	printReport("|%s\n", strings.Repeat("---|", len(header)))
	for programIndex, program := range programs {
		row := []string{program.name}
		best := make([]measurement, len(runtimes))
		for runtimeIndex := range runtimes {
			best[runtimeIndex] = judge(
				bestOf(results[programIndex][runtimeIndex]),
				floorSlowest[runtimeIndex],
				resolution,
			)
			if best[runtimeIndex].failure != "" {
				row = append(row, best[runtimeIndex].failure, "", "")
				continue
			}
			row = append(
				row,
				seconds(best[runtimeIndex].elapsed),
				seconds(best[runtimeIndex].user),
				megabytes(best[runtimeIndex].peak),
			)
		}
		nodeIndex := 0
		for index, kind := range runtimes {
			if kind.name == "node" {
				nodeIndex = index
			}
		}
		row = append(row, ratio(best[0], best[nodeIndex]), sameAnswer(best))
		printReport("| %s |\n", strings.Join(row, " | "))
	}

	printReport("\n")
	printReport(
		"counted native build, run once (adamic build --count; parallel programs use ADAMIC_THREADS=1): heap values and reference-count calls\n",
	)
	printReport("\n")
	printReport("| benchmark | allocations | frees | retains | releases | peak live | in regions |\n")
	printReport("|---|---:|---:|---:|---:|---:|---:|\n")
	for _, program := range programs {
		printReport("%s\n", counts(program, *timeout))
	}
	printReport("\nload after: %s\n", loadAverage())
}

// flagGiven is whether a flag was set on the command line, in any parse so far. The seed is the time
// unless -seed names one, and 0 is a seed like any other, so whether it was given can't be read from
// its value.
func flagGiven(name string) bool {
	given := false
	flag.Visit(func(set *flag.Flag) {
		if set.Name == name {
			given = true
		}
	})
	return given
}

// benchDirectory moves to the repository's root, from wherever go run was started inside it, and
// returns that root and go/performance/ in it. Every path bench builds starts at one of the two, and
// neither is derived from the other: go/performance's parent is go/, not the root (#bbx919d). Taken for
// the root, -game can't build adamic, -compare finds no cohere, and Node's side of a .a program runs
// through a script that isn't there.
func benchDirectory() (string, string, error) {
	root, rootError := os.Getwd()
	if rootError != nil {
		return "", "", rootError
	}
	// go.work sits at the repository's root and nowhere else in it, so the nearest one above is the root's.
	for {
		_, statError := os.Stat(filepath.Join(root, "go.work"))
		if statError == nil {
			break
		}
		if !errors.Is(statError, fs.ErrNotExist) || filepath.Dir(root) == root {
			return "", "", fmt.Errorf("bench runs inside the adamic repository, under its go.work: %w", statError)
		}
		root = filepath.Dir(root)
	}
	if chdirError := os.Chdir(root); chdirError != nil {
		return "", "", chdirError
	}
	return root, filepath.Join(root, "go", "performance"), nil
}

// adamicModule is the 'adamic' module as Node and Bun load it, which the oracle's runner holds.
func adamicModule(root string) string {
	return filepath.Join(root, "go", "tests", "oracle", "node", "adamic.mjs")
}

func findPrograms(directory string, only string) ([]program, error) {
	sources, globError := filepath.Glob(filepath.Join(directory, "*.ts"))
	if globError != nil {
		return nil, globError
	}
	adamicSources, globError := filepath.Glob(filepath.Join(directory, "*.a"))
	if globError != nil {
		return nil, globError
	}
	sources = append(sources, adamicSources...)
	slices.Sort(sources)
	wanted := map[string]bool{}
	for _, name := range strings.Split(only, ",") {
		if name != "" {
			wanted[name] = true
		}
	}
	programs := []program{}
	seen := map[string]bool{}
	for _, source := range sources {
		name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
		if len(wanted) == 0 || wanted[name] {
			if seen[name] {
				return nil, fmt.Errorf("duplicate benchmark name %q across source extensions", name)
			}
			seen[name] = true
			contents, readError := os.ReadFile(source)
			if readError != nil {
				return nil, readError
			}
			programs = append(
				programs,
				program{name: name, source: source, adamic: benchmark.ImportsAdamic(string(contents))},
			)
		}
	}
	if len(programs) == 0 {
		return nil, errors.New("no benchmarks to run")
	}
	return programs, nil
}

// availableRuntimes is native and Node always, and Bun when it's installed.
func availableRuntimes(threads, modules string, root string) []runtimeKind {
	runtimes := []runtimeKind{}
	if threads == "" {
		runtimes = append(
			runtimes,
			runtimeKind{name: "native", command: func(program program) []string { return []string{program.native} }},
		)
	} else {
		seen := map[int]bool{}
		for _, setting := range strings.Split(threads, ",") {
			count, parseError := strconv.Atoi(setting)
			if parseError != nil || count < 1 || count > 4096 || seen[count] {
				fail(fmt.Errorf("-threads requires distinct integers from 1 to 4096: %q", threads))
			}
			seen[count] = true
			runtimes = append(runtimes, runtimeKind{
				name:        "native/" + setting,
				environment: []string{"ADAMIC_THREADS=" + setting},
				command:     func(program program) []string { return []string{program.native} },
			})
		}
	}
	runtimes = append(runtimes, runtimeKind{name: "node", command: func(program program) []string {
		return benchmark.NodeCommand(program.source, program.adamic, root)
	}})
	if _, lookPathError := exec.LookPath("bun"); lookPathError == nil {
		runtimes = append(runtimes, runtimeKind{
			name:        "bun",
			environment: []string{"NODE_PATH=" + modules},
			command: func(program program) []string {
				return []string{"bun", program.source}
			},
		})
	}
	return runtimes
}

// run runs a command to the end, and measures it.
func run(command []string, timeout time.Duration, settings ...string) measurement {
	return runFrom(command, "", timeout, settings...)
}

// runFrom is run with a file on standard input, as the Benchmarks Game hands a program its input
// (`< input.txt`), or with none when input is empty. It measures through benchmark.Run, with the reaper
// when there is one, and this process's environment as benchmark.Environment keeps it, with settings
// over it.
func runFrom(command []string, input string, timeout time.Duration, settings ...string) measurement {
	result := benchmark.Run(reaper, command, input, timeout, append(benchmark.Environment(), settings...))
	return measurement{
		elapsed: result.Elapsed,
		user:    result.User,
		system:  result.System,
		peak:    result.Peak,
		stdout:  result.Stdout,
		failure: result.Failure,
	}
}

// bestOf is the fastest finished run, or the failure when none finished.
func bestOf(runs []measurement) measurement {
	finished := []measurement{}
	for _, run := range runs {
		if run.failure == "" {
			finished = append(finished, run)
		}
	}
	if len(finished) == 0 {
		if len(runs) == 0 {
			return measurement{failure: "not run"}
		}
		return runs[0]
	}
	return slices.MinFunc(finished, func(left, right measurement) int { return int(left.elapsed - right.elapsed) })
}

// judge refuses a best run that measured nothing, so it reads as its reason, never as a number:
// one at or below the wall clock's resolution, and one no slower than its runtime's slowest floor
// run, which can't be told from that runtime starting. Perry's report of 0.0 ms in every cell is
// the shape refused.
func judge(best measurement, floor measurement, resolution time.Duration) measurement {
	if best.failure != "" {
		return best
	}
	if best.elapsed <= resolution {
		return measurement{failure: fmt.Sprintf(
			"measured nothing: %s is at or below the clock's resolution, %s",
			best.elapsed,
			resolution,
		)}
	}
	if best.elapsed <= floor.elapsed {
		return measurement{failure: fmt.Sprintf(
			"measured nothing: %s is within its floor, the runtime starting, which ran up to %s",
			seconds(best.elapsed),
			seconds(floor.elapsed),
		)}
	}
	return best
}

// slowestOf is the slowest finished run, or the failure when none finished.
func slowestOf(runs []measurement) measurement {
	finished := []measurement{}
	for _, run := range runs {
		if run.failure == "" {
			finished = append(finished, run)
		}
	}
	if len(finished) == 0 {
		return bestOf(runs)
	}
	return slices.MaxFunc(finished, func(left, right measurement) int { return int(left.elapsed - right.elapsed) })
}

// clockResolution is the smallest step the wall clock is seen to take: the least positive
// difference between successive readings.
func clockResolution() time.Duration {
	smallest := time.Duration(1<<63 - 1)
	for range 1000 {
		start := time.Now()
		for {
			if step := time.Since(start); step > 0 {
				smallest = min(smallest, step)
				break
			}
		}
	}
	return smallest
}

// counts runs the counted build once and reads the line it writes last.
func counts(program program, timeout time.Duration) string {
	timeoutContext, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	process := exec.CommandContext(timeoutContext, program.counted)
	process.Env = benchmark.Environment()
	if program.adamic {
		process.Env = append(process.Env, "ADAMIC_THREADS=1")
	}
	var stderr bytes.Buffer
	process.Stderr = &stderr
	process.Stdout = nil
	runError := process.Run()
	if timeoutContext.Err() != nil {
		return fmt.Sprintf("| %s | did not finish in %s | | | | | |", program.name, timeout)
	}
	// The counts line is the cell whenever the run wrote one, whatever its exit; where it wrote none, the
	// run's own error, when it had one, says why.
	match := countsLine.FindStringSubmatch(stderr.String())
	if match == nil && runError != nil {
		return fmt.Sprintf("| %s | no counts written: %v | | | | | |", program.name, runError)
	}
	if match == nil {
		return fmt.Sprintf("| %s | no counts written | | | | | |", program.name)
	}
	cells := []string{program.name}
	for _, number := range match[1:] {
		// countsLine matched only digits, so the one failure left is a count past int64, and then the
		// digits as the runtime wrote them are the cell.
		value, parseError := strconv.ParseInt(number, 10, 64)
		if parseError != nil {
			cells = append(cells, number)
			continue
		}
		cells = append(cells, thousands(value))
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

func sameAnswer(best []measurement) string {
	answer := ""
	for _, result := range best {
		if result.failure != "" {
			continue
		}
		if answer == "" {
			answer = result.stdout
		} else if result.stdout != answer {
			return "DIFFERS"
		}
	}
	return "yes"
}

// ratio says how native compares with Node: below 1 is native faster.
func ratio(native measurement, node measurement) string {
	if native.failure != "" || node.failure != "" {
		return "n/a"
	}
	return fmt.Sprintf("%.2fx", native.elapsed.Seconds()/node.elapsed.Seconds())
}

func describeMachine(runtimes []runtimeKind) {
	printReport("date: %s\n", time.Now().UTC().Format(time.RFC3339))
	if hostname, hostnameError := os.Hostname(); hostnameError == nil {
		printReport("host: %s\n", hostname)
	}
	printReport("machine: %s/%s, %d logical CPUs, %s\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), cpuModel())
	if uname, outputError := exec.Command("uname", "-srm").Output(); outputError == nil {
		printReport("kernel: %s", uname)
	}
	for _, version := range [][]string{{"clang", "--version"}, {"node", "--version"}, {"bun", "--version"}} {
		if output, outputError := exec.Command(version[0], version[1:]...).Output(); outputError == nil {
			printReport("%s: %s\n", version[0], firstLine(string(output)))
		}
	}
	names := []string{}
	for _, kind := range runtimes {
		names = append(names, kind.name)
	}
	printReport("runtimes: %s\n", strings.Join(names, ", "))
}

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

func loadAverage() string {
	if contents, readError := os.ReadFile("/proc/loadavg"); readError == nil {
		fields := strings.Fields(string(contents))
		if len(fields) >= 3 {
			return strings.Join(fields[:3], " ") + " (1, 5, 15 minutes)"
		}
	}
	if output, outputError := exec.Command("sysctl", "-n", "vm.loadavg").Output(); outputError == nil {
		return strings.Trim(strings.TrimSpace(string(output)), "{} ") + " (1, 5, 15 minutes)"
	}
	return "unknown"
}

func seconds(elapsed time.Duration) string {
	return fmt.Sprintf("%.3f s", elapsed.Seconds())
}

func megabytes(bytes int64) string {
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
}

func thousands(value int64) string {
	text := strconv.FormatInt(value, 10)
	for index := len(text) - 3; index > 0; index -= 3 {
		text = text[:index] + "," + text[index:]
	}
	return text
}

func short(result measurement) string {
	if result.failure != "" {
		return result.failure
	}
	return seconds(result.elapsed) + ", user " + seconds(result.user) + ", " + megabytes(result.peak)
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

// printReport writes to standard output, where the report goes, and fails bench when the write doesn't
// land: a report that never reached its reader is a measurement nobody can read.
func printReport(format string, arguments ...any) {
	if _, printError := fmt.Printf(format, arguments...); printError != nil {
		fail(fmt.Errorf("writing the report: %w", printError))
	}
}

// printProgress writes to standard error, where a run says what it's doing, and fails bench when the
// write doesn't land: a run that can't say where it is can't say where it stalled either.
func printProgress(format string, arguments ...any) {
	if _, printError := fmt.Fprintf(os.Stderr, format, arguments...); printError != nil {
		fail(fmt.Errorf("writing progress: %w", printError))
	}
}

// removeWork removes a measurement's work directory once it's done, and says so when it can't: by then
// every number is printed, so what's left is only disk to reclaim by hand.
func removeWork(work string) {
	if removeError := os.RemoveAll(work); removeError != nil {
		printProgress("bench: removing %s: %v; remove it by hand\n", work, removeError)
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says bench failed.
	fmt.Fprintln(os.Stderr, "bench:", sourceError)
	os.Exit(1)
}
