// Command steward is Adamic's own steward, built on the steward library: the standard commands a runner and a person
// run against this tree, each a list of steps the library orders, times and reports. Run it from the repository's root:
//
//	go run ./go/command/steward verify
//	go run ./go/command/steward generate
//	go run ./go/command/steward explain
//
// and verify as Loom's integrate kind asks for it, each flag naming the run its variables name (integrate_flags.go):
//
//	go run ./go/command/steward verify --merge <sha> --task <id>
//		a Land of Loom's merge, its whole suite run from the `STEWARD_HISTORY` the runner lays, refused without one
//	go run ./go/command/steward verify --proof <sha> --task <id>
//		a Proof of a test merge, the same
//	go run ./go/command/steward verify --fill --task <id>
//		a Fill of main's tip, `STEWARD_BASE`, the same
//
// and Adamic's own commands beside them, each printing a listing and judging nothing (project_commands.go):
//
//	go run ./go/command/steward closure
//		every pin a machine must hold, as JSON
//	go run ./go/command/steward renames [--base <sha>] [--candidate <sha>]
//		every line still naming a moved path
//	go run ./go/command/steward records [--base <sha>] [--candidate <sha>]
//		every file a public push could read as data
//	go run ./go/command/steward units [--base <sha>] [--sha <sha>]
//		the steps the change runs, with their inputs
//	go run ./go/command/steward darwin-paths [--base <sha>] [--sha <sha>]
//		the darwinPaths a darwin leg's record names
//	go run ./go/command/steward darwin-a-paths [--base <sha>] [--sha <sha>]
//		the .a files a darwin record's aCheck covers
//	go run ./go/command/steward compiler-dependencies
//		the compiler map every unit's key reads
//	go run ./go/command/steward unread
//		every file no step reads when it alone moves
//	go run ./go/command/steward copy-paths
//		every path an integrate job's runner copies
//
// and the census door's, which judge a submitted change and exit as run.py's door flags did (fast_check_commands.go):
//
//	go run ./go/command/steward fast-check --verdict <path> [--base <sha>] [--sha <sha>]
//		Plan's checks, with a verdict
//	go run ./go/command/steward fast-check-darwin-vet [--sha <sha>]
//		the darwin vet, offline
//
// and a mind's own commands with Loom: submit, which lands its branch as one commit on main's tip (submit.go);
// follow, which reads where a change stands and its newest run (follow.go); and prove, which asks Loom for a proof
// job running a script at a commit (prove.go):
//
//	go run ./go/command/steward submit --task <id> --title <title> [--branch <name>] [--parent <change>]
//		[--supersedes <change>] [--large <why it is one change>] [--dry-run]
//	go run ./go/command/steward follow <change>
//	go run ./go/command/steward prove --task <id> --title <what it proves> --script <path> [--at <commit>]
//		[--size H8|F16|F64] [--ceiling <45m>] [--keep <path>] [--dry-run]
//
// and the release workflow's, around go/release/build.sh's binaries (release.go): release-plan, which says the version
// a release of `HEAD` takes and whether anything shipped changed, and release's two stages, which stage the npm
// packages and the adamic shim from the binaries and publish them, every one or the one --publish names, and
// npm-served (npm_served.go), which waits until npm serves packages at a version:
//
//	go run ./go/command/steward release-plan
//	go run ./go/command/steward release --version <version> [--stage package|npm] [--publish <package>] [--dry-run]
//	go run ./go/command/steward npm-served --version <version> [--bound 10m] [--interval 15s] <package>...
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
// rather than reading a bare code, as ACheck reads adamic's typed platform stop.
func projectAt(root string) (steward.Project, error) {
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
			// scratch of its own, and every other step runs alone. A step whose tools run as the thing under test in
			// the run's work tree, which a group shares, says WritesOnlyItsScratch since those tools only read it: git
			// rev-parse and git status (gate.JudgedRoot, gate.TreeUnmoved), go vet, go list, and cohere --no-fix, whose
			// caches CohereCheck keeps in its scratch (cohere_check.CacheDirectoryFlag). git status may refresh the
			// work tree's own index, under git's lock and with no file of the tree moved, which every git beside it
			// reads safely.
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
					Name:                 planStep,
					Phase:                report.PhasePreflight,
					Run:                  checkPlan,
					Description:          plan.Description,
					Alongside:            true,
					WritesOnlyItsScratch: true,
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
				{
					Name:        "Generated",
					Phase:       report.PhaseCheck,
					Run:         checkGenerated,
					Description: checkGeneratedDescription,
				},
				// Vet, DarwinVet, Darwin and CohereCheck start once Generated has ended, so no generator writes the
				// work tree while they read it, and Vet stays after Build, whose compiles it reads from go's cache.
				// CohereCheck is a static check of the tree as they are, so it sits in their phase and runs beside
				// them.
				{
					Name:                 go_checks.VetName,
					Phase:                report.PhaseCheck,
					Run:                  go_checks.Vet,
					Description:          go_checks.VetDescription,
					Alongside:            true,
					WritesOnlyItsScratch: true,
				},
				{
					Name:                 darwin.VetName,
					Phase:                report.PhaseCheck,
					Run:                  darwin.Vet,
					Description:          darwin.VetDescription,
					Alongside:            true,
					WritesOnlyItsScratch: true,
				},
				{
					Name:                 darwin.DarwinName,
					Phase:                report.PhaseCheck,
					Run:                  darwin.Darwin,
					Description:          darwin.DarwinDescription,
					Alongside:            true,
					WritesOnlyItsScratch: true,
				},
				{
					Name:                 cohere_check.CohereCheckName,
					Phase:                report.PhaseCheck,
					Run:                  cohere_check.CohereCheck,
					Description:          cohere_check.CohereCheckDescription,
					Alongside:            true,
					WritesOnlyItsScratch: true,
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
				{
					Name:        whole_suite.TestsName,
					Phase:       report.PhaseTest,
					Run:         whole_suite.Tests(whole_suite.Block),
					Description: whole_suite.TestsDescription,
				},
			},
			// The door's DarwinVet asks for no module fetched (run.py's --fast-check-darwin-vet), Darwin reads the
			// records the runner lays outside the tree, and Loom's integrate kind names the run it asks for
			// (integrate_flags.go).
			Flags: append([]steward.Flag{darwin.OfflineFlag, darwin.RecordsFlag}, integrateFlags...),
		},
		Generate: &steward.Command{Steps: []steward.Step{
			{Name: "Generated", Phase: report.PhaseBuild, Run: generate, Description: generateDescription},
		}},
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
	exitCode, isProjectCommand := runProjectCommand(os.Args[1:], environment, realProjectCommandTools)
	if isProjectCommand {
		os.Exit(exitCode)
	}
	variables, integrateError := integrateVariables(os.Args[1:], environment.Variables)
	if integrateError != nil {
		// Said as Run says an argument it doesn't take, before Begin, with the contract's exit code for Refused.
		// Ignored: exit 2 already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward: refused: %v\n", integrateError)
		os.Exit(refusedExitCode)
	}
	environment.Variables = variables
	project, projectError := projectAt(environment.WorkingDirectory)
	if projectError != nil {
		// Without a project there is no command to begin, so the refusal is said as Run says one before Begin, with
		// the contract's exit code for Refused.
		// Ignored: exit 2 already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward: refused: %v\n", projectError)
		os.Exit(2)
	}
	os.Exit(steward.Run(project, os.Args[1:], environment))
}
