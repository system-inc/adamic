package whole_suite

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test runs Box over the history and image Tests' tests build (newSuiteFixture), its probes handed in, so a test
// plants each gap: a layout file of its own holding a kernel's mmap_rnd_bits, floors it sets for the scratch root, and
// a candidate whose go.mod names a module no offline cache holds. The scratch root is the machine's temporary directory
// unless a test names a job's scratch of its own, so a recorded run names the scratch as it was recorded. A test whose
// step runs go list runs through gate_fixture.EachRunner, as Tests' do.

// absentModule is a module, at its version, that no module cache holds.
const absentModule = "example.invalid/absent@v1.0.0"

// cohereStandIn is a cohere checkout at libraries/cohere, a module of its own whose command reads only the standard
// library, as the modules probe lists cohere's build.
var cohereStandIn = map[string]string{
	"libraries/cohere/go.mod":                 "module example.invalid/coherestandin\n\ngo 1.22\n",
	"libraries/cohere/command/cohere/main.go": "package main\n\nfunc main() {}\n",
}

// stewardStandIn is a module, at its version, that no module cache holds and the cohere of cohereNeedingStewardGo
// needs, as cohere's pin needed steward-go v0.9.1 on a box whose image lacked it (J-b2hnrht).
const stewardStandIn = "example.invalid/stewardstandin@v0.9.1"

// cohereNeedingStewardGo is a cohere checkout whose command imports stewardStandIn, its go.mod and go.sum naming it.
var cohereNeedingStewardGo = map[string]string{
	"libraries/cohere/go.mod": "module example.invalid/coherestandin\n\ngo 1.22\n\n" +
		"require example.invalid/stewardstandin v0.9.1\n",
	"libraries/cohere/go.sum": "example.invalid/stewardstandin v0.9.1 " +
		"h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\nexample.invalid/stewardstandin v0.9.1/go.mod " +
		"h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n",
	"libraries/cohere/command/cohere/main.go": "package main\n\nimport _ \"example.invalid/stewardstandin\"\n\n" +
		"func main() {}\n",
}

// absentRequired is a candidate requiring absentModule: its go.mod, its go.sum and a package importing it, so go list
// must load it.
var absentRequired = map[string]string{
	"go.mod": "module standin\n\ngo 1.22\n\nrequire example.invalid/absent v1.0.0\n",
	"go.sum": "example.invalid/absent v1.0.0 h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n" +
		"example.invalid/absent v1.0.0/go.mod h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n",
	"library/absent.go": "package shape\n\nimport _ \"example.invalid/absent\"\n",
}

// goodProbes are probes of a box with no gap: a linux/amd64 kernel whose own layout is the most ThreadSanitizer
// starts under, sysctl files and a kernel configuration the test's own and none of them there yet (layFiles lays
// them), and no job's scratch named, so the scratch root is the machine's temporary directory, with floors any
// directory meets.
func goodProbes(test *testing.T) boxProbes {
	test.Helper()
	layouts := test.TempDir()
	layout := filepath.Join(layouts, "mmap_rnd_bits")
	if writeError := os.WriteFile(layout, []byte("28\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return boxProbes{
		layoutPath:                layout,
		layoutSettingsDirectories: []string{filepath.Join(layouts, "etc"), filepath.Join(layouts, "usr")},
		layoutSettingsFile:        filepath.Join(layouts, "sysctl.conf"),
		kernelReleasePath:         filepath.Join(layouts, "osrelease"),
		kernelConfigDirectory:     filepath.Join(layouts, "boot"),
		layoutRead:                true,
		lookup:                    noJobScratch,
		inodesFloor:               1,
		bytesFloor:                1,
	}
}

// layFiles writes files, each by its path from the directory probes' layout sources sit in, and is that directory.
func layFiles(test *testing.T, probes boxProbes, files map[string]string) string {
	test.Helper()
	layouts := filepath.Dir(probes.layoutSettingsFile)
	for path, text := range files {
		written := filepath.Join(layouts, filepath.FromSlash(path))
		if makeError := os.MkdirAll(filepath.Dir(written), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(written, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return layouts
}

// withLayout is probes with its layout file holding bits.
func withLayout(test *testing.T, probes boxProbes, bits string) boxProbes {
	test.Helper()
	if writeError := os.WriteFile(probes.layoutPath, []byte(bits+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return probes
}

// withoutRoom is probes with floors no filesystem meets.
func withoutRoom(probes boxProbes) boxProbes {
	probes.inodesFloor = math.MaxUint64
	probes.bytesFloor = math.MaxUint64
	return probes
}

// verifyBox runs Box, its image read from block and the machine through probes, then passes, over fixture's history
// as Loom's integrate road hands it (verifyOnTheRoad).
func verifyBox(
	fixture suiteFixture,
	block string,
	probes boxProbes,
	event report.RunReason,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	step := steward.Step{
		Name:  BoxName,
		Phase: report.PhasePreflight,
		Run:   func(stepContext *steward.Context) error { return proveBox(stepContext, block, probes) },
	}
	return verifyOnTheRoad(fixture, []steward.Step{step}, event, candidate, tools)
}

// heldNaming fails the test unless run ended NotNow, exit 75, with the Box step's reason naming count gaps and saying
// each of fixes.
func heldNaming(test *testing.T, run gate_fixture.Verified, count string, fixes ...string) {
	test.Helper()
	ended := stepEndedOf(run, BoxName)
	if run.ExitCode != 75 || !strings.Contains(run.Said(), count) {
		test.Fatalf("verify exited %d with %q, want 75 naming %s\n%s", run.ExitCode, ended, count, run.Said())
	}
	for _, fix := range fixes {
		if !strings.Contains(run.Said(), fix) {
			test.Errorf("the hold doesn't say %q\n%s", fix, run.Said())
		}
	}
}

// A box that holds the image, a layout ThreadSanitizer starts under, room above both floors and every module the
// merge and its cohere's build name passes, saying each probe, and leaves no scratch behind. Mutants: the layout read
// as a gap at 28 (the box is held); cohere's build never listed (the run doesn't say it).
func TestBoxStepPassesAGoodBox(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merged := maps.Clone(cohereStandIn)
		merged[judgedPath] = "merge\n"
		merge := fixture.made.Commit(merged)
		watched, seen := watching(test, tools)
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunReasonIntegrate, merge, watched)
		if run.ExitCode != 0 || stepEndedOf(run, BoxName) != BoxName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Box Passed\n%s", run.ExitCode,
				stepEndedOf(run, BoxName), run.Said())
		}
		for _, said := range []string{
			"Box: image: " + filepath.Join(fixture.block, environmentScript) + " is there",
			"Box: ThreadSanitizer layout: vm.mmap_rnd_bits is 28, read from ",
			"Box: headroom: ",
			"Box: modules: go list loaded every module offline at " + merge,
			"Box: lanes: WASI SDK \"27.0\" at ",
			"\"wasmtime 38.0.3 (standin)\", node \"v24.19.0\"",
			"Box: gate inputs: ADAMIC_CYCLE_LEDGER_ROOT \"",
			"/inputs/ADAMIC_CYCLE_LEDGER_ROOT\", ADAMIC_CSS_FIXTURES \"",
			"the tree's packages and their tests, and cohere's build in libraries/cohere",
		} {
			if !strings.Contains(run.Said(), said) {
				test.Errorf("the run doesn't say %q\n%s", said, run.Said())
			}
		}
		if seen().judged != "merge\n" {
			test.Errorf("go list ran over a tree whose %s says %q, want the merge's", judgedPath, seen().judged)
		}
		scratch := filepath.Dir(seen().tree)
		if !strings.HasPrefix(filepath.Base(scratch), boxScratchPrefix) {
			test.Errorf("the tree was copied into %s, want a %s* directory", scratch, boxScratchPrefix)
		}
		if _, statError := os.Lstat(scratch); !errors.Is(statError, fs.ErrNotExist) {
			test.Errorf("the scratch %s is still there after the run (%v)", scratch, statError)
		}
	})
}

// With the runner's Go cache laid, Box's go list runs through it, as the suite's go does: the modules run is handed
// `GOCACHE` and `GOCACHEPROG` as the runner set them, since the image's environment.sh unsets the program and go list
// writes its module index to Go's cache. Mutant: the modules run handed no cache (it asks for two empty arguments).
func TestBoxStepListsThroughTheRunnersGoCache(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		caches := layRunnerCaches(test)
		probes := goodProbes(test)
		probes.lookup = caches.lookup
		handed := []string{}
		watched := *tools
		watched.Run = func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			if len(command.Arguments) >= 8 && command.Arguments[2] == "adamic-box" {
				handed = command.Arguments[6:]
			}
			return tools.Run(cancel, command)
		}
		step := steward.Step{
			Name:  BoxName,
			Phase: report.PhasePreflight,
			Run:   func(stepContext *steward.Context) error { return proveBox(stepContext, fixture.block, probes) },
		}
		run := verifyOnTheRoadWith(fixture, []steward.Step{step}, report.RunReasonIntegrate, merge, &watched,
			caches.variables())
		if run.ExitCode != 0 || stepEndedOf(run, BoxName) != BoxName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Box Passed\n%s", run.ExitCode,
				stepEndedOf(run, BoxName), run.Said())
		}
		if want := []string{caches.goLayer, caches.goCacheProgram}; !slices.Equal(handed, want) {
			test.Errorf("the modules run was handed the Go cache %q, want the runner's %q", handed, want)
		}
	})
}

// A box whose image lacks the lanes' tools at the tree's pins is held naming each: a WASI SDK of another release,
// a wasmtime and a node of other versions, and, on a second box, no `WASI_SYSROOT` at all. Mutants: the pins never
// read (the first box passes); the lanes probe never run (both pass).
func TestBoxStepHoldsABoxWithoutTheLanesToolsAtTheirPins(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		older := filepath.Join(test.TempDir(), "older")
		layLaneTools(test, older, laneTools{
			sdk:      "26.0",
			wasmtime: "37.0.0",
			node:     "v22.0.0",
			inputs:   gateInputVariables(),
		})
		run := verifyBox(fixture, older, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "3 gaps:", "the image's WASI SDK is \"26.0\", not the 27",
			"the image's wasmtime says \"wasmtime 37.0.0 (standin)\", not the 38.0.3",
			"the image's node is v22.0.0, not the v24.19.0")
		unset := filepath.Join(test.TempDir(), "unset")
		layLaneTools(test, unset, laneTools{wasmtime: "38.0.3", node: "v24.19.0", inputs: gateInputVariables()})
		run = verifyBox(fixture, unset, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "1 gap:", "sets no "+wasiSysrootVariable)
	})
}

// A box whose image lays neither gate input is held naming both and the tests that would skip, since the skip census
// would fail their skips as the change's; and one whose image names a gate input that is no directory is held naming
// it. Mutants: the gate inputs never read (both boxes pass); a named input never held to a directory (the second box
// passes).
func TestBoxStepHoldsABoxWithoutTheGateInputs(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		bare := filepath.Join(test.TempDir(), "bare")
		layLaneTools(test, bare, laneTools{sdk: "27.0", wasmtime: "38.0.3", node: "v24.19.0"})
		run := verifyBox(fixture, bare, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "2 gaps:",
			"sets no ADAMIC_CYCLE_LEDGER_ROOT, so go/compiler/lower/cycle_ledger's TestOriginalCycleLedger would skip",
			"sets no ADAMIC_CSS_FIXTURES, so go/tests/helpers/corpus_files' TestProvisionedPrettierFixtures would skip")
		emptied := filepath.Join(test.TempDir(), "emptied")
		layLaneTools(test, emptied, laneTools{
			sdk:      "27.0",
			wasmtime: "38.0.3",
			node:     "v24.19.0",
			inputs:   gateInputVariables(),
		})
		if removeError := os.RemoveAll(filepath.Join(emptied, "inputs", "ADAMIC_CSS_FIXTURES")); removeError != nil {
			test.Fatal(removeError)
		}
		run = verifyBox(fixture, emptied, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "1 gap:", "the image's ADAMIC_CSS_FIXTURES, ", "/inputs/ADAMIC_CSS_FIXTURES, is no "+
			"directory, so go/tests/helpers/corpus_files' TestProvisionedPrettierFixtures can't read it")
	})
}

// A box with no image is held naming the image it lacks, and its modules aren't read, since go list runs in the
// image; with ThreadSanitizer's layout and the room short too, the one hold names all four gaps. Mutant: the image's
// gap answered at once (the hold names one gap).
func TestBoxStepHoldsABoxWithNoImage(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	missing := filepath.Join(test.TempDir(), "no-image")
	image := filepath.Join(missing, environmentScript)
	run := verifyBox(fixture, missing, goodProbes(test), report.RunReasonIntegrate, merge, noTools(test))
	heldNaming(test, run, "1 gap:", "this box holds no image at "+image,
		"Box: modules: not read, since go list runs in the image this box lacks",
		"Box: lanes: not read, since the lanes' tools and the gate inputs are the image's")
	short := withoutRoom(withLayout(test, goodProbes(test), "32"))
	run = verifyBox(fixture, missing, short, report.RunReasonIntegrate, merge, noTools(test))
	heldNaming(test, run, "4 gaps:", "this box holds no image at "+image, "set vm.mmap_rnd_bits=28",
		"free inodes, fewer than", "free, less than")
}

// A kernel whose mmap_rnd_bits is above what ThreadSanitizer starts under holds the run naming the setting that
// fixes it. Mutant: the layout never read (the run passes).
func TestBoxStepHoldsALayoutThreadSanitizerRefuses(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		probes := withLayout(test, goodProbes(test), "32")
		run := verifyBox(fixture, fixture.block, probes, report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "1 gap:", "vm.mmap_rnd_bits is 32, read from "+probes.layoutPath+", above the 28 "+
			"ThreadSanitizer starts under",
			"set vm.mmap_rnd_bits=28, as Golem's /etc/sysctl.d/60-loom-tsan.conf does")
	})
}

// A kernel whose mmap_rnd_bits the job can't read, as no job's user can where the kernel keeps it root's alone, is
// read from the sysctl files in systemd-sysctl's order, the last setting winning: a drop-in of /etc's taking the place
// of one of the same name in a later directory, the files in the order of their names, then sysctl.conf. With no file
// setting it, the kernel's built-in default is read from its build configuration; and the kernel's own value, when
// it reads, comes before both. Each run is on a box with no image, so it runs no tool, and its hold counts the
// image's gap beside the layout's. Mutants: the highest setting taken (the first row holds 32); a later directory's
// file read over /etc's (the first row holds 40); the kernel's default matched by its prefix (the default rows read
// _MIN's 28, and the one above isn't held); the files read before the kernel's own value (the last row holds).
func TestBoxStepReadsTheLayoutFromEachSourceInTurn(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	missing := filepath.Join(test.TempDir(), "no-image")
	dropIns := map[string]string{
		"usr/10-first.conf":  "# vm.mmap_rnd_bits = 40\n-vm/mmap_rnd_bits=32\n",
		"usr/60-shadow.conf": "vm.mmap_rnd_bits = 40\n",
		"etc/60-shadow.conf": "kernel.randomize_va_space = 2\nvm.mmap_rnd_bits = 28\n",
	}
	for _, row := range []struct {
		name     string
		files    map[string]string
		kernel   bool
		gaps     string
		readFrom string
	}{
		{"the drop-ins", dropIns, false, "1 gap:", "etc/60-shadow.conf, at most 28"},
		{"sysctl.conf last", map[string]string{"sysctl.conf": "vm.mmap_rnd_bits=32\n"}, false, "2 gaps:",
			"sysctl.conf, above the 28"},
		{"the kernel's default above", map[string]string{
			"osrelease": "6.8.0-test\n",
			"boot/config-6.8.0-test": "CONFIG_ARCH_MMAP_RND_BITS_MIN=28\nCONFIG_ARCH_MMAP_RND_BITS=32\n" +
				"CONFIG_ARCH_MMAP_RND_BITS_MAX=32\n",
		}, false, "2 gaps:", "boot/config-6.8.0-test's CONFIG_ARCH_MMAP_RND_BITS, the kernel's default, above"},
		{"the kernel's default within", map[string]string{
			"osrelease": "6.8.0-test\n",
			"boot/config-6.8.0-test": "CONFIG_ARCH_MMAP_RND_BITS_MIN=28\nCONFIG_ARCH_MMAP_RND_BITS=28\n" +
				"CONFIG_ARCH_MMAP_RND_BITS_MAX=32\n",
		}, false, "1 gap:", "boot/config-6.8.0-test's CONFIG_ARCH_MMAP_RND_BITS, the kernel's default, at most 28"},
		{"the kernel's own value", map[string]string{"sysctl.conf": "vm.mmap_rnd_bits=32\n"}, true, "1 gap:",
			"mmap_rnd_bits, at most 28"},
	} {
		probes := goodProbes(test)
		if !row.kernel {
			probes.layoutPath = filepath.Join(test.TempDir(), "root-only")
		}
		layouts := layFiles(test, probes, row.files)
		run := verifyBox(fixture, missing, probes, report.RunReasonIntegrate, merge, noTools(test))
		heldNaming(test, run, row.gaps, "vm.mmap_rnd_bits is ")
		if want := "read from " + filepath.Join(layouts, row.readFrom); !row.kernel &&
			!strings.Contains(run.Said(), want) {
			test.Errorf("%s: the run doesn't say %q\n%s", row.name, want, run.Said())
		}
		if want := "read from " + probes.layoutPath + ", at most 28"; row.kernel &&
			!strings.Contains(run.Said(), want) {
			test.Errorf("%s: the run doesn't say %q\n%s", row.name, want, run.Said())
		}
	}
}

// A scratch with fewer free inodes and bytes than the floors holds the run naming both. Mutant: the floors compared
// the wrong way (the run passes).
func TestBoxStepHoldsABoxShortOfRoom(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		probes := withoutRoom(goodProbes(test))
		run := verifyBox(fixture, fixture.block, probes, report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "2 gaps:", filepath.Clean(os.TempDir())+", on ", "free inodes, fewer than",
			"free, less than")
	})
}

// A merge whose go.mod names a module the offline cache lacks holds the run naming the module at its version, since
// the cache is the box's and a box whose image holds it judges the merge. Mutant: every failure of go list read as
// the candidate's (the run fails).
func TestBoxStepHoldsAModuleTheOfflineCacheLacks(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(absentRequired)
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "1 gap:", "the image's offline module cache lacks "+absentModule)
	})
}

// A merge whose cohere's build needs a module the offline cache lacks holds the run naming it, though the tree's own
// packages load: CohereCheck builds that cohere, and a box whose image lacks the module refuses it there, as a rented
// box's lacked steward-go v0.9.1 (J-b2hnrht). Mutant: cohere's build never listed (the run passes).
func TestBoxStepHoldsAModuleCoheresBuildLacks(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(cohereNeedingStewardGo)
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "1 gap:", "the image's offline module cache lacks "+stewardStandIn)
	})
}

// A merge whose cohere go can't load for a reason of its own, a go.mod go can't parse, is refused, as CohereCheck
// refuses a cohere that won't build, since there would be no cohere to judge by. Mutant: cohere's failure read as the
// tree's (the run fails).
func TestBoxStepRefusesACohereGoListCantLoad(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		unparsed := maps.Clone(cohereStandIn)
		unparsed["libraries/cohere/go.mod"] = "module example.invalid/coherestandin\n\ngo 1.22\n\nunparsed\n"
		merge := fixture.made.Commit(unparsed)
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 2 || !strings.Contains(run.Said(), "cohere at "+merge+"'s pin in libraries/cohere "+
			"doesn't load") {
			test.Errorf("verify exited %d, want 2 refused naming cohere's load\n%s", run.ExitCode, run.Said())
		}
	})
}

// A box short of everything at once, with the image there, holds the run once naming every gap: the layout, the
// inodes, the bytes and the module. Mutant: the first gap answered at once (the hold names one).
func TestBoxStepListsEveryGapAtOnce(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(absentRequired)
		probes := withoutRoom(withLayout(test, goodProbes(test), "32"))
		run := verifyBox(fixture, fixture.block, probes, report.RunReasonIntegrate, merge, tools)
		heldNaming(test, run, "4 gaps:", "set vm.mmap_rnd_bits=28", "free inodes, fewer than", "free, less than",
			"the image's offline module cache lacks "+absentModule)
	})
}

// A merge go list can't load for a reason of its own, a go.mod go can't parse, fails the step, since the suite would
// meet the same on any box. Mutant: every failure of go list read as the box's (the run is held).
func TestBoxStepFailsACandidateGoListCantLoad(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{"go.mod": "module standin\n\ngo 1.22\n\nunparsed\n"})
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 1 || len(run.Failures) != 1 ||
			!strings.HasPrefix(run.Failures[0].Message, "go list -deps -test ./... failed at "+merge) {
			test.Errorf("verify exited %d with failures %v, want 1 and go list's\n%s", run.ExitCode, run.Failures,
				run.Said())
		}
	})
}

// What the step can't read is said and holds nothing, since the suite may still run: a layout file that isn't there,
// and a box that isn't linux/amd64, where the layout isn't read at all. Mutant: an unread layout read as a gap (the
// run is held).
func TestBoxStepSaysWhatItCantRead(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		unread := goodProbes(test)
		unread.layoutPath = filepath.Join(test.TempDir(), "no-layout")
		elsewhere := goodProbes(test)
		elsewhere.layoutRead = false
		for _, row := range []struct {
			probes boxProbes
			said   string
		}{
			{unread, "Box: ThreadSanitizer layout: not known, since none of its sources says it"},
			{elsewhere, "Box: ThreadSanitizer layout: not read on "},
		} {
			run := verifyBox(fixture, fixture.block, row.probes, report.RunReasonIntegrate, merge, tools)
			if run.ExitCode != 0 || !strings.Contains(run.Said(), row.said) {
				test.Errorf("verify exited %d, want 0 saying %q\n%s", run.ExitCode, row.said, run.Said())
			}
		}
	})
}

// Box runs exactly when Tests runs: a Local skips it and runs nothing, and an Integrate with no history is refused,
// exit 2, since judgedCommit answers both. Mutant: the box read before the run reason (the Local runs bash).
func TestBoxStepSkipsARunItDoesntJudgeAndRefusesOneWithNoHistory(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	probes := goodProbes(test)
	step := steward.Step{
		Name:  BoxName,
		Phase: report.PhasePreflight,
		Run:   func(stepContext *steward.Context) error { return proveBox(stepContext, fixture.block, probes) },
	}
	asked := gate_fixture.Integrating(gate_fixture.GoVariables(), fixture.base, "")
	delete(asked, steward.VariableChangeCommit)
	asked[steward.VariableRunReason] = string(report.RunReasonLocal)
	asked[steward.VariableGitRepository] = filepath.Join(fixture.made.Root, ".git")
	run := fixture.made.VerifyGiven([]steward.Step{step, passes}, asked, gate_fixture.Given{Tools: noTools(test)})
	if run.ExitCode != 0 || !strings.HasPrefix(stepEndedOf(run, BoxName), BoxName+" Skipped") {
		test.Errorf("an ask exited %d with %q, want 0 and Box Skipped\n%s", run.ExitCode, stepEndedOf(run, BoxName),
			run.Said())
	}
	landed := gate_fixture.Integrating(gate_fixture.GoVariables(), fixture.base, merge)
	landed[steward.VariableRunReason] = string(report.RunReasonIntegrate)
	run = fixture.made.VerifyGiven([]steward.Step{step, passes}, landed, gate_fixture.Given{Tools: noTools(test)})
	if run.ExitCode != 2 || !strings.Contains(run.Said(), "must lay "+steward.VariableGitRepository+" for it") {
		test.Errorf("a merge with no history exited %d, want 2 naming the history it lacks\n%s", run.ExitCode,
			run.Said())
	}
}

// go's words for a module the offline cache lacks name each module once, at its version, sorted: a lookup turned off,
// and the read-only cache's download directory go would fetch into, whose line names the import alone and the module
// on the `go: downloading` line before it, as go said in J-ca3038v. A go.sum missing an entry is the candidate's, and
// no line of go's that names no module is dropped for its wording. Mutants: a missing go.sum entry read as the box's
// (it names example.invalid/summed@v1.0.0); the downloading lines unread (the read-only line is named whole).
func TestBoxStepNamesEachModuleTheCacheLacks(test *testing.T) {
	test.Parallel()
	lines := []string{
		"sandboxed-job: go modules: the image's cache (no lay for this commit)",
		"go: example.invalid/zeta@v1.2.0: module lookup disabled by GOPROXY=off",
		"library/a.go:3:8: example.invalid/alpha@v0.9.1: module lookup disabled by GOPROXY=off",
		"go: example.invalid/zeta@v1.2.0: module lookup disabled by GOPROXY=off",
		"go: downloading example.invalid/ro v2.0.0+incompatible",
		"go: can't load test package: library/ro.go:3:8: mkdir /opt/adamic-block/gomodcache/cache/download/" +
			"example.invalid: read-only file system",
		"go: example.invalid/summed@v1.0.0: missing go.sum entry for go.mod file",
	}
	want := []string{
		"example.invalid/alpha@v0.9.1",
		"example.invalid/ro@v2.0.0+incompatible",
		"example.invalid/zeta@v1.2.0",
	}
	if missing := missingModules(lines); !slices.Equal(missing, want) {
		test.Errorf("the modules missing are\n%q\nwant\n%q", missing, want)
	}
	bare := []string{"go: cannot find module providing package example.invalid/bare"}
	if missing := missingModules(bare); !slices.Equal(missing, bare) {
		test.Errorf("the modules missing are %q, want the line whole, %q", missing, bare)
	}
}
