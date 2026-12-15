package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/a_check"
	"github.com/system-inc/adamic/go/command/steward/adaptation"
	"github.com/system-inc/adamic/go/command/steward/admission_delta"
	"github.com/system-inc/adamic/go/command/steward/catalog"
	"github.com/system-inc/adamic/go/command/steward/cohere_check"
	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/go_checks"
	"github.com/system-inc/adamic/go/command/steward/mutants"
	"github.com/system-inc/adamic/go/command/steward/whole_suite"
	"github.com/system-inc/adamic/go/command/steward/workers"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// conditionalSteps are the verify steps that run only for some changes, each listed only when the change gives it
// work, and Box and Tests, which no change of the line's gives work.
var conditionalSteps = []string{
	cohere_check.CohereCheckName,
	catalog.CheckScriptName,
	catalog.ApplyName,
	workers.WorkersName,
	a_check.ACheckName,
	darwin.DarwinName,
	mutants.MutantsName,
	admission_delta.AdmissionDeltaName,
	adaptation.AdaptationName,
	whole_suite.BoxName,
	whole_suite.TestsName,
}

// unitsTree is a base that gives each conditional step something to ask about: a go.mod for projectAt, executor rules
// for workers and darwin and an a-check exemption, the catalog's checker and an undo patch whose target is a Go file
// in a package.
var unitsTree = map[string]string{
	"go.mod": "module example.invalid/standin\n\ngo 1.27\n",
	reads_lines.ExecutorsPath: "workers         go/tests/workers/*\n" +
		"a-check-exempt  evidence/*.a\n" +
		"darwin          go/internal/apple/*\n",
	"go/command/steward/catalog/bugs/check.sh": "echo check\n",
	"go/command/steward/catalog/bugs/01-x.patch": "--- a/library/shape.go\n+++ b/library/shape.go\n" +
		"@@ -1 +1 @@\n-package shape\n+package x\n",
	"library/shape.go":                    "package shape\n",
	"go/tests/workers/compute/verify.mjs": "console.log('verify')\n",
	"README.md":                           "standin\n",
}

// askingEveryStep is a change to unitsTree that gives every conditional step work: a Go file cohere judges that is an
// undo patch's target, the catalog's checker, a workers script, a .a program outside every package, a darwin path, a
// declaration of mutants, a production Go file of the compiler, and an adapter's code.
var askingEveryStep = map[string]string{
	"go/internal/apple/apple.go":               "package apple\n",
	"programs/new.a":                           "console.log(\"new\");\n",
	"library/shape.go":                         "package shape\n\nconst moved = 1\n",
	"go/command/steward/catalog/bugs/check.sh": "echo checked\n",
	"go/tests/workers/compute/verify.mjs":      "console.log('verified')\n",
	"library/shape.mutants.md":                 "| Mutant | Patch | Red | Run |\n",
	"go/compiler/lower/lower.go":               "package lower\n",
	"adamic/language/adapt/10-x/adapt.cjs":     "module.exports = {};\n",
}

// listedUnits runs the units command with arguments and variables in root, failing the test unless it exits 0, and
// answers each line it printed, decoded as Loom's planner decodes it (planner/phases.go's phaseLine, its fields and
// no others), with the lines themselves.
func listedUnits(
	test *testing.T,
	root string,
	variables map[string]string,
	arguments ...string,
) (units []string, inputs map[string]gate.Inputs, printed []string) {
	test.Helper()
	ran := runCommand(root, variables, realProjectCommandTools, append([]string{unitsCommand}, arguments...)...)
	if !ran.isProjectCommand || ran.exitCode != 0 {
		test.Fatalf("units: project command %t, exit %d, want true and 0\n%s", ran.isProjectCommand, ran.exitCode,
			ran.standardError)
	}
	inputs = map[string]gate.Inputs{}
	for line := range strings.Lines(ran.standardOutput) {
		var planned struct {
			Unit   string `json:"unit"`
			Inputs struct {
				Packages  []string `json:"packages"`
				Paths     []string `json:"paths"`
				Names     []string `json:"names"`
				Note      string   `json:"note"`
				ReadsBase bool     `json:"readsBase"`
			} `json:"inputs"`
		}
		decoder := json.NewDecoder(bytes.NewReader([]byte(line)))
		decoder.DisallowUnknownFields()
		if decodeError := decoder.Decode(&planned); decodeError != nil || planned.Unit == "" {
			test.Fatalf("units printed %q, which the planner reads as no unit and its inputs: %v", line, decodeError)
		}
		if planned.Inputs.Packages == nil || planned.Inputs.Paths == nil {
			test.Errorf("units printed %q, whose packages or paths are null, not a list", line)
		}
		units = append(units, planned.Unit)
		inputs[planned.Unit] = gate.Inputs{
			Packages:  planned.Inputs.Packages,
			Paths:     planned.Inputs.Paths,
			ReadsBase: planned.Inputs.ReadsBase,
			Note:      planned.Inputs.Note,
		}
		printed = append(printed, strings.TrimSuffix(line, "\n"))
	}
	return units, inputs, printed
}

// verifyStepNames are the names of verify's steps for the tree at root, in verify's order.
func verifyStepNames(test *testing.T, root string) []string {
	test.Helper()
	project, projectError := projectAt(root)
	if projectError != nil {
		test.Fatal(projectError)
	}
	var names []string
	for _, step := range project.Verify.Steps {
		names = append(names, step.Name)
	}
	return names
}

// A change that gives every step work lists every verify step, in verify's order, each with the inputs it exports, and
// a step that exports none keyed on the whole tree.
func TestUnitsCommandListsEveryVerifyStepTheChangeAsks(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(unitsTree)
	candidate := repository.Commit(askingEveryStep)
	units, inputs, _ := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
	// Box and Tests run on Loom's integrate road alone, never on the line's runs, so no change lists them.
	want := slices.DeleteFunc(verifyStepNames(test, repository.Root), func(name string) bool {
		return name == whole_suite.BoxName || name == whole_suite.TestsName
	})
	if !slices.Equal(units, want) {
		test.Fatalf("units listed\n%v\nwant every verify step but %s and %s\n%v", units, whole_suite.BoxName,
			whole_suite.TestsName, want)
	}
	declared := map[string]gate.Inputs{
		go_checks.BuildName:                go_checks.BuildInputs,
		go_checks.VetName:                  go_checks.VetInputs,
		darwin.VetName:                     darwin.VetInputs,
		cohere_check.CohereCheckName:       cohere_check.CohereCheckInputs,
		catalog.CheckScriptName:            catalog.CheckScriptInputs,
		catalog.ApplyName:                  catalog.ApplyInputs,
		workers.WorkersName:                workers.WorkersInputs,
		a_check.ACheckName:                 a_check.ACheckInputs,
		darwin.DarwinName:                  darwin.DarwinInputs,
		admission_delta.AdmissionDeltaName: admission_delta.AdmissionDeltaInputs,
		mutants.MutantsName:                mutants.MutantsInputs,
		adaptation.AdaptationName:          adaptation.AdaptationInputs,
	}
	for _, unit := range units {
		want, isDeclared := declared[unit]
		if !isDeclared {
			if got := inputs[unit]; !slices.Equal(got.Paths, []string{"."}) || len(got.Packages) != 0 ||
				got.ReadsBase || got.Note == "" {
				test.Errorf("%s declares no inputs and was listed with %+v, want the whole tree and why", unit, got)
			}
			continue
		}
		if !reflect.DeepEqual(inputs[unit], want) {
			test.Errorf("%s was listed with %+v, want the inputs it exports, %+v", unit, inputs[unit], want)
		}
	}
}

// A change that gives a conditional step no work leaves it out, since its run would end Skipped, and lists every other
// verify step.
func TestUnitsCommandLeavesOutTheStepsTheChangeDoesntAsk(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(unitsTree)
	candidate := repository.Commit(map[string]string{"README.md": "standin, read\n"})
	units, _, _ := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
	want := slices.DeleteFunc(verifyStepNames(test, repository.Root), func(name string) bool {
		return slices.Contains(conditionalSteps, name)
	})
	if !slices.Equal(units, want) {
		test.Errorf("units listed\n%v\nwant every step that runs for any change\n%v", units, want)
	}
}

// A change that adds a .a program outside every package, which the base's exemptions don't name, lists ACheck, and
// one whose programs are a package's, exempt, or gone doesn't. Mutant: ACheck listed for every change, and the
// changes without such a program list it.
func TestUnitsCommandListsACheckForAProgramOutsideEveryPackage(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name    string
		files   map[string]string
		removed []string
		want    bool
	}{
		{name: "an unexempt program outside every package", files: map[string]string{
			"programs/new.a": "console.log(\"new\");\n",
		}, want: true},
		{name: "a program a package owns", files: map[string]string{"library/owned.a": "console.log(1);\n"}},
		{name: "a program the base exempts", files: map[string]string{"evidence/x.a": "console.log(2);\n"}},
		{name: "a deleted program", files: map[string]string{}, removed: []string{"programs/old.a"}},
	} {
		repository := gate_fixture.NewRepository(test)
		tree := map[string]string{"programs/old.a": "console.log(\"old\");\n"}
		for name, content := range unitsTree {
			tree[name] = content
		}
		base := repository.Commit(tree)
		candidate := repository.Commit(example.files, example.removed...)
		units, _, _ := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
		if got := slices.Contains(units, a_check.ACheckName); got != example.want {
			test.Errorf("%s: units listed %s %t, want %t: %v", example.name, a_check.ACheckName, got, example.want,
				units)
		}
	}
}

// A change touching a path the base's rules give to darwin, at either side, or executors.txt itself when its rules
// take a path from darwin, lists Darwin, and a change to no darwin path, executors.txt's among them when its rules keep
// darwin's paths, doesn't. Mutant: Darwin listed for every change, and the README's edit lists it.
func TestUnitsCommandListsDarwinForADarwinPath(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name    string
		files   map[string]string
		removed []string
		want    bool
	}{
		{
			name:  "a darwin path edited",
			files: map[string]string{"go/internal/apple/old.go": "package apple\n\nconst edited = 1\n"},
			want:  true,
		},
		{
			name:    "a darwin path deleted",
			files:   map[string]string{},
			removed: []string{"go/internal/apple/old.go"},
			want:    true,
		},
		{name: "the rules changed, keeping darwin's paths", files: map[string]string{
			reads_lines.ExecutorsPath: unitsTree[reads_lines.ExecutorsPath] + "inert           *.md\n",
		}},
		{name: "the rules changed, taking a darwin path", files: map[string]string{
			reads_lines.ExecutorsPath: "inert           go/internal/apple/old.go\n" +
				unitsTree[reads_lines.ExecutorsPath],
		}, want: true},
		{name: "no darwin path", files: map[string]string{"README.md": "standin, read\n"}},
	} {
		repository := gate_fixture.NewRepository(test)
		tree := map[string]string{"go/internal/apple/old.go": "package apple\n"}
		for name, content := range unitsTree {
			tree[name] = content
		}
		base := repository.Commit(tree)
		candidate := repository.Commit(example.files, example.removed...)
		units, _, _ := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
		if got := slices.Contains(units, darwin.DarwinName); got != example.want {
			test.Errorf("%s: units listed %s %t, want %t: %v", example.name, darwin.DarwinName, got, example.want,
				units)
		}
	}
}

// The Catalog step's line is the planner's line byte for byte, so a change to what the step declares it reads is seen
// here, as it moves the key Loom plans it under.
func TestUnitsCommandPrintsTheCatalogLineThePlannerParses(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(unitsTree)
	candidate := repository.Commit(askingEveryStep)
	_, _, printed := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
	want := `{"unit":"Catalog","inputs":{"packages":[],"paths":["go/command/steward/catalog/bugs/check.sh"],"readsBase":false}}`
	if !slices.Contains(printed, want) {
		test.Errorf("units printed\n%s\nwith no line\n%s", strings.Join(printed, "\n"), want)
	}
}

// Build and Vet are keyed on the packages they hand go, never the whole tree, so a change to a document alone leaves
// their keys: each line's packages are `./...`, which the planner's go list -deps expands at the checkout it
// keys, and no path. DarwinVet keys on the whole tree until it bounds its own. Mutants: Build keyed on the tree again
// (paths `.`); Vet's packages dropped.
func TestUnitsCommandKeysBuildAndVetOnTheirPackages(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(unitsTree)
	candidate := repository.Commit(map[string]string{"README.md": "standin, read\n"})
	_, inputs, printed := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
	for _, unit := range []string{go_checks.BuildName, go_checks.VetName} {
		want := `{"unit":"` + unit + `","inputs":{"packages":["./..."],"paths":[],"readsBase":false}}`
		if !slices.Contains(printed, want) {
			test.Errorf("units printed\n%s\nwith no line\n%s", strings.Join(printed, "\n"), want)
		}
	}
	if got := inputs[darwin.VetName]; !slices.Equal(got.Paths, []string{"."}) {
		test.Errorf("%s was listed with %+v, want the whole tree until it bounds its own", darwin.VetName, got)
	}
}

// With no flags the change is `STEWARD_BASE` against `STEWARD_CANDIDATE`, or against the checkout's `HEAD`, and
// lists what the flags list.
func TestUnitsCommandReadsTheChangeFromTheRunnersVariables(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(unitsTree)
	candidate := repository.Commit(askingEveryStep)
	_, _, flagged := listedUnits(test, repository.Root, map[string]string{}, "--base", base, "--sha", candidate)
	_, _, named := listedUnits(test, repository.Root, map[string]string{
		steward.VariableBase:      base,
		steward.VariableCandidate: candidate,
	})
	_, _, headed := listedUnits(test, repository.Root, map[string]string{steward.VariableBase: base})
	if !slices.Equal(named, flagged) || !slices.Equal(headed, flagged) {
		test.Errorf("units listed\n%v\nfrom the variables and\n%v\nfrom HEAD, want what the flags list\n%v", named,
			headed, flagged)
	}
}

// A change the command can't list is refused with the contract's code for Refused, naming why: no base, a revision that
// names no commit, an argument it doesn't take, and a base whose executor rules don't parse, which keeps Workers from
// saying whether the change gives it work.
func TestUnitsCommandRefusesAChangeItCantList(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(unitsTree)
	repository.Commit(askingEveryStep)
	broken := gate_fixture.NewRepository(test)
	brokenTree := map[string]string{}
	for name, content := range unitsTree {
		brokenTree[name] = content
	}
	brokenTree[reads_lines.ExecutorsPath] = "workers\n"
	brokenBase := broken.Commit(brokenTree)
	broken.Commit(askingEveryStep)
	for _, example := range []struct {
		root      string
		arguments []string
		says      string
	}{
		{root: repository.Root, arguments: []string{}, says: "no --base was given and STEWARD_BASE is unset"},
		{root: repository.Root, arguments: []string{"--base", strings.Repeat("0", 40)}, says: "names no commit"},
		{root: repository.Root, arguments: []string{"--base", base, "--candidate", "HEAD"}, says: "-candidate"},
		{root: repository.Root, arguments: []string{"--base", base, "HEAD"}, says: "and was also given HEAD"},
		{root: repository.Root, arguments: []string{"--base", "--sha"}, says: "would read as an option"},
		// Darwin is the first step in verify's order whose question reads the base's executor rules.
		{root: broken.Root, arguments: []string{"--base", brokenBase}, says: "Darwin can't say"},
	} {
		ran := runCommand(example.root, map[string]string{}, realProjectCommandTools,
			append([]string{unitsCommand}, example.arguments...)...)
		if !ran.isProjectCommand || ran.exitCode != 2 || ran.standardOutput != "" {
			test.Errorf("%v: project command %t, exit %d, printed %q, want true, 2 and nothing", example.arguments,
				ran.isProjectCommand, ran.exitCode, ran.standardOutput)
		}
		if !strings.Contains(ran.standardError, example.says) {
			test.Errorf("%v: standard error says no %q\n%s", example.arguments, example.says, ran.standardError)
		}
	}
}

// Every name stepUnits holds is a verify step's, so a step renamed or removed can't leave its inputs or its question
// behind under a name nothing lists.
func TestUnitsCommandDeclaresOnlyVerifySteps(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(unitsTree)
	steps := verifyStepNames(test, repository.Root)
	for name, unit := range stepUnits {
		if !slices.Contains(steps, name) {
			test.Errorf("stepUnits holds %s, which is no verify step", name)
		}
		if (unit.asked != nil) != slices.Contains(conditionalSteps, name) {
			test.Errorf("stepUnits gives %s a question %t, want one only for a step that runs for some changes",
				name, unit.asked != nil)
		}
	}
}
