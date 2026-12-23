// Command steward is Adamic's own steward, built on the steward library: the standard commands a runner and a person
// run against this tree, each a list of steps the library orders, times and reports. go.mod's `tool` line names this
// package, so everyone, a person or Loom's integrate door, runs it from the repository's root:
//
//	go tool steward verify
//	go tool steward generate
//	go tool steward explain
//
// A runner says why verify runs and what it judges in the library's variables alone, `STEWARD_RUN_REASON`,
// `STEWARD_CHANGE_COMMIT`, `STEWARD_BASE_COMMIT`, `STEWARD_GIT_REPOSITORY` and the rest, never in flags of verify's.
//
// and Adamic's own commands beside them, declared in the project (project_commands.go), each printing a listing and
// judging nothing:
//
//	go tool steward closure
//		every pin a machine must hold, as JSON
//	go tool steward renames [--base <sha>] [--candidate <sha>]
//		every line still naming a moved path
//	go tool steward records [--base <sha>] [--candidate <sha>]
//		every file a public push could read as data
//	go tool steward darwin-paths [--base <sha>] [--sha <sha>]
//		the darwinPaths a darwin leg's record names
//	go tool steward darwin-a-paths [--base <sha>] [--sha <sha>]
//		the .a files a darwin record's aCheck covers
//
// and a mind's own commands with Loom: submit, which lands its branch as one commit on main's tip (submit.go);
// follow, which reads where a change stands and its newest run (follow.go); and prove, which asks Loom for a proof
// job running a script at a commit (prove.go):
//
//	go tool steward submit --task <id> --title <title> [--branch <name>] [--parent <change>]
//		[--supersedes <change>] [--large <why it is one change>] [--dry-run]
//	go tool steward follow <change>
//	go tool steward prove --task <id> --title <what it proves> --script <path> [--at <commit>]
//		[--size H8|F16|F64] [--ceiling <45m>] [--keep <path>] [--dry-run]
//
// and the release workflow's, around go/release/build.sh's binaries (release.go): release-plan, which says the version
// a release of `HEAD` takes and whether anything shipped changed, and release's two stages, which stage the npm
// packages and the adamic shim from the binaries and publish them, every one or the one --publish names, and
// npm-served (npm_served.go), which waits until npm serves packages at a version:
//
//	go tool steward release-plan
//	go tool steward release --version <version> [--stage package|npm] [--publish <package>] [--dry-run]
//	go tool steward npm-served --version <version> [--bound 10m] [--interval 15s] --packages <package>,...
//
// and audit-reads (audit_reads_command.go), which holds a traced fill's real reads to the unit keys of the commit it
// ran, and names each tracked file a unit's test read that its key doesn't hold:
//
//	go tool steward audit-reads <trace> [--commit <sha>]
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/a_check"
	"github.com/system-inc/adamic/go/command/steward/adaptation"
	"github.com/system-inc/adamic/go/command/steward/admission_delta"
	"github.com/system-inc/adamic/go/command/steward/catalog"
	"github.com/system-inc/adamic/go/command/steward/cohere_check"
	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/go_checks"
	"github.com/system-inc/adamic/go/command/steward/mutants"
	"github.com/system-inc/adamic/go/command/steward/plan"
	"github.com/system-inc/adamic/go/command/steward/whole_suite"
	"github.com/system-inc/adamic/go/command/steward/workers"
)

// projectAt is Adamic as its steward declares it, its toolchains read from the go.mod at root, so the version
// explain names is the one the go command selects and never a second copy of it. Explain comes from the library.
//
// A step that runs one of Adamic's own tools reads the tool's exit and words through go/command/steward/outcomes,
// rather than reading a bare code, as ACheck reads adamic's typed platform stop. suite is the run's whole suite, whose
// two steps hand each other the tree, and which main ends the run through.
func projectAt(root string, suite *whole_suite.Suite) (steward.Project, error) {
	goModule, readError := os.ReadFile(filepath.Join(root, "go.mod"))
	if readError != nil {
		return steward.Project{}, fmt.Errorf(
			"go.mod couldn't be read, and it names the toolchain this steward declares: %w",
			readError,
		)
	}
	toolchains, toolchainsError := toolchainsOf(goModule)
	if toolchainsError != nil {
		return steward.Project{}, toolchainsError
	}
	return steward.Project{
		Name:       "adamic",
		Toolchains: toolchains,
		// AdmissionDelta says what a change newly admits and newly stops as events of its own.
		Events: admission_delta.AdmissionDeltaEvents,
		Verify: &steward.Command{
			// A step marked Alongside starts together with the steps of its phase marked so beside it, and the report
			// still reads them one after another. Only steps that read the tree run so, each writing nothing but a
			// scratch of its own, and every other step runs alone. The tools a group runs as the thing under test in
			// the change's tree it shares (gate.InJudgedTree) only read it, since the library's copy is read-only: go
			// vet, go list, and cohere --no-fix, whose caches CohereCheck keeps in its scratch
			// (cohere_check.CacheDirectoryFlag).
			Steps: []steward.Step{
				// Box reads the box before anything else builds, so a box short of what the suite needs holds the run
				// in seconds rather than at the end of a Tests run. It copies the judged commit into a scratch of its
				// own and runs no tool in the work tree; Renames and Records read only git's history.
				{
					Name:        whole_suite.BoxName,
					Phase:       report.PhasePreflight,
					Run:         whole_suite.Box(whole_suite.Block),
					Description: whole_suite.BoxDescription,
					Alongside:   true,
				},
				{
					Name:        planStep,
					Phase:       report.PhasePreflight,
					Run:         checkPlan,
					Description: plan.Description,
					Alongside:   true,
				},
				{
					Name:        renamesStep,
					Phase:       report.PhasePreflight,
					Run:         checkRenames,
					Description: checkRenamesDescription,
					Alongside:   true,
				},
				{
					Name:        recordsStep,
					Phase:       report.PhasePreflight,
					Run:         checkRecords,
					Description: checkRecordsDescription,
					Alongside:   true,
				},
				{
					Name:        go_checks.BuildName,
					Phase:       report.PhaseBuild,
					Run:         go_checks.Build,
					Description: go_checks.BuildDescription,
				},
				// The library's own Generated step judges every generator first in the Check phase; GoGenerate holds
				// the tree's //go:generate lines to them.
				{
					Name:        goGenerateName,
					Phase:       report.PhaseCheck,
					Run:         checkGoGenerate,
					Description: goGenerateDescription,
				},
				// Vet, DarwinVet, Darwin and CohereCheck start once GoGenerate has ended, so no generator writes the
				// work tree while they read it, and Vet stays after Build, whose compiles it reads from go's cache.
				// CohereCheck is a static check of the tree as they are, so it sits in their phase and runs beside
				// them.
				{
					Name:        go_checks.VetName,
					Phase:       report.PhaseCheck,
					Run:         go_checks.Vet,
					Description: go_checks.VetDescription,
					Alongside:   true,
				},
				{
					Name:        darwin.VetName,
					Phase:       report.PhaseCheck,
					Run:         darwin.Vet,
					Description: darwin.VetDescription,
					Alongside:   true,
				},
				{
					Name:        darwin.DarwinName,
					Phase:       report.PhaseCheck,
					Run:         darwin.Darwin,
					Description: darwin.DarwinDescription,
					Alongside:   true,
				},
				{
					Name:        cohere_check.CohereCheckName,
					Phase:       report.PhaseCheck,
					Run:         cohere_check.CohereCheck,
					Description: cohere_check.CohereCheckDescription,
					Alongside:   true,
				},
				// Catalog and CatalogApply read only git's history, CatalogApply into indexes in a scratch of its own.
				{
					Name:        catalog.CheckScriptName,
					Phase:       report.PhaseTest,
					Run:         catalog.CheckScript,
					Description: catalog.CheckScriptDescription,
					Alongside:   true,
				},
				{
					Name:        catalog.ApplyName,
					Phase:       report.PhaseTest,
					Run:         catalog.Apply,
					Description: catalog.ApplyDescription,
					Alongside:   true,
				},
				{
					Name:        a_check.ACheckName,
					Phase:       report.PhaseTest,
					Run:         a_check.ACheck,
					Description: a_check.ACheckDescription,
				},
				{
					Name:        workers.WorkersName,
					Phase:       report.PhaseTest,
					Run:         workers.Workers,
					Description: workers.WorkersDescription,
				},
				{
					Name:        mutants.MutantsName,
					Phase:       report.PhaseTest,
					Run:         mutants.Mutants,
					Description: mutants.MutantsDescription,
				},
				{
					Name:        admission_delta.AdmissionDeltaName,
					Phase:       report.PhaseTest,
					Run:         admission_delta.AdmissionDelta,
					Description: admission_delta.AdmissionDeltaDescription,
				},
				{
					Name:        adaptation.AdaptationName,
					Phase:       report.PhaseTest,
					Run:         adaptation.Adaptation,
					Description: adaptation.AdaptationDescription,
				},
				// LightTests sits after every quick step, so what a change can be told in seconds comes first, and a
				// merge skips it for Tests, which runs the same tests.
				{
					Name:        whole_suite.LightTestsName,
					Phase:       report.PhaseTest,
					Run:         whole_suite.LightTests(whole_suite.Block),
					Description: whole_suite.LightTestsDescription,
				},
				// Products and Tests are the suite in two steps, one right after the other and last, so a change any
				// quicker step fails never builds a product: Products is a Test step too, since the library would run a
				// Build one before every Check. Tests refuses the run when Products handed it nothing.
				{
					Name:        whole_suite.ProductsName,
					Phase:       report.PhaseTest,
					Run:         suite.Products,
					Description: whole_suite.ProductsDescription,
				},
				{
					Name:        whole_suite.TestsName,
					Phase:       report.PhaseTest,
					Run:         suite.Tests,
					Description: whole_suite.TestsDescription,
				},
			},
			// The door's DarwinVet asks for no module fetched (run.py's --fast-check-darwin-vet), and Darwin reads the
			// records the runner lays outside the tree.
			Flags: []steward.Flag{darwin.OfflineFlag, darwin.RecordsFlag},
		},
		// generate writes what each answers; verify's Generated step, the library's, judges each (generators.go).
		Generators: generators,
		Commands:   projectCommands(realProjectCommandTools),
		// The release workflow's two stages around go/release/build.sh (release.go).
		Release: releaseCommand(),
	}, nil
}

// toolchainsOf reads the Go toolchain a go.mod builds with: its toolchain line when it has one, and otherwise its go
// line, since that is the version the go command then selects. The version is spelled without its go prefix, as
// `go env GOVERSION` reports it once that prefix is taken off.
func toolchainsOf(goModule []byte) (map[string]string, error) {
	var language string
	var toolchain string
	for line := range bytes.Lines(goModule) {
		words := strings.Fields(string(line))
		if len(words) != 2 {
			continue
		}
		switch words[0] {
		case "go":
			language = words[1]
		case "toolchain":
			toolchain = strings.TrimPrefix(words[1], "go")
		}
	}
	switch {
	case toolchain != "":
		return map[string]string{"go": toolchain}, nil
	case language != "":
		return map[string]string{"go": language}, nil
	}
	return nil, fmt.Errorf("go.mod has neither a toolchain line nor a go line, so the Go it builds with can't be read")
}

func main() {
	environment := steward.FromProcess()
	suite := whole_suite.NewSuite(whole_suite.Block)
	project, projectError := projectAt(environment.WorkingDirectory, suite)
	if projectError != nil {
		// Without a project there is no command to begin, so the refusal is said as Run says one before Begin, with
		// the contract's exit code for Refused.
		// Ignored: exit 2 already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward: refused: %v\n", projectError)
		os.Exit(2)
	}
	os.Exit(suite.End(steward.Run(project, os.Args[1:], environment), environment.StandardError))
}
