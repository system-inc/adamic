package darwin

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// Each test builds a tiny tree in a repository of its own (gate_fixture): a module that isn't Adamic, a compiler map
// naming one compiler for the leg, the leg's package, and that compiler's.

// standinModule is the fixture's go.mod: a module of its own whose go line no box's go is older than, so go never
// fetches a toolchain for it.
const standinModule = "module example.com/standin\n\ngo 1.21\n"

// standinCompilerMap names compiler/thing as the compiler the leg's tests build.
const standinCompilerMap = `{"version": 1, "packages": {"go/internal/apple": ["compiler/thing"], ` +
	`"go/internal/apple/generate": ["compiler/thing"], "other": ["compiler/elsewhere"]}, "launchers": {}}` + "\n"

// vetStep is DarwinVet as verify holds it, in the Check phase.
var vetStep = steward.Step{Name: VetName, Phase: report.PhaseCheck, Run: Vet, Description: VetDescription}

// darwinTree commits the fixture's tree with files laid over it, and is its repository.
func darwinTree(test *testing.T, files map[string]string, removed ...string) gate_fixture.Repository {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	tree := map[string]string{
		"go.mod":                     standinModule,
		compiler_census.MapPath:      standinCompilerMap,
		"go/internal/apple/apple.go": "package apple\n",
		"compiler/thing/thing.go":    "package thing\n",
	}
	maps.Copy(tree, files)
	for _, name := range removed {
		delete(tree, name)
	}
	made.Commit(tree)
	return made
}

// The packages the darwin vet compiles are the leg, the compilers the map names for it and each package below it, then
// the directory of every darwin-only file outside them, by its name or by a build line that names darwin either way,
// sorted: a darwin-only file inside the leg or a compiler adds nothing, and one in cohere, the upstream corpus or a
// testdata directory, or behind a build line whose word only holds darwin, is none. Mutants: the build-line search
// dropped, and ./tools/other and ./go/performance/apple are missing; the testdata filter dropped, and its directory is
// vetted.
func TestTheVetPatternsAreTheLegItsCompilersAndEachDarwinOnlyPackage(test *testing.T) {
	test.Parallel()
	made := darwinTree(test, map[string]string{
		"go/internal/apple/leaves_darwin_test.go":          "package apple\n",
		"go/internal/apple/generate/generate.go":           "//go:build darwin\n\npackage generate\n",
		"compiler/thing/key_darwin.go":                     "package thing\n",
		"go/performance/apple/run.go":                      "//go:build darwin && arm64\n\npackage apple\n",
		"go/tests/oracle/moves_darwin_test.go":             "package oracle\n",
		"go/tests/oracle/moves.go":                         "package oracle\n",
		"tools/other/other.go":                             "//go:build !darwin\n\npackage other\n",
		"tools/lookalike/lookalike.go":                     "//go:build notdarwin\n\npackage lookalike\n",
		"tools/cut/cut_darwin_amd64.go":                    "package cut\n",
		"root_darwin.go":                                   "package standin\n",
		"adamic/language/upstream/corpus/corpus_darwin.go": "package corpus\n",
		"cohere/kept/kept_darwin.go":                       "package kept\n",
		"go/tests/oracle/testdata/fixture_darwin.go":       "package fixture\n",
	})
	got, patternsError := vetPatterns(made.Root, gate.Change{Repository: made.Root}.Git(), "HEAD")
	if patternsError != nil {
		test.Fatal(patternsError)
	}
	want := []string{
		legPattern, "./compiler/thing",
		".", "./go/performance/apple", "./go/tests/oracle", "./tools/other",
	}
	if !slices.Equal(got, want) {
		test.Errorf("vetPatterns = %q, want %q", got, want)
	}
}

// The compiler map is the gate's own reading of the tree, so one that can't be read, isn't version 1, or names
// something that is no directory of the tree refuses the step, exit 2, and never vets a leg without its compilers.
// Mutant: a missing map read as no compilers, and the run goes on to vet.
func TestACompilerMapThatCantBeReadIsRefused(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name          string
		compilerMap   *string
		wantRefusedBy string
	}{
		{name: "no map", wantRefusedBy: "can't be read"},
		{name: "not JSON", compilerMap: new("{\n"), wantRefusedBy: "doesn't parse"},
		{name: "version 2", compilerMap: new(`{"version": 2, "packages": {}}`), wantRefusedBy: "isn't version 1"},
		{
			name:          "a dependency outside the tree",
			compilerMap:   new(`{"version": 1, "packages": {"go/internal/apple": ["../elsewhere"]}}`),
			wantRefusedBy: "is no directory of the tree",
		},
	} {
		files := map[string]string{}
		var removed []string
		if example.compilerMap == nil {
			removed = append(removed, compiler_census.MapPath)
		} else {
			files[compiler_census.MapPath] = *example.compilerMap
		}
		made := darwinTree(test, files, removed...)
		run := made.Verify([]steward.Step{vetStep}, gate_fixture.GoVariables())
		if run.ExitCode != 2 {
			test.Errorf("%s: verify exited %d, want 2\n%s", example.name, run.ExitCode, run.Said())
			continue
		}
		if !strings.Contains(run.StandardError, example.wantRefusedBy) {
			test.Errorf("%s: the refusal doesn't say %q\n%s", example.name, example.wantRefusedBy, run.Said())
		}
	}
}
