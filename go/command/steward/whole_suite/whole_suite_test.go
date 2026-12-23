package whole_suite

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/whole_run_paths"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Each test builds a history of its own (gate_fixture): a repository whose base pins a submodule, libraries/inner,
// which pins one of its own, nested/deep, so the copy is held to both levels, and whose .git is the history the
// runner would lay, its submodules' repositories under its modules directory where git keeps them. The image is a
// block of the test's own whose environment.sh exports one variable, and the tree's go/setup/sandboxed-job.sh is a
// stand-in whose functions say what they would do, its sandboxed_repositories exiting 3 as the real one does on a gap
// when the tree holds a file named `GAP`. A test whose step runs the suite runs through gate_fixture.EachRunner:
// replaying what the real bash and go said, recorded in testdata/tool_runs, and with `ADAMIC_STEWARD_REAL_TOOLS=1`
// running the machine's own, handed gate_fixture's GoVariables, so go builds the fixture's module from itself and
// fetches nothing.
// The step's copy runs the machine's git in both, so a test reads the tree it copied as the step asks for bash
// (watching). A test whose step should run no tool hands a runner that runs none.

// sandboxedJobStandIn is the fixture's go/setup/sandboxed-job.sh. It names the build cache in the job's `TMPDIR` as
// the real one does with no runner's scratch named. Its sandboxed_typescript_source refuses a copy already there that
// the variable doesn't name, as the real one does, so a script run twice over one tree meets it here too. Its
// sandboxed_products takes each package as the real one does,
// `./<path>` from the tree's root, a directory there, and refuses any other; with `ADAMIC_BUILD_OUTPUT_DIR` named it
// writes a product there and says so, as go/compiler/build_cache writes every product it makes to the output
// directory and only reads the cache.
const sandboxedJobStandIn = `export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/adamic-build"
sandboxed_repositories() {
	if [ -e GAP ]; then
		echo "GAP sandboxed: the fixture's tree names a gap" >&2
		exit 3
	fi
	echo "sandboxed-job: submodules at their pins"
}
sandboxed_typescript_source() {
	local copy="$TMPDIR/typescript-source"
	[ "${ADAMIC_TYPESCRIPT_SOURCE-}" != "$copy" ] || return 0
	if [ -e "$copy" ]; then
		echo "sandboxed-job: $copy is already there, and isn't ADAMIC_TYPESCRIPT_SOURCE" >&2
		return 1
	fi
	mkdir "$copy" && export ADAMIC_TYPESCRIPT_SOURCE="$copy" || return 1
	echo "sandboxed-job: the image's TypeScript source copied"
}
sandboxed_npm() { echo "sandboxed-job: npm installed offline in $# projects"; }
sandboxed_gate_inputs() { :; }
sandboxed_products() {
	local package
	for package in "$@"; do
		case "$package" in
			./*) [ -d "$package" ] || { echo "sandboxed-job: $package is no directory of the tree" >&2; return 1; } ;;
			*) echo "sandboxed-job: '$package' is no adamic package path" >&2; return 1 ;;
		esac
	done
	if [ -n "${ADAMIC_BUILD_OUTPUT_DIR-}" ]; then
		echo settled > "$ADAMIC_BUILD_OUTPUT_DIR/product" || return 1
		echo "sandboxed-job: a product written to $ADAMIC_BUILD_OUTPUT_DIR, $ADAMIC_BUILD_CACHE_DIR only read"
	fi
	echo "sandboxed-job: products settled for $*"
}
`

// cacheProgramStandIn is a Go cache program, as the runner's gocacheprog speaks Go's protocol
// (cmd/go/internal/cacheprog), handed its layer as its one argument: every get a miss, every put's body written to the
// layer under its OutputID, and what it served said on standard error as it ends, which go hands the suite's.
const cacheProgramStandIn = `import base64, json, os, sys
layer = sys.argv[1]
os.makedirs(layer, exist_ok=True)
served = {'get': 0, 'put': 0}
def answer(response):
    sys.stdout.write(json.dumps(response) + '\n')
    sys.stdout.flush()
answer({'ID': 0, 'KnownCommands': ['get', 'put', 'close']})
while True:
    line = sys.stdin.readline()
    if not line:
        break
    if not line.strip():
        continue
    request = json.loads(line)
    command = request.get('Command')
    if command == 'get':
        served['get'] += 1
        answer({'ID': request['ID'], 'Miss': True})
    elif command == 'put':
        served['put'] += 1
        body = b''
        if request.get('BodySize', 0) > 0:
            encoded = ''
            while not encoded.strip():
                encoded = sys.stdin.readline()
            body = base64.b64decode(json.loads(encoded))
        path = os.path.join(layer, base64.b64decode(request['OutputID']).hex())
        with open(path, 'wb') as file:
            file.write(body)
        answer({'ID': request['ID'], 'DiskPath': path})
    elif command == 'close':
        answer({'ID': request['ID']})
        break
    else:
        answer({'ID': request['ID'], 'Err': 'unknown command'})
print('cacheprog: %d gets and %d puts' % (served['get'], served['put']), file=sys.stderr)
`

// layingCaches are the caches a test's runner lays: Go's layer and the program over it (cacheProgramStandIn), and the
// product cache's shared view and layer, each a directory of the test's own.
type layingCaches struct {
	goLayer        string
	goCacheProgram string
	productsShared string
	productsLayer  string
}

// layRunnerCaches makes a test's runner's caches: the cache program's file, then each directory, in that order, so a
// recorded run names each as it was recorded.
func layRunnerCaches(test *testing.T) layingCaches {
	test.Helper()
	program := filepath.Join(test.TempDir(), "cacheprog.py")
	if writeError := os.WriteFile(program, []byte(cacheProgramStandIn), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	caches := layingCaches{
		goLayer:        filepath.Join(test.TempDir(), "go-layer"),
		productsShared: filepath.Join(test.TempDir(), "products-shared"),
		productsLayer:  filepath.Join(test.TempDir(), "products-layer"),
	}
	caches.goCacheProgram = "python3 -I " + program + " " + caches.goLayer
	for _, directory := range []string{caches.goLayer, caches.productsShared, caches.productsLayer} {
		if makeError := os.Mkdir(directory, 0o755); makeError != nil {
			test.Fatal(makeError)
		}
	}
	return caches
}

// variables are the caches as the runner binds them in a job's environment.
func (caches layingCaches) variables() map[string]string {
	sharedVariable, layerVariable := cacheVariables(productCacheName)
	return map[string]string{
		goCacheVariable:        caches.goLayer,
		goCacheProgramVariable: caches.goCacheProgram,
		sharedVariable:         caches.productsShared,
		layerVariable:          caches.productsLayer,
	}
}

// lookup reads the caches' variables, as os.LookupEnv reads a job's, with no job's scratch named.
func (caches layingCaches) lookup(name string) (string, bool) {
	value, set := caches.variables()[name]
	return value, set
}

// judgedPath is the file whose bytes say which commit the copied tree is.
const judgedPath = "judged.txt"

// The fixture's submodules, by their paths from the tree's root.
const (
	innerPath = "libraries/inner"
	deepPath  = "libraries/inner/nested/deep"
)

// passingTests is the fixture's library's test file at the base: every test passes.
const passingTests = "package shape\n\nimport \"testing\"\n\n" +
	"func TestSidesAreFour(test *testing.T) {\n\tif Sides() != 4 {\n\t\ttest.Errorf(\"a square has %d sides\", " +
	"Sides())\n\t}\n}\n"

// failingTests is a test file with a test that fails, a test holding a subtest that fails beside one that passes, and
// a test that passes.
const failingTests = "package shape\n\nimport \"testing\"\n\n" +
	"func TestSidesAreFour(test *testing.T) {}\n\n" +
	"func TestSidesAreFive(test *testing.T) {\n\ttest.Errorf(\"a square has %d sides\", Sides())\n}\n\n" +
	"func TestEachCorner(test *testing.T) {\n" +
	"\ttest.Run(\"first\", func(test *testing.T) {})\n" +
	"\ttest.Run(\"second\", func(test *testing.T) { test.Error(\"the second corner is round\") })\n}\n"

// shapeSource is the fixture's library, its one function answering sides, which "four" keeps from building.
func shapeSource(sides string) string {
	return "package shape\n\n// Sides is how many sides a square has.\nfunc Sides() int { return " + sides + " }\n"
}

// setupPins is the fixture's go/setup/setup.sh: the lane tools' pins, as the tree's own spells them.
const setupPins = " wasiVersion=27\n wasmtimeVersion=38.0.3\nnodeVersion=v24.19.0\n"

// baseTree is the fixture's base, but for its submodule.
func baseTree() map[string]string {
	return map[string]string{
		"go.mod":                    "module standin\n\ngo 1.22\n",
		"go/setup/sandboxed-job.sh": sandboxedJobStandIn,
		setupScript:                 setupPins,
		whole_run_paths.ListPath:    `{ "wholeRunPaths": ["go/setup/sandboxed-job.sh", "go.mod"] }` + "\n",
		judgedPath:                  "base\n",
		"library/shape.go":          shapeSource("4"),
		"library/shape_test.go":     passingTests,
	}
}

// suiteFixture is a test's history and image: the repository whose .git is the history, its base, each submodule's
// pin by its path, the block holding the image, and the history as a runner names it, `standin.git`, a link to that
// .git in a directory of its own, where the list of main's landings is laid beside it. A list that can't be laid fails
// test.
type suiteFixture struct {
	test    *testing.T
	made    gate_fixture.Repository
	base    string
	pins    map[string]string
	block   string
	history string
}

// newSuiteFixture builds the deep repository, the inner one pinning it, and the history whose base pins the inner one,
// with every submodule's repository under its .git, and the image's block.
func newSuiteFixture(test *testing.T) suiteFixture {
	test.Helper()
	deep := gate_fixture.NewRepository(test)
	deepPin := deep.Commit(map[string]string{"deep.txt": "deep\n"})
	inner := gate_fixture.NewRepository(test)
	inner.Commit(map[string]string{"inner.txt": "inner\n"})
	inner.Git("-c", "protocol.file.allow=always", "submodule", "add", "--quiet", deep.Root, "nested/deep")
	innerPin := inner.Commit(nil)
	made := gate_fixture.NewRepository(test)
	made.Commit(baseTree())
	made.Git("-c", "protocol.file.allow=always", "submodule", "add", "--quiet", inner.Root, innerPath)
	made.Git("-c", "protocol.file.allow=always", "submodule", "update", "--init", "--recursive", "--quiet")
	base := made.Commit(nil)
	block := filepath.Join(test.TempDir(), "block")
	if makeError := os.Mkdir(block, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	layLaneTools(test, block, laneTools{
		sdk:      "27.0",
		wasmtime: "38.0.3",
		node:     "v24.19.0",
		inputs:   gateInputVariables(),
	})
	history := filepath.Join(filepath.Dir(block), "history", "standin"+historySuffix)
	if makeError := os.Mkdir(filepath.Dir(history), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if linkError := os.Symlink(filepath.Join(made.Root, ".git"), history); linkError != nil {
		test.Fatal(linkError)
	}
	return suiteFixture{
		test:    test,
		made:    made,
		base:    base,
		pins:    map[string]string{innerPath: innerPin, deepPath: deepPin},
		block:   block,
		history: history,
	}
}

// landingsText is a list of repository's landings, the tip first, as Loom's runner writes one.
func landingsText(repository string, landings []string) string {
	return fmt.Sprintf("main-landings/1 %s\ntip %s\noldest %s\nlanding %s\nend %d\n", repository, landings[0],
		landings[len(landings)-1], strings.Join(landings, "\nlanding "), len(landings))
}

// layLandings lays the list of main's landings beside fixture's history as Loom's runner does, main's tip the
// fixture's base.
func layLandings(fixture suiteFixture) {
	landings := strings.Fields(fixture.made.Git("rev-list", "--first-parent", fixture.base))
	path := strings.TrimSuffix(fixture.history, historySuffix) + landingsSuffix
	if writeError := os.WriteFile(path, []byte(landingsText("standin", landings)), 0o644); writeError != nil {
		fixture.test.Fatal(writeError)
	}
}

// laneTools are the lane tools a fixture's image holds, each "" for one it lacks: the WASI SDK's release, which lays
// its sysroot, and the versions wasmtime and node say; and the variables of the gate inputs it lays.
type laneTools struct {
	sdk      string
	wasmtime string
	node     string
	inputs   []string
}

// layLaneTools writes block's environment.sh and the lane tools it names: a WASI SDK whose `VERSION` file says the
// release, with its sysroot exported as `WASI_SYSROOT`, and wasmtime and node stand-ins first on its `PATH` that say
// their versions, and each gate input of tools' an empty directory under inputs/ its variable names. With no SDK it
// unsets `WASI_SYSROOT`, and it unsets each gate input it doesn't lay, so the box's own never stands in. It unsets
// `GOCACHEPROG`, as the image's own does through setup's env.sh. The paths are the block's own, found from the
// script's place, so a recorded run names none of them.
func layLaneTools(test *testing.T, block string, tools laneTools) {
	test.Helper()
	environment := "export WHOLE_SUITE_IMAGE=fixture\n" +
		"unset " + goCacheProgramVariable + "\n" +
		"block=$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\n" +
		"export PATH=\"$block/bin:$PATH\"\n"
	files := map[string]string{}
	if tools.sdk != "" {
		environment += "export " + wasiSysrootVariable + "=\"$block/wasi-sdk/share/wasi-sysroot\"\n"
		files["wasi-sdk/VERSION"] = tools.sdk + "\nwasi-libc: standin\n"
		files["wasi-sdk/share/wasi-sysroot/lib/.kept"] = ""
	} else {
		environment += "unset " + wasiSysrootVariable + "\n"
	}
	if tools.wasmtime != "" {
		files["bin/wasmtime"] = "#!/bin/sh\necho 'wasmtime " + tools.wasmtime + " (standin)'\n"
	}
	if tools.node != "" {
		files["bin/node"] = "#!/bin/sh\necho '" + tools.node + "'\n"
	}
	for _, variable := range gateInputVariables() {
		if !slices.Contains(tools.inputs, variable) {
			environment += "unset " + variable + "\n"
			continue
		}
		environment += "export " + variable + "=\"$block/inputs/" + variable + "\"\n"
		files["inputs/"+variable+"/.kept"] = ""
	}
	files[environmentScript] = environment
	for name, content := range files {
		path := filepath.Join(block, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(path), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := child_guard.WriteProgram(path, []byte(content)); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// passes is a step that judges and passes, so a run whose suite skipped still judged something and ends Passed, as
// verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// suiteSteps are suite's two steps as main lists them, Products then Tests.
func suiteSteps(suite *Suite) []steward.Step {
	return []steward.Step{
		{Name: ProductsName, Phase: report.PhaseTest, Run: suite.Products},
		{Name: TestsName, Phase: report.PhaseTest, Run: suite.Tests},
	}
}

// verifySuite runs Products and Tests, their image read from block and no job's scratch named, so their scratch goes in
// the machine's temporary directory, where a recorded run names it, then passes, over fixture's history as Loom's
// integrate road hands it (verifyOnTheRoad).
func verifySuite(
	fixture suiteFixture,
	block string,
	event report.RunReason,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	steps := suiteSteps(newSuite(block, noJobScratch, noKeys))
	return verifyOnTheRoad(fixture, steps, event, candidate, tools)
}

// verifyOnTheRoad runs steps and passes, over fixture's history as Loom's integrate road hands it: the event, the
// base, the candidate when one is given, and the history with main's landings beside it. Its tools run through tools.
func verifyOnTheRoad(
	fixture suiteFixture,
	steps []steward.Step,
	event report.RunReason,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	return verifyOnTheRoadWith(fixture, steps, event, candidate, tools, nil)
}

// verifyOnTheRoadWith is verifyOnTheRoad with own laid over the run's variables, as a runner sets what it lays.
func verifyOnTheRoadWith(
	fixture suiteFixture,
	steps []steward.Step,
	event report.RunReason,
	candidate string,
	tools *steward.ToolRunner,
	own map[string]string,
) gate_fixture.Verified {
	variables := gate_fixture.Integrating(gate_fixture.GoVariables(), fixture.base, candidate)
	if candidate == "" {
		delete(variables, steward.VariableChangeCommit)
	}
	variables[steward.VariableRunReason] = string(event)
	variables[steward.VariableGitRepository] = fixture.history
	layLandings(fixture)
	maps.Copy(variables, own)
	return fixture.made.VerifyGiven(append(steps, passes), variables, gate_fixture.Given{Tools: tools})
}

// seenTree is what a test read of the tree the step copied, as the step asked for bash: the tree's path, its judged
// file's bytes, and the commit each submodule's own repository is at, empty for one that is no repository.
type seenTree struct {
	tree   string
	judged string
	heads  map[string]string
}

// watching is tools with the tree the step copied read as the step asks for bash, before bash runs, and what was
// read, for the test to ask once the run has ended: the zero seenTree when bash was never asked.
func watching(test *testing.T, tools *steward.ToolRunner) (*steward.ToolRunner, func() seenTree) {
	seen := seenTree{}
	watched := *tools
	watched.Run = func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
		if filepath.Base(command.Path) == "bash" && len(command.Arguments) >= 5 {
			tree := command.Arguments[3]
			judged, readError := os.ReadFile(filepath.Join(tree, judgedPath))
			if readError != nil {
				test.Errorf("the copied tree holds no %s: %v", judgedPath, readError)
			}
			heads := map[string]string{}
			for _, submodule := range []string{innerPath, deepPath} {
				heads[submodule] = headOf(test, filepath.Join(tree, filepath.FromSlash(submodule)))
			}
			seen = seenTree{tree: tree, judged: string(judged), heads: heads}
		}
		return tools.Run(cancel, command)
	}
	return &watched, func() seenTree { return seen }
}

// headOf is the commit the repository of its own at directory is at, empty when directory holds no .git of its own,
// since git would answer for the repository around it.
func headOf(test *testing.T, directory string) string {
	test.Helper()
	if _, statError := os.Lstat(filepath.Join(directory, ".git")); statError != nil {
		return ""
	}
	output, headError := toolchain.GitCommandIn(directory, "rev-parse", "HEAD").Output()
	if headError != nil {
		test.Errorf("git rev-parse HEAD in %s: %v", directory, headError)
	}
	return strings.TrimSpace(string(output))
}

// noTools is a runner that runs nothing and fails the test when a step asks it to.
func noTools(test *testing.T) *steward.ToolRunner {
	return &steward.ToolRunner{
		Find: func(name string) (string, error) {
			test.Errorf("the step looked for %s, and should run no tool", name)
			return "", errors.New("no tool runs here")
		},
		Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
			test.Error("the step ran a tool, and should run none")
			return steward.ToolExit{Code: -1}, errors.New("no tool runs here")
		},
	}
}

// countsSaid is whether said holds the step's counts of its run once each: TestsEnded's tests by how each ended, none
// replayed, and the step's own line of the packages ok and `FAIL`.
func countsSaid(said string, passed int, failed int, skipped int, packagesOk int, packagesFailed int) bool {
	tests := fmt.Sprintf("Tests: %d passed, %d failed, %d skipped, 0 replayed in ", passed, failed, skipped)
	packages := fmt.Sprintf("Tests: %d packages ok and %d FAIL, at ", packagesOk, packagesFailed)
	return strings.Count(said, tests) == 1 && strings.Count(said, packages) == 1
}

// endedOf is how the Tests step ended in run, "" when it didn't.
func endedOf(run gate_fixture.Verified) string {
	return stepEndedOf(run, TestsName)
}

// stepEndedOf is how the step named name ended in run, "" when it didn't.
func stepEndedOf(run gate_fixture.Verified, name string) string {
	for _, ended := range run.StepsEnded {
		if ended.Name == name {
			return ended.Ended()
		}
	}
	return ""
}

// A merge whose tests pass passes, its suite run over the candidate's own tree, every submodule in it a repository of
// its own at the pin the commit above it holds, both levels down, so sandboxed_repositories keeps each as it is, and
// each package with tests handed to sandboxed_products as `./<path>` from the tree's root, and the run says what it
// took of the scratch's filesystem. Mutants: the copy stops at the tree's own submodules (nested/deep holds no
// repository); the packages named by their whole directories, as go list names them (the products don't settle).
func TestWholeSuitePassesAMergeWithEachSubmoduleAtItsPin(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		watched, seen := watching(test, tools)
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, watched)
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Tests Passed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		if seen().judged != "merge\n" {
			test.Errorf("the suite ran over a tree whose %s says %q, want the merge's", judgedPath, seen().judged)
		}
		for path, pin := range fixture.pins {
			if seen().heads[path] != pin {
				test.Errorf("the copied tree's %s is at %q, want a repository of its own at its pin %s", path,
					seen().heads[path], pin)
			}
		}
		if !strings.Contains(run.Said(), "sandboxed-job: products settled for ./library\n") {
			test.Errorf("the products weren't settled for ./library alone\n%s", run.Said())
		}
		if !countsSaid(run.Said(), 1, 0, 0, 1, 0) {
			test.Errorf("the run doesn't say the one test passed\n%s", run.Said())
		}
		lanes := "Products: suite: ADAMIC_GATE_UNCACHED=1 ADAMIC_TEST_WASI=1 ADAMIC_ORACLE_WASI=1 " +
			"ADAMIC_GATE_COHERE=1 " + OracleWasmtimeVariable + "=1 " + wasiSysrootVariable + "="
		if !strings.Contains(run.Said(), lanes) ||
			!strings.Contains(run.Said(), "/wasi-sdk/share/wasi-sysroot GOFLAGS=-buildvcs=false -trimpath") {
			test.Errorf("the suite didn't run with the gate's lanes on, the image's sysroot and the gate's go "+
				"flags\n%s", run.Said())
		}
		if !strings.Contains(run.Said(), "Tests: scratch used ") || !strings.Contains(run.Said(), " left, the least "+
			"left while it ran ") {
			test.Errorf("the run doesn't say what it took of the scratch's filesystem\n%s", run.Said())
		}
	})
}

// Each test that failed is a Finding naming its package and its test, a subtest by its whole name, with the command
// that runs it alone, and a test that failed only because its subtest did is no Finding of its own; the step's Failure
// lists them, and the counts hold every test's end. The step's output names each too, before anything it says of the
// packages' reads. Mutants: every failed test a Finding (TestEachCorner is one too); the output naming none; the reads
// said before the names.
func TestWholeSuiteNamesEachTestThatFailed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{"library/shape_test.go": failingTests})
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" {
			test.Fatalf("verify exited %d with %q, want 1 and Tests Failed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		var named []string
		for _, finding := range run.Findings {
			if finding.Rule != TestFailedRule || finding.File != nil {
				test.Errorf("a finding is %s, want a %s about no file", finding.Place(), TestFailedRule)
			}
			named = append(named, finding.Message)
		}
		slices.Sort(named)
		want := []string{
			"TestEachCorner/second failed in standin/library; run it alone with go test -run " +
				"'^TestEachCorner$/^second$' standin/library",
			"TestSidesAreFive failed in standin/library; run it alone with go test -run '^TestSidesAreFive$' " +
				"standin/library",
		}
		if !slices.Equal(named, want) {
			test.Errorf("the findings say\n%q\nwant\n%q", named, want)
		}
		if len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, "2 of Adamic's tests failed") {
			test.Errorf("the step's failures are %v, want the one naming the two tests\n%s", run.Failures,
				run.Said())
		}
		if !countsSaid(run.Said(), 2, 3, 0, 0, 1) {
			test.Errorf("the run doesn't count two passed and three failed, a test and its subtest each one\n%s",
				run.Said())
		}
		readsAt := strings.Index(run.StandardOutput, "Tests: reads: ")
		for _, says := range []string{
			"Tests: failed: standin/library TestEachCorner/second\n",
			"Tests: failed: standin/library TestSidesAreFive\n",
		} {
			if namedAt := strings.Index(run.StandardOutput, says); namedAt < 0 || readsAt < namedAt {
				test.Errorf("the output says %q at %d and its first read at %d, want both, the name first\n%s", says,
					namedAt, readsAt, run.Said())
			}
		}
	})
}

// failingOutsideTests are packages that each fail outside any test, by their files: one whose TestMain panics before
// any test runs, one whose test file declares a function with no body, which go vet passes and the test's build
// refuses, and one whose test starts a goroutine that panics while the test waits, so go says the panic under that
// test, which never ends. Each says words of its own, the ones its finding must carry.
var failingOutsideTests = map[string]string{
	"starts/starts.go": "package starts\n",
	"starts/starts_test.go": "package starts\n\nimport \"testing\"\n\n" +
		"func TestMain(m *testing.M) { panic(\"the fixture's TestMain panics before any test\") }\n\n" +
		"func TestStarts(test *testing.T) {}\n",
	"unbuilt/unbuilt.go": "package unbuilt\n",
	"unbuilt/unbuilt_test.go": "package unbuilt\n\nimport \"testing\"\n\nfunc bodiless() int\n\n" +
		"func TestBodiless(test *testing.T) { _ = bodiless() }\n",
	"crashes/crashes.go": "package crashes\n",
	"crashes/crashes_test.go": "package crashes\n\nimport \"testing\"\n\n" +
		"func TestCrashes(test *testing.T) {\n\ttest.Log(\"the test waits on a goroutine\")\n" +
		"\twaits := make(chan struct{})\n" +
		"\tgo func() { panic(\"a goroutine outside the fixture's test panics\") }()\n\t<-waits\n}\n",
}

// A package that fails outside any test is a Finding carrying its own words, what it said last under any test: a
// TestMain's panic, a test file's build error, and a panic go says under the test it interrupted, which never ends.
// Mutant: a package's failure holding only the lines said under no test (the crash's finding carries only go test's
// `FAIL` line).
func TestWholeSuiteFindingsSayWhyAPackageFailedOutsideAnyTest(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(failingOutsideTests)
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" {
			test.Fatalf("verify exited %d with %q, want 1 and Tests Failed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		said := map[string]string{}
		for _, finding := range run.Findings {
			if finding.Rule != PackageFailedRule || finding.File != nil {
				test.Errorf("a finding is %s, want a %s about no file: %s", finding.Place(), PackageFailedRule,
					finding.Message)
				continue
			}
			failed, _, _ := strings.Cut(finding.Message, " ")
			said[failed] = strings.Join(finding.Lines, "\n")
		}
		for packagePath, words := range map[string]string{
			"standin/starts":  "panic: the fixture's TestMain panics before any test",
			"standin/unbuilt": "missing function body",
			"standin/crashes": "panic: a goroutine outside the fixture's test panics",
		} {
			lines, found := said[packagePath]
			if !found {
				test.Errorf("no finding names %s\n%s", packagePath, run.Said())
				continue
			}
			if !strings.Contains(lines, words) {
				test.Errorf("%s's finding carries\n%s\nwithout %q", packagePath, lines, words)
			}
		}
		if len(said) != 3 {
			test.Errorf("the findings name %d packages, want the 3 that failed outside any test\n%s", len(said),
				run.Said())
		}
	})
}

// A fill judges main's tip, the base the runner names, and its suite runs over the base's tree, never the commit the
// checkout is at, which is the runner's lay of steward's build alone. Laid no verdicts cache, it says it compares
// nothing, and passes. Mutants: the commit read as the checkout's (Context's Candidate, the checkout's own commit with
// none named), which says later; a fill laid no cache saying nothing of it.
func TestWholeSuiteFillsFromTheBaseNotTheCheckout(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		fixture.made.Commit(map[string]string{judgedPath: "later\n"})
		watched, seen := watching(test, tools)
		run := verifySuite(fixture, fixture.block, report.RunReasonWarm, "", watched)
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Tests Passed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		if seen().judged != "base\n" {
			test.Errorf("the fill's suite ran over a tree whose %s says %q, want the base's", judgedPath,
				seen().judged)
		}
		comparesNothing := "Products: verdicts: this Warm compares nothing, since no verdicts cache is laid for it"
		if !strings.Contains(run.StandardOutput, comparesNothing) {
			test.Errorf("the fill doesn't say %q\n%s", comparesNothing, run.Said())
		}
	})
}

// With the runner's caches laid, the suite builds through them: go through the runner's cache program, which the
// image's environment.sh unsets and the script lays back beside `GOCACHE` as the runner set it, and the products read
// from the shared view and written to the layer, over the build cache sandboxed-job.sh names; the tests still run.
// Mutants: goCacheScript left out of setupStages (the program serves nothing, and the run doesn't say go's cache is
// the runner's); a `GOCACHE` of the step's own handed in place of the runner's (the run says the step's); the product
// cache's two arguments swapped (the product is written to the shared view).
func TestWholeSuiteBuildsThroughTheRunnersCaches(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		caches := layRunnerCaches(test)
		steps := suiteSteps(newSuite(fixture.block, caches.lookup, noKeys))
		run := verifyOnTheRoadWith(fixture, steps, report.RunReasonIntegrate, merge, tools, caches.variables())
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Tests Passed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		if !strings.Contains(run.StandardOutput, "Tests: 1 passed, 0 failed, 0 skipped") {
			test.Errorf("the run doesn't say its one test passed\n%s", run.Said())
		}
		// Read whole on the run's standard error, as the suite said them: the step's own output cuts a line at
		// report.TextBound characters, which these lines pass where the test's temporary directory is deep, as a
		// merge's suite's is.
		for _, said := range []string{
			"suite: go's cache is the runner's: GOCACHE=" + caches.goLayer + " GOCACHEPROG=" + caches.goCacheProgram +
				"\n",
			"suite: products are read from the runner's ADAMIC_BUILD_CACHE_DIR=" + caches.productsShared +
				" and written to its ADAMIC_BUILD_OUTPUT_DIR=" + caches.productsLayer + "\n",
			"sandboxed-job: a product written to " + caches.productsLayer + ", " + caches.productsShared +
				" only read\n",
		} {
			if !strings.Contains(run.StandardError, said) {
				test.Errorf("the suite doesn't say %q\n%s", said, run.Said())
			}
		}
		if !regexp.MustCompile(`(?m)^cacheprog: [0-9]+ gets and [1-9][0-9]* puts$`).MatchString(run.StandardError) {
			test.Errorf("the runner's cache program took no put of go's\n%s", run.Said())
		}
	})
}

// A box with no image holds the run NotNow before anything is copied or run, since the suite runs in the image's
// toolchain and caches and a box that holds it can judge the same run. Mutant: the image not asked for (the step
// runs bash, which this runner refuses).
func TestWholeSuiteIsNotNowOnABoxWithoutTheImage(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	missing := filepath.Join(test.TempDir(), "no-image")
	run := verifySuite(fixture, missing, report.RunReasonIntegrate, merge, noTools(test))
	if run.ExitCode != 75 || !strings.Contains(run.Said(), missing) {
		test.Errorf("verify exited %d, want 75 naming the image it lacks, %s\n%s", run.ExitCode, missing,
			run.Said())
	}
}

// The two steps leave nothing behind: the scratch Products made in the machine's temporary directory, its scratch root
// with no job's scratch named, read from the tree Tests handed bash, is gone after the run. Mutant: the scratch left in
// place, and it is there after.
func TestWholeSuiteLeavesNothingBehind(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		watched, seen := watching(test, tools)
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, watched)
		if run.ExitCode != 0 || seen().tree == "" {
			test.Fatalf("verify exited %d having copied %q, want 0 and a tree copied\n%s", run.ExitCode,
				seen().tree, run.Said())
		}
		scratch := filepath.Dir(seen().tree)
		if filepath.Dir(scratch) != filepath.Clean(os.TempDir()) ||
			!strings.HasPrefix(filepath.Base(scratch), scratchPrefix) {
			test.Fatalf("the tree was copied into %s, want a %s* directory in %s", scratch, scratchPrefix,
				os.TempDir())
		}
		if _, statError := os.Lstat(scratch); !errors.Is(statError, fs.ErrNotExist) {
			test.Errorf("the scratch %s is still there after the run (%v)", scratch, statError)
		}
	})
}

// A run that judges no integration, a Local or an Integrated, skips both steps for the same reason and runs nothing,
// history or none; an
// Integrate, a Preview or a Warm with no history laid is refused, exit 2, naming the history the integrate road must
// lay, and runs nothing, since a skip would let it pass with no test run. Mutants: a Local judged as a warm (it runs
// bash); the old skip of a run with no history put back (the merge exits 0); the history not asked for (the merge runs
// bash).
func TestWholeSuiteSkipsARunItDoesntJudgeAndRefusesOneWithNoHistory(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	for _, row := range []struct {
		name      string
		event     report.RunReason
		candidate string
		history   bool
		exitCode  int
	}{
		{"an ask", report.RunReasonLocal, "", true, 0},
		{"a push", report.RunReasonIntegrated, "", false, 0},
		{"a merge with no history", report.RunReasonIntegrate, merge, false, 2},
		{"a proof with no history", report.RunReasonPreview, merge, false, 2},
		{"a fill with no history", report.RunReasonWarm, "", false, 2},
	} {
		variables := gate_fixture.Integrating(gate_fixture.GoVariables(), fixture.base, row.candidate)
		if row.candidate == "" {
			delete(variables, steward.VariableChangeCommit)
		}
		variables[steward.VariableRunReason] = string(row.event)
		if row.history {
			variables[steward.VariableGitRepository] = filepath.Join(fixture.made.Root, ".git")
		}
		steps := append(suiteSteps(NewSuite(fixture.block)), passes)
		run := fixture.made.VerifyGiven(steps, variables, gate_fixture.Given{Tools: noTools(test)})
		if row.exitCode == 0 && (run.ExitCode != 0 || !strings.HasPrefix(endedOf(run), TestsName+" Skipped")) {
			test.Errorf("%s exited %d with %q, want 0 and Tests Skipped\n%s", row.name, run.ExitCode,
				endedOf(run), run.Said())
		}
		products := stepEndedOf(run, ProductsName)
		if row.exitCode == 0 && ProductsName+strings.TrimPrefix(endedOf(run), TestsName) != products {
			test.Errorf("%s ended with %q and %q, want both skipped for the same reason\n%s", row.name, products,
				endedOf(run), run.Said())
		}
		lacks := "must lay " + steward.VariableGitRepository + " for it"
		if row.exitCode == 2 && (run.ExitCode != 2 || !strings.Contains(run.Said(), lacks)) {
			test.Errorf("%s exited %d, want 2 refused saying it %s\n%s", row.name, run.ExitCode, lacks, run.Said())
		}
	}
}

// A tree the box's lay left a gap in, which sandboxed_repositories ends with 3, holds the run NotNow, since the gap is
// the box's and a box that lays the tree whole can judge it. Mutant: exit 3 read as go test's own (the run fails).
func TestWholeSuiteHoldsAGapInTheBoxsLay(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{"GAP": "the lay left a submodule out\n"})
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 75 || !strings.Contains(run.Said(), "GAP sandboxed") {
			test.Errorf("verify exited %d, want 75 saying the gap\n%s", run.ExitCode, run.Said())
		}
	})
}

// A candidate that doesn't build fails the step at its build, in go's own words, and runs no test. Mutant: the
// build's exit read as go test's own (the failure says go test exited 93).
func TestWholeSuiteFailsACandidateThatDoesntBuild(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{"library/shape.go": shapeSource(`"four"`)})
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 1 || len(run.Failures) != 1 ||
			!strings.HasPrefix(run.Failures[0].Message, "it doesn't build at "+merge) {
			test.Errorf("verify exited %d with failures %v, want 1 and the one saying it doesn't build\n%s",
				run.ExitCode, run.Failures, run.Said())
		}
	})
}

// go test's events are read a line at a time however they are written: each test's end counted, a subtest and the
// test holding it each one, a test failed only through its subtest two levels down no failure of its own, and a
// package that failed in its build, with no test failing, a failure of the package's own holding its build's last
// lines. Mutants: the parent's mark never read (TestA/b is a failure too); a package's failure always kept (s/held is
// a failure beside its test).
func TestWholeSuiteEventsReadEachFailureOnce(test *testing.T) {
	test.Parallel()
	stream := strings.Join([]string{
		`{"Action":"run","Package":"s/held","Test":"TestA"}`,
		`{"Action":"output","Package":"s/held","Test":"TestA/b/c","Output":"=== RUN   TestA/b/c\n"}`,
		`{"Action":"output","Package":"s/held","Test":"TestA/b/c","Output":"    held_test.go:9: c failed\n"}`,
		`{"Action":"fail","Package":"s/held","Test":"TestA/b/c"}`,
		`{"Action":"fail","Package":"s/held","Test":"TestA/b"}`,
		`{"Action":"pass","Package":"s/held","Test":"TestA/beside"}`,
		`{"Action":"fail","Package":"s/held","Test":"TestA"}`,
		`{"Action":"skip","Package":"s/held","Test":"TestLater"}`,
		`{"Action":"fail","Package":"s/held"}`,
		`{"ImportPath":"s/broken [s/broken.test]","Action":"build-output","Output":"broken.go:3:1: syntax error\n"}`,
		`{"Action":"fail","Package":"s/broken"}`,
		"not an event at all",
	}, "\n") + "\n"
	events := &suiteEvents{}
	for start := 0; start < len(stream); start += 7 {
		// Ignored: suiteEvents' Write never fails.
		_, _ = events.Write([]byte(stream[start:min(start+7, len(stream))]))
	}
	events.flush()
	var places []string
	for _, failed := range events.failures {
		places = append(places, failed.place())
	}
	if want := []string{"s/held TestA/b/c", "s/broken"}; !slices.Equal(places, want) {
		test.Fatalf("the failures are %q, want %q", places, want)
	}
	if events.passed != 1 || events.failed != 3 || events.skipped != 1 {
		test.Errorf("counted %d passed, %d failed and %d skipped, want 1, 3 and 1", events.passed, events.failed,
			events.skipped)
	}
	if events.packagesPassed != 0 || events.packagesFailed != 2 {
		test.Errorf("counted %d packages ok and %d FAIL, want 0 and 2", events.packagesPassed, events.packagesFailed)
	}
	if want := []string{"    held_test.go:9: c failed"}; !slices.Equal(events.failures[0].lines, want) {
		test.Errorf("TestA/b/c kept %q, want %q", events.failures[0].lines, want)
	}
	if want := []string{"broken.go:3:1: syntax error"}; !slices.Equal(events.failures[1].lines, want) {
		test.Errorf("s/broken kept %q, want %q", events.failures[1].lines, want)
	}
	if !slices.Equal(events.said, []string{"not an event at all"}) {
		test.Errorf("the lines that weren't events are %q", events.said)
	}
}

// A package that fails outside any test keeps the last lines it said under any of its tests, its own and its build's,
// in the order go wrote them, since a crash is said under the test go last named, and that test never ends; a package
// that ends holds none. Mutant: a package's failure holding only the lines said under no test (s/crashed keeps only
// its `FAIL` line).
func TestWholeSuiteEventsKeepWhatAPackageSaidUnderATestThatNeverEnded(test *testing.T) {
	test.Parallel()
	stream := strings.Join([]string{
		`{"Action":"run","Package":"s/crashed","Test":"TestWaits"}`,
		`{"Action":"output","Package":"s/crashed","Test":"TestWaits","Output":"=== RUN   TestWaits\n"}`,
		`{"Action":"output","Package":"s/crashed","Test":"TestWaits","Output":"    crashed_test.go:5: waiting\n"}`,
		`{"Action":"output","Package":"s/passed","Output":"ok  \ts/passed\t0.1s\n"}`,
		`{"Action":"pass","Package":"s/passed"}`,
		`{"Action":"output","Package":"s/crashed","Test":"TestWaits","Output":"panic: a goroutine panics\n"}`,
		`{"Action":"output","Package":"s/crashed","Output":"FAIL\ts/crashed\t255.5s\n"}`,
		`{"Action":"fail","Package":"s/crashed"}`,
	}, "\n") + "\n"
	events := &suiteEvents{}
	// Ignored: suiteEvents' Write never fails.
	_, _ = events.Write([]byte(stream))
	events.flush()
	if len(events.failures) != 1 || events.failures[0].place() != "s/crashed" {
		test.Fatalf("the failures are %v, want s/crashed's alone", events.failures)
	}
	want := []string{"    crashed_test.go:5: waiting", "panic: a goroutine panics", "FAIL\ts/crashed\t255.5s"}
	if !slices.Equal(events.failures[0].lines, want) {
		test.Errorf("s/crashed kept %q, want %q", events.failures[0].lines, want)
	}
	if len(events.packageLines) != 0 {
		test.Errorf("the packages that ended still hold lines: %q", events.packageLines)
	}
}
