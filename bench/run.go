// Command bench times Adamic's native binaries against Node and Bun on the same programs.
//
//	go run ./bench [-rounds 5] [-timeout 120s] [-only nbody,trees]
//	go run ./bench -compare <baseline sha> <candidate sha> -suite everyday [-samples 15] [-seed n]
//	go run ./bench -game -go <go> -rustc <rustc> -crates <dir> [-pcre <prefix>] [-go-modules <dir>] [-samples 15] [-only fasta,nbody]
//
// The second form compares two commits of Adamic on a suite of bench/suites.json, and is described
// in compare.go; the third measures Adamic against the Benchmarks Game's own Go and Rust entries, and
// is described in game.go; what follows is the first.
//
// Every program in bench/ is a fair one: the same source, as it stands, runs on all three, and all
// three must print the same answer or the row says so. Each is built natively the way a user
// builds it (adamic build: clang -O2, no sanitizers), and once more counted (adamic build --count),
// run once untimed, so every row carries the allocations and the retain and release traffic that
// explain it. The runs are interleaved, a round at a time (native, Node, Bun, native, ...), so a
// machine that slows down part way through slows all three alike, and the best of the rounds is
// reported, the run least disturbed by everything else on the machine. Beside its wall time, each
// run reports its user time, the CPU time it spent in user mode across every thread, so a parallel
// program shows what its speed cost. Peak memory is the process's maximum resident set, from the
// operating system, read on Linux through internal/benchmark's reaper (BuildReaper says why). The
// machine and its load, before and after, are printed with the numbers, because numbers without them
// aren't worth reading.
//
// A run that measured nothing is refused, and its cell says why instead of giving a number: one
// that exited nonzero or printed nothing, one at or below the wall clock's resolution, and one no
// slower than starting its runtime with nothing to do (the floor, timed each round on a program
// that only prints, at its slowest), which is what a loop the optimizer deleted looks like from
// outside the process. The clock's resolution and every runtime's floor print with the numbers.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/system-inc/adamic/internal/benchmark"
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
	suiteName := flag.String("suite", "everyday", "with -compare, the suite in bench/suites.json to compare on")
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
		"measure Adamic against the Benchmarks Game's own Go and Rust entries in bench/game (see game.go)",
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
		"with -game, the rlibs bench/game/rust-deps builds with that rustc: its target/release/deps",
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
		measureGame(gameRequest{
			goBinary:  *goBinary,
			rustc:     *rustc,
			crates:    *crates,
			pcre:      *pcre,
			goModules: *goModules,
			samples:   *samples,
			only:      *only,
			timeout:   *timeout,
			seed:      *seed,
		})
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
			baseline:  *baseline,
			candidate: candidate,
			suite:     *suiteName,
			samples:   *samples,
			plant:     *plant,
			plantMs:   *plantInMilliseconds,
			only:      *only,
			timeout:   *timeout,
			seed:      *seed,
		})
		return
	}

	directory, benchDirectoryError := benchDirectory()
	if benchDirectoryError != nil {
		fail(benchDirectoryError)
	}
	work, temporaryDirectoryError := os.MkdirTemp("", "adamic-bench-")
	if temporaryDirectoryError != nil {
		fail(temporaryDirectoryError)
	}
	defer os.RemoveAll(work)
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
	shim := "export * from " + strconv.Quote(filepath.Join(filepath.Dir(directory), "oracle", "adamic.mjs")) + ";\n"
	if writeError := os.WriteFile(
		filepath.Join(packageDirectory, "index.mjs"),
		[]byte(shim),
		0o644,
	); writeError != nil {
		fail(writeError)
	}
	runtimes := availableRuntimes(*threads, modules)

	describeMachine(runtimes)
	if commit, outputError := exec.Command("git", "rev-parse", "--short", "HEAD").Output(); outputError == nil {
		fmt.Printf("adamic: %s", commit)
	}
	fmt.Printf("load before: %s\n\n", loadAverage())

	adamic := filepath.Join(work, "adamic")
	if output, combinedOutputError := exec.Command(
		"go",
		"build",
		"-o",
		adamic,
		"./cmd/adamic",
	).CombinedOutput(); combinedOutputError != nil {
		fail(fmt.Errorf("building adamic: %v\n%s", combinedOutputError, output))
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
		fail(fmt.Errorf("adamic build %s: %v\n%s", floor.source, combinedOutputError, output))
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
				fail(fmt.Errorf("adamic %s: %v\n%s", strings.Join(build, " "), combinedOutputError, output))
			}
		}
	}

	// results[program][runtime] holds every round's measurement.
	results := make([][][]measurement, len(programs))
	for index := range results {
		results[index] = make([][]measurement, len(runtimes))
	}
	// floors[runtime] holds every round's run of the floor program, timed first in each round.
	floors := make([][]measurement, len(runtimes))
	for round := 0; round < *rounds; round++ {
		for runtimeIndex, kind := range runtimes {
			result := run(kind.command(floor), *timeout, kind.environment...)
			floors[runtimeIndex] = append(floors[runtimeIndex], result)
			fmt.Fprintf(os.Stderr, "round %d floor %s: %s\n", round+1, kind.name, short(result))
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
				fmt.Fprintf(os.Stderr, "round %d %s %s: %s\n", round+1, program.name, kind.name, short(result))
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
	fmt.Printf(
		"wall clock resolution: %s; floor, a program that only prints, fastest to slowest of %d: %s\n",
		resolution,
		*rounds,
		strings.Join(floorCells, ", "),
	)
	fmt.Printf(
		"best of %d interleaved rounds; time is wall clock, user is that run's CPU time in user mode across every thread, memory is peak resident\n\n",
		*rounds,
	)
	header := []string{"benchmark"}
	for _, kind := range runtimes {
		header = append(header, kind.name+" time", kind.name+" user", kind.name+" memory")
	}
	header = append(header, runtimes[0].name+" vs node", "same answer")
	fmt.Println("| " + strings.Join(header, " | ") + " |")
	fmt.Println("|" + strings.Repeat("---|", len(header)))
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
		fmt.Println("| " + strings.Join(row, " | ") + " |")
	}

	fmt.Println()
	fmt.Println(
		"counted native build, run once (adamic build --count; parallel programs use ADAMIC_THREADS=1): heap values and reference-count calls",
	)
	fmt.Println()
	fmt.Println("| benchmark | allocations | frees | retains | releases | peak live | in regions |")
	fmt.Println("|---|---:|---:|---:|---:|---:|---:|")
	for _, program := range programs {
		fmt.Println(counts(program, *timeout))
	}
	fmt.Printf("\nload after: %s\n", loadAverage())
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

// benchDirectory is bench/ in the repository, from wherever go run was started inside it.
func benchDirectory() (string, error) {
	output, outputError := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if outputError != nil {
		return "", fmt.Errorf("bench runs inside the adamic repository: %w", outputError)
	}
	root := strings.TrimSpace(string(output))
	if chdirError := os.Chdir(root); chdirError != nil {
		return "", chdirError
	}
	return filepath.Join(root, "bench"), nil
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
func availableRuntimes(threads, modules string) []runtimeKind {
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
		return benchmark.NodeCommand(program.source, program.adamic, filepath.Dir(filepath.Dir(program.source)))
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
	_ = process.Run()
	if timeoutContext.Err() != nil {
		return fmt.Sprintf("| %s | did not finish in %s | | | | | |", program.name, timeout)
	}
	match := countsLine.FindStringSubmatch(stderr.String())
	if match == nil {
		return fmt.Sprintf("| %s | no counts written | | | | | |", program.name)
	}
	cells := []string{program.name}
	for _, number := range match[1:] {
		value, _ := strconv.ParseInt(number, 10, 64)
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
	fmt.Printf("date: %s\n", time.Now().UTC().Format(time.RFC3339))
	if hostname, hostnameError := os.Hostname(); hostnameError == nil {
		fmt.Printf("host: %s\n", hostname)
	}
	fmt.Printf("machine: %s/%s, %d logical CPUs, %s\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), cpuModel())
	if uname, outputError := exec.Command("uname", "-srm").Output(); outputError == nil {
		fmt.Printf("kernel: %s", uname)
	}
	for _, version := range [][]string{{"clang", "--version"}, {"node", "--version"}, {"bun", "--version"}} {
		if output, outputError := exec.Command(version[0], version[1:]...).Output(); outputError == nil {
			fmt.Printf("%s: %s\n", version[0], firstLine(string(output)))
		}
	}
	names := []string{}
	for _, kind := range runtimes {
		names = append(names, kind.name)
	}
	fmt.Printf("runtimes: %s\n", strings.Join(names, ", "))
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

func fail(sourceError error) {
	fmt.Fprintln(os.Stderr, "bench:", sourceError)
	os.Exit(1)
}
