package cohere_check

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test builds a tree in a repository of its own (gate_fixture) whose cohere checkout is a fake: a Go program of a
// few lines that prints the records the test hands it, each `ROOT` standing for the directory it runs in, and exits 1
// as the real cohere does on a clean tree. The step builds and runs it as it would the real one, so the build, the
// variables and the reading of the records are each the step's own, and no test reaches the real cohere. Each test
// that runs a tool runs through gate_fixture.EachRunner: replaying what the real go and that fake said, recorded in
// testdata/tool_runs by J-htr7txs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, building and running the fake with the
// machine's go. A test whose step should run no tool hands a runner that runs none.

// fakeCohereModule is the fake's go.mod. It names no dependency, so it builds with no module cache and no network.
const fakeCohereModule = "module example.invalid/fakecohere\n\ngo 1.22\n"

// fakeCohereProgram is the fake's command/cohere/main.go: it refuses to run with `GOFLAGS` or `GOWORK` set, as the
// real one's Go loading breaks under the image's `-mod=vendor`, and otherwise keeps a cache as the real one does, in
// `--cache-directory`'s absolute folder or, given none, at .cache/cohere in the tree it runs in, and prints its
// records.
const fakeCohereProgram = `package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed records.jsonl
var records string

func main() {
	for _, name := range []string{"GOFLAGS", "GOWORK"} {
		if value, set := os.LookupEnv(name); set {
			fmt.Fprintf(os.Stderr, "fake cohere: %s=%s breaks its Go loading\n", name, value)
			os.Exit(3)
		}
	}
	root, rootError := os.Getwd()
	if rootError != nil {
		fmt.Fprintln(os.Stderr, rootError)
		os.Exit(3)
	}
	cache := filepath.Join(root, ".cache", "cohere")
	for index, argument := range os.Args {
		if argument == "--cache-directory" && index+1 < len(os.Args) {
			cache = os.Args[index+1]
		}
	}
	if !filepath.IsAbs(cache) {
		fmt.Fprintf(os.Stderr, "fake cohere: --cache-directory is %q, a relative path\n", cache)
		os.Exit(2)
	}
	if makeError := os.MkdirAll(filepath.Join(cache, "table"), 0o755); makeError != nil {
		fmt.Fprintln(os.Stderr, makeError)
		os.Exit(3)
	}
	if writeError := os.WriteFile(filepath.Join(cache, "table", "entry"), []byte("kept\n"), 0o644); writeError != nil {
		fmt.Fprintln(os.Stderr, writeError)
		os.Exit(3)
	}
	fmt.Print(strings.ReplaceAll(records, "ROOT", root))
	os.Exit(1)
}
`

// fakeCohere is the fake's files, slash-separated from the root, printing records.
func fakeCohere(records string) map[string]string {
	return map[string]string{
		"cohere/go.mod":                                 fakeCohereModule,
		"cohere/command/cohere/main.go":                 fakeCohereProgram,
		"cohere/command/cohere/records.jsonl":           records,
		"code/thing.go":                                 "package code\n",
		"code/other.go":                                 "package code\n",
		"adamic/language/upstream/vendored/upstream.ts": "export const upstream = 1\n",
		"documentation/guide.md":                        "words\n",
		"cohere/command/cohere/fake_details.go":         "package main\n",
	}
}

// longLine is the finding a test plants in code/thing.go, at its line 3.
const longLine = `{"kind":"finding","path":"ROOT/code/thing.go","line":3,"column":121,"severity":"error",` +
	`"rule":"cohere-go/consistency-no-long-line","message":"This line is 130 columns,\n a tab counted as four"}`

// elsewhere are findings the change doesn't own: one in a file it leaves alone, and one in the vendored upstream,
// which cohere never judges for a change even when the change touches it.
const elsewhere = `{"kind":"finding","path":"ROOT/code/other.go","line":1,"rule":"cohere-go/x","message":"not this"}` +
	"\n" + `{"kind":"finding","path":"ROOT/stage3/upstream/vendored/upstream.ts","line":1,"rule":"r","message":"no"}`

// gapSummaries are a clean tree's summaries on a Linux box, as Codebase's census reads them: the Swift engine
// unavailable, a records input-fixture root that never ran its phases, and the Go files built only elsewhere left
// unchecked. None of them is a finding.
const gapSummaries = `{"kind":"ignorePatterns","ignorePatterns":[]}` + "\n" +
	`{"kind":"summary","schemaVersion":1,"label":"(Swift)","language":"Swift","verdict":"fail","findings":0,` +
	`"gaps":{"engineUnavailable":{"engine":"cohere-swift"},"phasesNotRun":["lint"]}}` + "\n" +
	`{"kind":"summary","schemaVersion":1,"label":"go/tests/typescript/fixtures/records/input-fixtures/12_exports",` +
	`"language":"TypeScript","verdict":"fail","findings":0,"gaps":{"phasesNotRun":["fix","types","lint"]}}` + "\n" +
	`{"kind":"summary","schemaVersion":1,"label":". (Go)","language":"Go","verdict":"pass","findings":0,` +
	`"gaps":{"unread":"3 files built only for other systems"}}` + "\n"

// passes is a step after CohereCheck that judges and passes, so a run whose CohereCheck skipped still judged
// something and ends Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// cohereCheckStep is CohereCheck as verify holds it: in the Check phase, beside the steps that read the tree, its
// tools writing only its own scratch.
var cohereCheckStep = steward.Step{
	Name:                 CohereCheckName,
	Phase:                report.PhaseCheck,
	Run:                  CohereCheck,
	Description:          CohereCheckDescription,
	Alongside:            true,
	WritesOnlyItsScratch: true,
}

// verifyCohereCheck runs CohereCheck, then passes, over the change from base to candidate in made's checkout, its
// tools run through tools, and reads back its report. The run's variables plant a `GOFLAGS` and a `GOWORK` that break
// any go command and the fake cohere alike, so a run that passes proves both were taken out. Its go reads no go env
// file, uses only the local toolchain, and reaches no proxy (gate_fixture.GoVariables).
func verifyCohereCheck(
	test *testing.T,
	made gate_fixture.Repository,
	base string,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	test.Helper()
	variables := gate_fixture.GoVariables("GOFLAGS=-mod=nonsense", "GOWORK="+filepath.Join(test.TempDir(),
		"missing.work"))
	if base != "" {
		variables[steward.VariableBase] = base
	}
	variables[steward.VariableCandidate] = candidate
	return made.VerifyGiven([]steward.Step{cohereCheckStep, passes}, variables, gate_fixture.Given{Tools: tools})
}

// endedOf is how the named step ended in run, "" when it didn't.
func endedOf(run gate_fixture.Verified, name string) string {
	for _, ended := range run.StepsEnded {
		if ended.Name == name {
			return ended.Ended()
		}
	}
	return ""
}

// changeTouchingThing is a base holding the fake cohere printing records, and a candidate that edits code/thing.go
// and the vendored upstream file.
func changeTouchingThing(test *testing.T, records string) (gate_fixture.Repository, string, string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fakeCohere(records))
	candidate := made.Commit(map[string]string{
		"code/thing.go": "package code\n\n// A line the fake calls long.\n",
		"adamic/language/upstream/vendored/upstream.ts": "export const upstream = 2\n",
	})
	return made, base, candidate
}

// A cohere finding in a changed Go file fails the change at its file and line, with cohere's rule and words and what
// to do. A finding in a file the change leaves alone, one in the vendored upstream the change touches, and every
// summary's gap are not the change's. Mutants: the changed-path filter dropped, and code/other.go's finding counts;
// the unjudged places dropped, and the upstream finding counts; the findings left unreported, and the run passes.
func TestACohereFindingInAChangedGoFileIsRedAtItsLine(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base, candidate := changeTouchingThing(test, longLine+"\n"+elsewhere+"\n"+gapSummaries)
		run := verifyCohereCheck(test, made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{"code/thing.go:3 cohere-go/consistency-no-long-line"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"This line is 130 columns, a tab counted as four", "fix it in this change"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
		if len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, "cohere found 1 finding in the "+
			"files this change touches") {
			test.Errorf("the failures are %v, want one counting the finding\n%s", run.Failures, run.Said())
		}
		if !strings.Contains(run.StandardOutput, "3 findings over the tree, 1 in files this change touches") {
			test.Errorf("the step's output doesn't count the findings\n%s", run.Said())
		}
	})
}

// A clean run passes though cohere exits 1, as the real one does on a clean tree for the Swift engine a Linux box
// lacks, and though every summary carries a gap: summaries' gaps are not findings. The run's own `GOFLAGS` and `GOWORK`
// break the build and the fake alike, so the pass proves the step took both out. Mutants: the build keeps the run's
// `GOFLAGS`, and the step refuses; cohere's exit code read, and the step refuses or fails.
func TestACleanRunPassesThoughCohereExitsOne(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base, candidate := changeTouchingThing(test, elsewhere+"\n"+gapSummaries)
		run := verifyCohereCheck(test, made, base, candidate, tools)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, CohereCheckName); got != CohereCheckName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
	})
}

// A cohere that writes no summary record judged nothing, so the run is never green, whatever else it wrote: a run
// that printed findings on other files and a line that isn't JSON, and one that printed nothing at all, each end
// Refused. Mutant: the summary count left unread, and both pass.
func TestACohereThatWritesNoSummaryIsNeverGreen(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		for _, example := range []struct {
			name    string
			records string
		}{
			{name: "findings elsewhere and a line that isn't JSON", records: elsewhere + "\npanic: out of range\n"},
			{name: "nothing at all", records: ""},
		} {
			made, base, candidate := changeTouchingThing(test, example.records)
			run := verifyCohereCheck(test, made, base, candidate, tools)
			if run.ExitCode != 2 {
				test.Errorf("%s: verify exited %d, want 2\n%s", example.name, run.ExitCode, run.Said())
				continue
			}
			if !strings.Contains(run.StandardError, "cohere wrote no summary record") {
				test.Errorf("%s: the refusal doesn't say the summary is missing\n%s", example.name, run.Said())
			}
		}
	})
}

// A cohere that doesn't build gives the step nothing to judge by, so the run is Refused and never fails the change.
func TestACohereThatDoesntBuildIsRefused(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		files := fakeCohere(gapSummaries)
		files["cohere/command/cohere/fake_details.go"] = "package main\n\nfunc broken() int { return \"text\" }\n"
		base := made.Commit(files)
		candidate := made.Commit(map[string]string{"code/thing.go": "package code\n\n// Edited.\n"})
		run := verifyCohereCheck(test, made, base, candidate, tools)
		if run.ExitCode != 2 || !strings.Contains(run.StandardError, "didn't build on this box") {
			test.Errorf("verify exited %d, want 2 saying cohere didn't build\n%s", run.ExitCode, run.Said())
		}
	})
}

// With no cohere checkout laid, a pin the candidate records is the box's gap, NotNow, since a box that lays the
// tree's submodules can judge it; a candidate that pins no cohere at all is Refused. Neither is ever green.
func TestACohereThePinNamesButTheBoxDidntLayIsNotNow(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name         string
		pinned       bool
		wantExitCode int
		wantSaid     string
	}{
		{name: "a pin not laid", pinned: true, wantExitCode: 75, wantSaid: "this checkout hasn't laid it"},
		{name: "no pin", pinned: false, wantExitCode: 2, wantSaid: "the candidate pins none there"},
	} {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(map[string]string{"code/thing.go": "package code\n"})
		candidate := made.Commit(map[string]string{"code/thing.go": "package code\n\n// Edited.\n"})
		if example.pinned {
			// The pin is a gitlink in the index alone, with no checkout beside it, as a box that didn't lay the
			// submodule holds it; a commit of the whole tree would read the missing checkout as the pin removed.
			made.Git("update-index", "--add", "--cacheinfo", gitlinkMode+","+strings.Repeat("ab", 20)+",cohere")
			made.Git("commit", "--quiet", "--message", "pin cohere")
			candidate = made.Git("rev-parse", "HEAD")
		}
		run := verifyCohereCheck(test, made, base, candidate, &steward.ToolRunner{})
		if run.ExitCode != example.wantExitCode || !strings.Contains(run.StandardError, example.wantSaid) {
			test.Errorf("%s: verify exited %d, want %d saying %q\n%s", example.name, run.ExitCode,
				example.wantExitCode, example.wantSaid, run.Said())
		}
	}
}

// A change that touches no Go or TypeScript file cohere judges gives the step no work, so it ends Skipped saying so,
// as it does with no base, and the command goes on: a document, a Go file inside the cohere checkout, and a
// TypeScript file in the vendored upstream ask for nothing.
func TestAChangeTouchingNoFileCohereJudgesIsSkipped(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fakeCohere(longLine + "\n" + gapSummaries))
	candidate := made.Commit(map[string]string{
		"documentation/guide.md":                        "more words\n",
		"cohere/command/cohere/fake_details.go":         "package main\n\n// Edited.\n",
		"adamic/language/upstream/vendored/upstream.ts": "export const upstream = 3\n",
	})
	for _, example := range []struct {
		name string
		base string
		want string
	}{
		{name: "no file cohere judges", base: base,
			want: CohereCheckName + " Skipped no Go or TypeScript file cohere judges in this change"},
		{name: "no base", base: "",
			want: CohereCheckName + " Skipped " + steward.VariableBase + " is unset, so there is no change to read"},
	} {
		run := verifyCohereCheck(test, made, example.base, candidate, &steward.ToolRunner{})
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("%s: verify exited %d with findings or failures, want 0 and none\n%s", example.name,
				run.ExitCode, run.Said())
		}
		if got := endedOf(run, CohereCheckName); got != example.want {
			test.Errorf("%s: the step ended %q, want %q", example.name, got, example.want)
		}
	}
}

// Only a Go or TypeScript file outside the places cohere never judges for a change asks for the check.
func TestJudgedFileIsGoOrTypeScriptOutsideTheUnjudgedPlaces(test *testing.T) {
	test.Parallel()
	for path, want := range map[string]bool{
		"go/compiler/lower/lower.go":             true,
		"adamic/language/api/index.ts":           true,
		"workers/page.tsx":                       true,
		"internal/load/projects/node/a.mts":      true,
		"documentation/guide.md":                 false,
		"cohere/command/cohere/main.go":          false,
		"libraries/cohere/main.go":               false,
		"adamic/language/upstream/vendored/a.ts": false,
		"go/performance/game/sim.go":             false,
	} {
		if got := judgedFile(path); got != want {
			test.Errorf("judgedFile(%q) = %t, want %t", path, got, want)
		}
	}
}

// bailedWeb is a TypeScript root at web whose types phase ran and found an error, so its lint phase was never reached,
// as cohere says it: lint findings against wrong semantics are noise, so none of web's files was linted.
const bailedWeb = `{"kind":"summary","schemaVersion":1,"label":"web","language":"TypeScript","verdict":"fail",` +
	`"typeErrors":1,"findings":0,"phases":[{"name":"fix","outcome":"checked","seconds":0},{"name":"types",` +
	`"outcome":"ran","seconds":0},{"name":"lint","outcome":"not reached","seconds":0,"detail":"types bailed: 1 ` +
	`type diagnostics; lint findings against wrong semantics are noise"}],"gaps":{}}`

// unloadedWeb is a TypeScript root at web that stopped before its phases, its tsconfig naming a file that isn't there.
const unloadedWeb = `{"kind":"summary","schemaVersion":1,"label":"web","language":"TypeScript","verdict":"fail",` +
	`"error":"the config web/tsconfig.json names web/main.ts, which is not there (TS6053)","findings":0,` +
	`"phases":[],"gaps":{"phasesNotRun":["fix","types","lint"]}}`

// rootSummary is a TypeScript root at label whose every phase ran, or, when bailed, whose lint was never reached.
func rootSummary(label string, bailed bool) string {
	lint := `{"name":"lint","outcome":"ran","seconds":0}`
	if bailed {
		lint = `{"name":"lint","outcome":"not reached","seconds":0,"detail":"types bailed: 3 type diagnostics"}`
	}
	return `{"kind":"summary","schemaVersion":1,"label":"` + label + `","language":"TypeScript","verdict":"pass",` +
		`"findings":0,"phases":[{"name":"types","outcome":"ran","seconds":0},` + lint + `],"gaps":{}}`
}

// changeTouching is a base holding the fake cohere printing records and a TypeScript project at web, and a candidate
// that writes changed over it.
func changeTouching(
	test *testing.T,
	records string,
	changed map[string]string,
) (gate_fixture.Repository, string, string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	files := fakeCohere(records)
	files["web/app.ts"] = "export const app = 1\n"
	base := made.Commit(files)
	return made, base, made.Commit(changed)
}

// The planted fault for a root's gaps: a type error in a changed file of the web project stops cohere's run of web
// before its lint, so web's files were never linted, and the change is red though cohere reports no finding at all:
// one finding naming the root, cohere's own reason and the touched file. Mutants: a phase not reached read as run,
// and the run passes; the unjudged roots left unreported, and the run passes.
func TestATypeErrorThatBlindsARootsLintIsRed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base, candidate := changeTouching(test, bailedWeb+"\n"+gapSummaries,
			map[string]string{"web/app.ts": "export const app: number = \"one\"\n"})
		run := verifyCohereCheck(test, made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		if got, want := gate_fixture.Places(run.Findings), []string{". " + unjudgedRootRule}; !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"TypeScript run of web judged none of its files", "types bailed: 1 type " +
			"diagnostics", "this change touches web/app.ts there", "one type error blinds a project's lint"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
		wantFailure := "cohere judged none of the files this change touches in 1 root"
		if len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, wantFailure) {
			test.Errorf("the failures are %v, want one counting the root\n%s", run.Failures, run.Said())
		}
	})
}

// A root whose types or lint phase never ran is red only for a change that touches a file it holds, counted in the
// deepest root of its language that holds it, and never for the gaps every clean tree shows: a records input
// fixture's root, whose tsconfig names a main.ts that isn't there on purpose (#2r34c86), and a root with nothing to
// check. A root that stopped before its phases is red with the error cohere gave. Mutants: the deepest root ignored,
// and web's change counts in the root above it; the records fixtures' roots read as any other, and their stop is red.
func TestOnlyARootTheChangeTouchesWhoseLintNeverRanIsRed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := "go/tests/typescript/fixtures/records/input-fixtures/12_exports"
		for _, example := range []struct {
			name         string
			records      string
			changed      map[string]string
			wantExitCode int
			wantSaid     string
		}{
			{
				name:         "a root that stopped before its phases, touched",
				records:      unloadedWeb,
				changed:      map[string]string{"web/app.ts": "export const app = 2\n"},
				wantExitCode: 1,
				wantSaid:     "names web/main.ts, which is not there (TS6053)",
			},
			{
				name:         "a root whose lint never ran, untouched",
				records:      bailedWeb,
				changed:      map[string]string{"code/thing.go": "package code\n\n// Edited.\n"},
				wantExitCode: 0,
			},
			{
				name:         "a nested root that ran, below a root that bailed",
				records:      rootSummary(".", true) + "\n" + rootSummary("web", false),
				changed:      map[string]string{"web/app.ts": "export const app = 2\n"},
				wantExitCode: 0,
			},
			{
				name:         "a root that bailed, above the nested root it holds",
				records:      rootSummary(".", true) + "\n" + rootSummary("web", false),
				changed:      map[string]string{"top.ts": "export const top = 1\n"},
				wantExitCode: 1,
				wantSaid:     "TypeScript run of the tree's root judged none of its files",
			},
			{
				name: "a records input fixture's root",
				records: `{"kind":"summary","schemaVersion":1,"label":"` + fixture + `","language":"TypeScript",` +
					`"verdict":"fail","error":"names main.ts, which is not there","findings":0,"phases":[],` +
					`"gaps":{"phasesNotRun":["fix","types","lint"]}}`,
				changed:      map[string]string{fixture + "/input.ts": "export const input = 1\n"},
				wantExitCode: 0,
			},
			{
				name: "a root with nothing to check",
				records: `{"kind":"summary","schemaVersion":1,"label":"web","language":"TypeScript","verdict":"pass",` +
					`"findings":0,"phases":[],"gaps":{"nothingToCheck":true,"phasesNotRun":["types","lint"]}}`,
				changed:      map[string]string{"web/app.ts": "export const app = 2\n"},
				wantExitCode: 0,
			},
		} {
			made, base, candidate := changeTouching(test, example.records+"\n"+gapSummaries, example.changed)
			run := verifyCohereCheck(test, made, base, candidate, tools)
			if run.ExitCode != example.wantExitCode {
				test.Errorf("%s: verify exited %d, want %d\n%s", example.name, run.ExitCode, example.wantExitCode,
					run.Said())
				continue
			}
			if example.wantSaid != "" && (len(run.Findings) != 1 ||
				!strings.Contains(run.Findings[0].Message, example.wantSaid)) {
				test.Errorf("%s: the findings don't say %q\n%s", example.name, example.wantSaid, run.Said())
			}
		}
	})
}

// readsBeside is a step that reads the tree beside CohereCheck, as Vet does in verify, so the two run as one group.
var readsBeside = steward.Step{
	Name:      "ReadsBeside",
	Phase:     report.PhaseCheck,
	Run:       func(*steward.Context) error { return nil },
	Alongside: true,
}

// CohereCheck runs beside a step that reads the same tree and leaves that tree as it found it: cohere keeps its caches
// in the step's scratch (CacheDirectoryFlag), which the step removes, so nothing lands in the tree, ignored files
// included. The recorded run holds the folder cohere is handed, under the step's scratch beside the cohere it built;
// the real run's fake keeps a cache wherever it is told, at .cache/cohere in the tree when told nowhere. Mutant: the
// flag dropped, and the recorded run asks for another run than the one recorded while the real one leaves .cache in
// the tree.
func TestCohereCheckRunsBesideAReaderAndLeavesTheTreeAsItFoundIt(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base, candidate := changeTouchingThing(test, elsewhere+"\n"+gapSummaries)
		variables := gate_fixture.GoVariables("GOFLAGS=-mod=nonsense", "GOWORK="+filepath.Join(test.TempDir(),
			"missing.work"))
		variables[steward.VariableBase] = base
		variables[steward.VariableCandidate] = candidate
		run := made.VerifyGiven([]steward.Step{cohereCheckStep, readsBeside, passes}, variables,
			gate_fixture.Given{Tools: tools})
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, CohereCheckName); got != CohereCheckName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		if status := made.Git("status", "--porcelain", "--ignored", "--untracked-files=all"); status != "" {
			test.Errorf("the tree holds what it didn't before CohereCheck ran:\n%s\n%s", status, run.Said())
		}
	})
}
