// adamic-firstlink is the first link's measurement command (#bcbp175), and the only door to lower's first-link trap
// mode (lower.Options.FirstLinkTraps, #ht9e83d): every unit that stops lowers as a loud trap instead of stopping the
// program, so one run of a whole program reports every stop, and then emits, builds and links it anyway.
//
//	adamic-firstlink [--module-format esm|commonjs-bundle] <root.a|root.ts> <out-dir> [--link]
//
// It writes into out-dir, and nowhere else:
//
//	traps.json  every trap, with counts by phase, by kind and by reason
//	traps.md    the same as tables, phase by phase
//	c/main.c    the trap-mode program's C
//	js/main.js  its JavaScript twin
//	firstlink   with --link, the native binary
//
// and prints each path it wrote, one a line. A trap is data, never a failure, so it exits 0 when its report is
// written; 1 when the program doesn't check or a phase fails, naming the phase; 2 for a usage error. A lowering in
// which a judging pass gave up partway (ir.Program.TrapJudgmentsAbandoned) left units nobody judged, so the door
// writes its report, naming each, and exits 1 without emitting, the first one named as the wall (#nxb3xh1).
//
// The C it writes is a trap-mode program: a stopped unit runs as a stub that prints `adamic: first-link trap:` and
// exits 75. So nothing it writes is ever a product a gate, the oracle or the agreement run reads, and it isn't part
// of adamic's usage, documentation/cli.md or adamic's exit codes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	// Loom's jobserver bounds every clang this command's native build runs.
	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

const usage = "usage: adamic-firstlink [--module-format esm|commonjs-bundle] <root.a|root.ts> <out-dir> [--link]"

// moduleFormats are the words --module-format takes, as adamic's own command reads them.
var moduleFormats = map[string]lower.ModuleFormat{
	"esm":             lower.ModuleFormatEcmaScript,
	"commonjs-bundle": lower.ModuleFormatCommonJsBundle,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// request is one run's words, read by parse.
type request struct {
	root, output string
	format       lower.ModuleFormat
	link         bool
}

// parse reads the arguments: an optional --module-format before the root, the root and the output directory, and an
// optional --link after them. ok is false for anything else.
func parse(arguments []string) (request, bool) {
	var asked request
	// remaining is the arguments not yet read, the root and the output directory once the options are taken off.
	remaining := arguments
	if len(remaining) >= 2 && remaining[0] == "--module-format" {
		format, known := moduleFormats[remaining[1]]
		if !known {
			return asked, false
		}
		asked.format, remaining = format, remaining[2:]
	}
	if len(remaining) == 3 && remaining[2] == "--link" {
		asked.link, remaining = true, remaining[:2]
	}
	if len(remaining) != 2 ||
		remaining[0] == "" ||
		remaining[1] == "" ||
		strings.HasPrefix(remaining[0], "-") ||
		strings.HasPrefix(remaining[1], "-") {
		return asked, false
	}
	asked.root, asked.output = remaining[0], remaining[1]
	return asked, true
}

func run(arguments []string, stdout, stderr io.Writer) int {
	asked, ok := parse(arguments)
	if !ok {
		// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
		fmt.Fprintln(stderr, usage)
		return 2
	}
	output, absolutePathError := filepath.Abs(asked.output)
	if absolutePathError != nil {
		// Ignored: exit 2 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-firstlink: the output directory: %v\n", absolutePathError)
		return 2
	}
	program, loadError := load.Load([]string{asked.root})
	if loadError != nil {
		var checkError *load.CheckError
		if errors.As(loadError, &checkError) {
			for _, diagnostic := range checkError.Diagnostics {
				// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
				fmt.Fprintln(stderr, diagnostic)
			}
		}
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-firstlink: check: %v\n", loadError)
		return 1
	}
	lowered, lowerWithOptionsError := lower.LowerWithOptions(
		context.Background(),
		program,
		lower.Options{ModuleFormat: asked.format, FirstLinkTraps: true},
	)
	if lowerWithOptionsError != nil {
		// Trap mode lowers every stop as a trap, so an error here is one the mode couldn't place.
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-firstlink: lower: %v\n", lowerWithOptionsError)
		return 1
	}
	traps, abandoned, repeats := relativeSites(
		filepath.Dir(asked.root),
		lowered.Traps,
		lowered.TrapJudgmentsAbandoned,
		lowered.TrapRepeatsPassedOver,
	)
	written, writeReportError := writeReport(output, traps, lowered.TrapRewritesSkipped, abandoned, repeats)
	if writeReportError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-firstlink: report: %v\n", writeReportError)
		return 1
	}
	if len(abandoned) > 0 {
		// A judging pass that gave up judged no unit past its stop, so a binary would be made of units nobody judged,
		// which is worse than any panic (Compiler's ruling on #nxb3xh1): the report says where, and nothing is emitted.
		if printError := printWritten(stdout, written); printError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintf(stderr, "adamic-firstlink: %v\n", printError)
		}
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(stderr, incomplete(abandoned[0]))
		return 1
	}
	// The backends refuse a program lowered in trap mode unless their options say this door is emitting it (#w2mmzwt),
	// so each of the three roads below names FirstLinkTraps: the C, the JavaScript twin, and the --link build.
	source := native.CWithOptions(lowered, native.EmitOptions{Options: native_runtime.Options{FirstLinkTraps: true}})
	twin := javascript.JavaScriptWith(lowered, javascript.Options{FirstLinkTraps: true})
	for _, file := range []struct{ name, text string }{{"c/main.c", source}, {"js/main.js", twin}} {
		path, writeUnderError := writeUnder(output, file.name, file.text)
		if writeUnderError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintf(stderr, "adamic-firstlink: emit: %v\n", writeUnderError)
			return 1
		}
		written = append(written, path)
	}
	if asked.link {
		binary := filepath.Join(output, "firstlink")
		if buildError := native.Build(source, binary, native_runtime.Options{FirstLinkTraps: true}); buildError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintf(stderr, "adamic-firstlink: build and link: %v\n", buildError)
			if printError := printWritten(stdout, written); printError != nil {
				// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
				fmt.Fprintf(stderr, "adamic-firstlink: %v\n", printError)
			}
			return 1
		}
		written = append(written, binary)
	}
	if printError := printWritten(stdout, written); printError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-firstlink: %v\n", printError)
		return 1
	}
	return 0
}

// printWritten prints each path the run wrote, one a line, and says which one it couldn't print.
func printWritten(stdout io.Writer, written []string) error {
	for _, path := range written {
		if _, printError := fmt.Fprintln(stdout, path); printError != nil {
			return fmt.Errorf("printing %s: %w", path, printError)
		}
	}
	return nil
}

// incomplete is the wall line of a lowering whose judgment a pass gave up on: the first abandoned judgment, by its
// pass, where it gave up and why.
func incomplete(wall ir.TrapJudgmentAbandoned) string {
	return fmt.Sprintf(
		"adamic-firstlink: the program's judgment is incomplete, so nothing was emitted: %s gave up %s (%s), and every unit past it went unjudged",
		wall.Pass,
		abandonedAt(wall),
		wall.Why,
	)
}

// abandonedAt is where an abandoned judgment gave up, as the wall line and traps.md read it: at its site, or, for a
// stop with no site, an Error's, with an error that names none, never "at" and a blank.
func abandonedAt(judgment ir.TrapJudgmentAbandoned) string {
	if judgment.Site == "" {
		return "with an error that names no site"
	}
	return "at " + judgment.Site
}

// relativeSites writes each trap's site, each abandoned judgment's and each repeat's passed over, relative to the
// program's common directory: the deepest directory holding the root and every site, so a row reads the same on every
// box. Rooted at src/tsc/tsc.ts, tsc's sites in src/compiler read compiler/checker.ts:..., where the root's own
// directory would leave them absolute (Correctness on #nm7z8fv). A site with no ':' is a file with no position, the
// file alone a stop names when it names no node, and it's placed as any other. When the only directory they share is
// the filesystem's root, or a site has no absolute path, sites stay as they came.
func relativeSites(
	rootDirectory string,
	traps []ir.Trap,
	abandoned []ir.TrapJudgmentAbandoned,
	repeats []ir.TrapRepeatPassedOver,
) ([]ir.Trap, []ir.TrapJudgmentAbandoned, []ir.TrapRepeatPassedOver) {
	base, absolutePathError := filepath.Abs(rootDirectory)
	if absolutePathError != nil {
		return traps, abandoned, repeats
	}
	sites := []string{}
	for _, trap := range traps {
		sites = append(sites, trap.Site)
	}
	for _, judgment := range abandoned {
		sites = append(sites, judgment.Site)
	}
	for _, repeat := range repeats {
		sites = append(sites, repeat.Site)
	}
	for _, site := range sites {
		if path, _, _ := strings.Cut(site, ":"); filepath.IsAbs(path) {
			base = commonDirectory(base, filepath.Dir(path))
		}
	}
	if filepath.Dir(base) == base {
		return traps, abandoned, repeats
	}
	placedTraps := make([]ir.Trap, len(traps))
	for index, trap := range traps {
		placedTraps[index] = trap
		placedTraps[index].Site = relativeSite(base, trap.Site)
	}
	placedAbandoned := make([]ir.TrapJudgmentAbandoned, len(abandoned))
	for index, judgment := range abandoned {
		placedAbandoned[index] = judgment
		placedAbandoned[index].Site = relativeSite(base, judgment.Site)
	}
	placedRepeats := make([]ir.TrapRepeatPassedOver, len(repeats))
	for index, repeat := range repeats {
		placedRepeats[index] = repeat
		placedRepeats[index].Site = relativeSite(base, repeat.Site)
	}
	return placedTraps, placedAbandoned, placedRepeats
}

// relativeSite is site, file:line:col or a file with no position, with its file relative to base, or as it came when
// its file has no absolute path.
func relativeSite(base, site string) string {
	path, position, positioned := strings.Cut(site, ":")
	if !filepath.IsAbs(path) {
		return site
	}
	relative, relativePathError := filepath.Rel(base, path)
	if relativePathError != nil {
		return site
	}
	if !positioned {
		return filepath.ToSlash(relative)
	}
	return filepath.ToSlash(relative) + ":" + position
}

// commonDirectory is the deepest directory holding both of two clean absolute directories.
func commonDirectory(first, second string) string {
	// candidate climbs from first toward the filesystem's root until it holds second.
	candidate := first
	for {
		if relative, relativePathError := filepath.Rel(candidate, second); relativePathError == nil &&
			relative != ".." &&
			!strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return candidate
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return candidate
		}
		candidate = parent
	}
}

// writeUnder writes text to name under directory, making its directories, and says where it wrote. A name that
// would leave directory is refused, so the command writes nowhere its caller didn't name.
func writeUnder(directory, name, text string) (string, error) {
	path := filepath.Join(directory, name)
	if relative, relativePathError := filepath.Rel(
		directory,
		path,
	); relativePathError != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s isn't under %s", name, directory)
	}
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
		return "", createDirectoryError
	}
	return path, os.WriteFile(path, []byte(text), 0o644)
}

// findingsRule opens traps.json and traps.md, so nobody files a wall from a row raw.
const findingsRule = "leads only; reproduce without FirstLinkTraps before filing"

// report is traps.json: every trap in lower's order, and the counts row 1 of #bcbp175 reads.
type report struct {
	// Findings says what a row may be used for. A trap-mode run's output is a lead, never a miscompile finding,
	// until it's reproduced as an ordinary program with no trap mode (Compiler's condition 3 on #ht9e83d).
	Findings string `json:"findings"`

	Traps    []ir.Trap      `json:"traps"`
	Total    int            `json:"total"`
	ByPhase  map[string]int `json:"by_phase"`
	ByKind   map[string]int `json:"by_kind"`
	ByReason map[string]int `json:"by_reason"`

	// Unplaced counts the stops no unit holds, which trap nothing: a measurement gap.
	Unplaced int `json:"unplaced"`

	// Suspect counts the traps met after a recovered Go panic, or after a whole-program pass skipped a rewrite or gave
	// up judging, in the same lowering: each may be lowering's own echo rather than a wall (ir.Trap.Suspect).
	Suspect int `json:"suspect"`

	// Echo counts a whole-program pass's stops inside a unit trapped already, whose leftover state may be what it
	// stopped at, so they're no walls of their own (ir.Trap.Echo).
	Echo int `json:"echo"`

	// RewritesSkipped names each whole-program pass whose rewriting past a stop the lowering skipped, in order
	// (ir.Program.TrapRewritesSkipped). Every trap after the first is Suspect.
	RewritesSkipped []string `json:"rewrites_skipped"`

	// JudgmentsAbandoned names each whole-program pass that only judges and gave up partway, with the site and kind
	// of the stop it gave up at, in order (ir.Program.TrapJudgmentsAbandoned). Every unit past it went unjudged, so
	// a report with any is the whole of the door's output: nothing is emitted.
	JudgmentsAbandoned []ir.TrapJudgmentAbandoned `json:"judgments_abandoned"`

	// RepeatsPassedOver names each stop a gathered judging pass met again past its unit's trap and passed over,
	// with its words and how many times, in order (ir.Program.TrapRepeatsPassedOver). Every trap after the first is
	// Suspect.
	RepeatsPassedOver []ir.TrapRepeatPassedOver `json:"repeats_passed_over"`
}

func summarize(
	traps []ir.Trap,
	skipped []string,
	abandoned []ir.TrapJudgmentAbandoned,
	repeats []ir.TrapRepeatPassedOver,
) report {
	counted := report{
		Findings:           findingsRule,
		RewritesSkipped:    skipped,
		JudgmentsAbandoned: abandoned,
		RepeatsPassedOver:  repeats,
		Traps:              traps,
		Total:              len(traps),
		ByPhase:            map[string]int{},
		ByKind:             map[string]int{},
		ByReason:           map[string]int{},
	}
	if counted.Traps == nil {
		counted.Traps = []ir.Trap{}
	}
	if counted.RewritesSkipped == nil {
		counted.RewritesSkipped = []string{}
	}
	if counted.JudgmentsAbandoned == nil {
		counted.JudgmentsAbandoned = []ir.TrapJudgmentAbandoned{}
	}
	if counted.RepeatsPassedOver == nil {
		counted.RepeatsPassedOver = []ir.TrapRepeatPassedOver{}
	}
	for _, trap := range traps {
		counted.ByPhase[trap.Phase]++
		counted.ByKind[trap.Kind]++
		counted.ByReason[trap.Kind+": "+trap.Reason]++
		if trap.Unit == "" {
			counted.Unplaced++
		}
		if trap.Suspect {
			counted.Suspect++
		}
		if trap.Echo {
			counted.Echo++
		}
	}
	return counted
}

// writeReport writes traps.json and traps.md under directory and says where.
func writeReport(
	directory string,
	traps []ir.Trap,
	skipped []string,
	abandoned []ir.TrapJudgmentAbandoned,
	repeats []ir.TrapRepeatPassedOver,
) ([]string, error) {
	counted := summarize(traps, skipped, abandoned, repeats)
	data, encodeError := json.MarshalIndent(counted, "", "  ")
	if encodeError != nil {
		return nil, encodeError
	}
	jsonPath, writeUnderError := writeUnder(directory, "traps.json", string(data)+"\n")
	if writeUnderError != nil {
		return nil, writeUnderError
	}
	markdownPath, writeUnderError := writeUnder(directory, "traps.md", markdown(counted))
	if writeUnderError != nil {
		return nil, writeUnderError
	}
	return []string{jsonPath, markdownPath}, nil
}

// markdown is traps.md: the totals, then one table a phase, each trap's reason counted with its first site.
func markdown(counted report) string {
	var text strings.Builder
	fmt.Fprintf(
		&text,
		"Findings: %s. A trap-mode run's output is a lead, never a miscompile finding, until it's reproduced as an ordinary program.\n\n# First-link traps\n\n%d traps",
		counted.Findings,
		counted.Total,
	)
	if counted.Unplaced > 0 {
		fmt.Fprintf(
			&text,
			", %d of them unplaced: stops no unit holds, which trap nothing, a measurement gap",
			counted.Unplaced,
		)
	}
	if counted.Suspect > 0 {
		fmt.Fprintf(
			&text,
			", %d of them suspect: met after a recovered Go panic or a skipped rewrite, so each may be lowering's own echo",
			counted.Suspect,
		)
	}
	if counted.Echo > 0 {
		fmt.Fprintf(
			&text,
			", %d of them echoes: a pass's stop inside a unit trapped already, no wall of its own",
			counted.Echo,
		)
	}
	text.WriteString(".\n")
	if len(counted.RewritesSkipped) > 0 {
		fmt.Fprintf(
			&text,
			"\nRewrites skipped past a stop, in order: %s. Every trap after the first is suspect.\n",
			strings.Join(counted.RewritesSkipped, ", "),
		)
	}
	if len(counted.JudgmentsAbandoned) > 0 {
		given := make([]string, 0, len(counted.JudgmentsAbandoned))
		for _, judgment := range counted.JudgmentsAbandoned {
			given = append(given, fmt.Sprintf("%s %s (%s)", judgment.Pass, cell(abandonedAt(judgment)), judgment.Why))
		}
		fmt.Fprintf(
			&text,
			"\nJudgments abandoned past a stop, in order: %s. Every unit past each went unjudged, so the program's judgment is incomplete and nothing was emitted; every trap after the first is suspect.\n",
			strings.Join(given, "; "),
		)
	}
	if len(counted.RepeatsPassedOver) > 0 {
		// Every repeat has a site: firstLinkPass passes over only a stop placed in a unit, and one with no site has
		// none, so it stays a Gap, named among the abandoned judgments.
		given := make([]string, 0, len(counted.RepeatsPassedOver))
		for _, repeat := range counted.RepeatsPassedOver {
			given = append(given, fmt.Sprintf("%s at %s (%d)", repeat.Pass, cell(repeat.Site), repeat.Count))
		}
		fmt.Fprintf(
			&text,
			"\nRepeats passed over, in order: %s. A gathered pass met each again past its unit's trap; every trap after the first is suspect.\n",
			strings.Join(given, "; "),
		)
	}
	phases := make([]string, 0, len(counted.ByPhase))
	for phase := range counted.ByPhase {
		phases = append(phases, phase)
	}
	sort.Strings(phases)
	for _, phase := range phases {
		fmt.Fprintf(
			&text,
			"\n## %s, %d\n\n| count | kind | reason | first site |\n|---:|---|---|---|\n",
			phase,
			counted.ByPhase[phase],
		)
		type row struct {
			kind, reason, site string
			count              int
		}
		rows := map[string]*row{}
		var order []string
		for _, trap := range counted.Traps {
			if trap.Phase != phase {
				continue
			}
			key := trap.Kind + "\x00" + trap.Reason
			if rows[key] == nil {
				rows[key] = &row{kind: trap.Kind, reason: trap.Reason, site: trap.Site}
				order = append(order, key)
			}
			rows[key].count++
		}
		sort.SliceStable(
			order,
			func(left, right int) bool { return rows[order[left]].count > rows[order[right]].count },
		)
		for _, key := range order {
			fmt.Fprintf(
				&text,
				"| %d | %s | %s | %s |\n",
				rows[key].count,
				rows[key].kind,
				cell(rows[key].reason),
				cell(rows[key].site),
			)
		}
	}
	return text.String()
}

// cell keeps a table cell on its row.
func cell(text string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(text)
}
