// Command adamic-test262 runs a slice of test262 through stage 0 and through Node, and counts how
// they compare.
//
//	adamic-test262 -test262 /path/to/test262 built-ins/String/prototype/padStart
//	adamic-test262 -adapt -json -test262 /path/to/test262 built-ins/String built-ins/Math
//
// The test262 checkout is not part of this repo: clone it at a pinned commit into a scratch
// directory and pass it. A test is skipped, with a reason, when it needs a feature Adamic refuses
// or has not built, when it is a negative parse or early error, or when it loads a harness file
// the prelude cannot stand in for. Anything else is attempted: one program, the adapted harness
// plus the test, lowered by an isolated persistent compiler worker, linked with clang and run
// natively and with Node. An explicit -root or -compiler-subprocess uses `adamic c`. pass
// means both succeeded and their output matches. fail means they disagree, or native failed where
// Node passed. refused means stage 0 or the checker said no, the reason normalized the way a meter
// groups them (go/command/adamic_meter is not on main; see reason.go). crashed means a signal, a
// sanitizer, a timeout, or the compiler itself failing. The crash record names the test file.
//
// --adapt rewrites test262's spelling in memory only, and counts each rewrite: var to let where
// the meaning does not change, a callback parameter typed the way the call would type it, == and
// != where both sides already have the same type, and throw new Test262Error to throw new Error
// when nothing observes the constructor. The checkout is not modified.
//
// -jobs defaults to `GOMAXPROCS`. Reports and progress lines retain serial order. The runtime is
// cached per source/toolchain/flag set, with the address and undefined-behavior sanitizers.
// Successful C generation, Node and native observations are cached under the user cache directory,
// with exact program,
// toolchain, adaptation and command identities. ADAMIC_GATE_UNCACHED=1 bypasses all result caches.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(arguments []string) (exit int) {
	flags := flag.NewFlagSet("adamic-test262", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	test262 := flags.String("test262", "", "test262 checkout (a clone at a pinned commit, not part of this repo)")
	root := flags.String("root", ".", "Adamic checkout whose go/command/adamic and runtime are under test")
	work := flags.String("work", "", "scratch directory (default: a directory under the system temp)")
	profilePath := flags.String(
		"profile",
		"",
		"write phase durations, cache hits and worker timeline to this JSON file",
	)
	asJson := flags.Bool("json", false, "write the report as JSON on stdout; the table goes to stderr")
	classifyOnly := flags.Bool("classify-only", false, "classify every test and do not compile or run")
	adapt := flags.Bool(
		"adapt",
		false,
		"rewrite test262 style in memory (var to let, callback params, strict equality, Test262Error) and count each rewrite",
	)
	subprocess := flags.Bool(
		"compiler-subprocess",
		false,
		"start adamic c for each test (reference path; also used with an explicit -root)",
	)
	jobs := flags.Int("jobs", runtime.GOMAXPROCS(0), "number of concurrent tests")
	limit := flags.Int("limit", 0, "run at most this many attempted tests per filter (0 is all)")
	flags.Usage = func() {
		// Ignored: stderr is the last place left to report on, and the exit code says the arguments were wrong
		// either way.
		fmt.Fprint(
			os.Stderr,
			"usage: adamic-test262 [flags] <filter>...\n\n"+
				"  filter is a directory under test262's test/, like built-ins/String/prototype/padStart\n\n",
		)
		flags.PrintDefaults()
	}
	if parseError := flags.Parse(arguments); parseError != nil {
		return 2
	}
	if *jobs < 1 {
		return reportFailure(errors.New("jobs must be positive"), 2)
	}
	if *test262 == "" || flags.NArg() == 0 {
		flags.Usage()
		return 2
	}
	workDirectory := *work
	if workDirectory == "" {
		var temporaryDirectoryError error
		workDirectory, temporaryDirectoryError = os.MkdirTemp("", "adamic-test262-")
		if temporaryDirectoryError != nil {
			return reportFailure(temporaryDirectoryError, 1)
		}
	}
	var profile *runProfile
	if *profilePath != "" {
		profile = newRunProfile()
		defer func() {
			if writeError := profile.write(*profilePath); writeError != nil {
				exit = reportFailure(writeError, 1)
			}
		}()
	}
	inProcess := !*subprocess
	flags.Visit(func(flag *flag.Flag) {
		if flag.Name == "root" {
			inProcess = false
		}
	})
	var prepared *engine
	var prepareModeError error
	if !*classifyOnly {
		prepared, prepareModeError = prepareMode(
			*root,
			*test262,
			workDirectory,
			goBuildAdamic(*root),
			profile,
			inProcess,
		)
		if prepareModeError != nil {
			return reportFailure(prepareModeError, 1)
		}
	} else {
		prepared = &engine{test262: *test262, log: os.Stderr, adapt: *adapt}
	}
	prepared.adapt = *adapt
	prepared.jobs = *jobs
	prepared.inProcess = inProcess
	document := reportDocument{Test262: *test262, Commit: test262Commit(*test262), Adapt: *adapt}
	for _, filter := range flags.Args() {
		report, runFilterError := prepared.runFilter(filter, *limit, *classifyOnly)
		if runFilterError != nil {
			return reportFailure(runFilterError, 1)
		}
		document.Filters = append(document.Filters, report)
	}
	if *asJson {
		if printError := printTables(os.Stderr, document); printError != nil {
			return reportFailure(printError, 1)
		}
		if writeJsonError := writeJson(os.Stdout, document); writeJsonError != nil {
			return reportFailure(writeJsonError, 1)
		}
		return 0
	}
	if printError := printTables(os.Stdout, document); printError != nil {
		return reportFailure(printError, 1)
	}
	return 0
}

// reportFailure writes problem to stderr for the person who ran the command, and returns exit, the code that tells a
// script the run failed.
func reportFailure(problem error, exit int) int {
	// Ignored: stderr is the last place left to report on, and the exit code says the run failed either way.
	fmt.Fprintln(os.Stderr, problem)
	return exit
}

// printTables writes document's tables to writer in one write, built whole first so a failed write is one error.
func printTables(writer io.Writer, document reportDocument) error {
	var tables strings.Builder
	if document.Commit != "" {
		fmt.Fprintf(&tables, "test262 %s\n", document.Commit)
	}
	if document.Adapt {
		fmt.Fprintf(&tables, "adapt on\n")
	} else {
		fmt.Fprintf(&tables, "adapt off\n")
	}
	fmt.Fprintln(&tables)
	for _, filter := range document.Filters {
		fmt.Fprintf(&tables, "%s\n", filter.Path)
		if filter.Unrun > 0 {
			fmt.Fprintf(&tables, "pass %d   fail %d   refused %d   crashed %d   skipped %d   not run %d   total %d\n\n",
				filter.Pass, filter.Fail, filter.Refused, filter.Crashed, filter.Skipped, filter.Unrun, filter.Total)
		} else {
			fmt.Fprintf(&tables, "pass %d   fail %d   refused %d   crashed %d   skipped %d   total %d\n\n",
				filter.Pass, filter.Fail, filter.Refused, filter.Crashed, filter.Skipped, filter.Total)
		}
		width := len("directory")
		for _, directory := range filter.Directories {
			if len(directory.Path) > width {
				width = len(directory.Path)
			}
		}
		fmt.Fprintf(
			&tables,
			"%-*s  %6s  %6s  %8s  %8s  %8s\n",
			width,
			"directory",
			"pass",
			"fail",
			"refused",
			"crashed",
			"skipped",
		)
		for _, directory := range filter.Directories {
			fmt.Fprintf(
				&tables,
				"%-*s  %6d  %6d  %8d  %8d  %8d\n",
				width,
				directory.Path,
				directory.Pass,
				directory.Fail,
				directory.Refused,
				directory.Crashed,
				directory.Skipped,
			)
		}
		fmt.Fprintln(&tables)
		printReasons(&tables, "refusal reasons", filter.RefusalReasons)
		printReasons(&tables, "skip reasons", filter.SkipReasons)
		printReasons(&tables, "fail reasons", filter.FailReasons)
		printReasons(&tables, "crash reasons", filter.CrashReasons)
		printReasons(&tables, "adaptations", filter.Adaptations)
		if len(filter.Passes) > 0 {
			fmt.Fprintf(&tables, "passes (%d)\n", len(filter.Passes))
			shown := filter.Passes
			if len(shown) > 40 {
				shown = shown[:40]
			}
			for _, path := range shown {
				fmt.Fprintf(&tables, "  %s\n", path)
			}
			if len(filter.Passes) > len(shown) {
				fmt.Fprintf(&tables, "  ... and %d more\n", len(filter.Passes)-len(shown))
			}
			fmt.Fprintln(&tables)
		}
	}
	if _, writeError := io.WriteString(writer, tables.String()); writeError != nil {
		return fmt.Errorf("writing the report tables: %w", writeError)
	}
	return nil
}

func printReasons(tables *strings.Builder, title string, reasons []reasonCount) {
	if len(reasons) == 0 {
		return
	}
	fmt.Fprintf(tables, "%s\n", title)
	shown := reasons
	if len(shown) > 15 {
		shown = shown[:15]
	}
	width := 0
	for _, reason := range shown {
		if reason.Count > width {
			width = reason.Count
		}
	}
	digits := len(fmt.Sprintf("%d", width))
	for _, reason := range shown {
		fmt.Fprintf(tables, "  %*d  %s\n", digits, reason.Count, oneLine(reason.Reason))
	}
	if len(reasons) > len(shown) {
		fmt.Fprintf(tables, "  ... and %d more\n", len(reasons)-len(shown))
	}
	fmt.Fprintln(tables)
}

func oneLine(text string) string {
	flattened := strings.ReplaceAll(text, "\n", " ")
	if len(flattened) > 160 {
		return flattened[:160] + "..."
	}
	return flattened
}
