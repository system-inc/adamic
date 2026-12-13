package whole_suite

import (
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test runs Box over the history and image Tests' tests build (newSuiteFixture), its probes handed in, so a test
// plants each gap: a layout file of its own holding a kernel's mmap_rnd_bits, the test's own directory for the
// scratch with floors it sets, and a candidate whose go.mod names a module no offline cache holds. A test whose step
// runs go list runs through gate_fixture.EachRunner, as Tests' do.

// absentModule is a module, at its version, that no module cache holds.
const absentModule = "example.invalid/absent@v1.0.0"

// absentRequired is a candidate requiring absentModule: its go.mod, its go.sum and a package importing it, so go list
// must load it.
var absentRequired = map[string]string{
	"go.mod": "module standin\n\ngo 1.22\n\nrequire example.invalid/absent v1.0.0\n",
	"go.sum": "example.invalid/absent v1.0.0 h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n" +
		"example.invalid/absent v1.0.0/go.mod h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n",
	"library/absent.go": "package shape\n\nimport _ \"example.invalid/absent\"\n",
}

// goodProbes are probes of a box with no gap: a linux/amd64 layout at the most ThreadSanitizer starts under, sysctl
// files the test's own and none yet, and a scratch with floors any directory meets.
func goodProbes(test *testing.T) boxProbes {
	test.Helper()
	layouts := test.TempDir()
	layout := filepath.Join(layouts, "mmap_rnd_bits")
	if writeError := os.WriteFile(layout, []byte("28\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return boxProbes{
		layoutPath:     layout,
		layoutSettings: []string{filepath.Join(layouts, "sysctl.conf"), filepath.Join(layouts, "*.conf")},
		layoutRead:     true,
		scratch:        test.TempDir(),
		inodesFloor:    1,
		bytesFloor:     1,
	}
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
	event report.RunEvent,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	step := steward.Step{
		Name:  BoxName,
		Phase: report.PhasePreflight,
		Run:   func(stepContext *steward.Context) error { return proveBox(stepContext, block, probes) },
	}
	return verifyOnTheRoad(fixture, step, event, candidate, tools)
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
// merge names passes, saying each probe, and leaves no scratch behind. Mutant: the layout read as a gap at 28 (the
// box is held).
func TestBoxStepPassesAGoodBox(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		watched, seen := watching(test, tools)
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunEventLand, merge, watched)
		if run.ExitCode != 0 || stepEndedOf(run, BoxName) != BoxName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Box Passed\n%s", run.ExitCode,
				stepEndedOf(run, BoxName), run.Said())
		}
		for _, said := range []string{
			"Box: image: " + filepath.Join(fixture.block, environmentScript) + " is there",
			"Box: ThreadSanitizer layout: vm.mmap_rnd_bits is 28, read from ",
			"Box: headroom: ",
			"Box: modules: go list -deps -test ./... loaded every module offline at " + merge,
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

// A box with no image is held naming the image it lacks, and its modules aren't read, since go list runs in the
// image; with ThreadSanitizer's layout and the room short too, the one hold names all three gaps. Mutant: the image's
// gap answered at once (the hold names one gap).
func TestBoxStepHoldsABoxWithNoImage(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	missing := filepath.Join(test.TempDir(), "no-image")
	image := filepath.Join(missing, environmentScript)
	run := verifyBox(fixture, missing, goodProbes(test), report.RunEventLand, merge, noTools(test))
	heldNaming(test, run, "1 gap:", "this box holds no image at "+image,
		"Box: modules: not read, since go list runs in the image this box lacks")
	short := withoutRoom(withLayout(test, goodProbes(test), "32"))
	run = verifyBox(fixture, missing, short, report.RunEventLand, merge, noTools(test))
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
		run := verifyBox(fixture, fixture.block, probes, report.RunEventLand, merge, tools)
		heldNaming(test, run, "1 gap:", "vm.mmap_rnd_bits is 32, read from "+probes.layoutPath+", above the 28 "+
			"ThreadSanitizer starts under",
			"set vm.mmap_rnd_bits=28, as Golem's /etc/sysctl.d/60-loom-tsan.conf does")
	})
}

// A kernel whose mmap_rnd_bits the job can't read, as no job's user can on a box that keeps it root's alone, is read
// from the box's sysctl files, the highest any sets: 32 among them holds the run naming the file and the fix, and 28
// alone holds nothing. Each run is on a box with no image, so it runs no tool, and its hold counts the image's gap
// beside the layout's. Mutants: the first file's setting taken (the run holding 28 and 32 names one gap); an unread
// kernel value no gap (the same).
func TestBoxStepReadsTheLayoutFromSysctlFilesTheKernelHides(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	missing := filepath.Join(test.TempDir(), "no-image")
	probes := goodProbes(test)
	probes.layoutPath = filepath.Join(test.TempDir(), "root-only")
	settings := filepath.Dir(probes.layoutSettings[0])
	lower := filepath.Join(settings, "10-lower.conf")
	higher := filepath.Join(settings, "60-higher.conf")
	for path, text := range map[string]string{
		lower:  "# vm.mmap_rnd_bits = 40\nvm.mmap_rnd_bits = 28\n",
		higher: "kernel.randomize_va_space = 2\n-vm/mmap_rnd_bits=32\n",
	} {
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	run := verifyBox(fixture, missing, probes, report.RunEventLand, merge, noTools(test))
	heldNaming(test, run, "2 gaps:", "vm.mmap_rnd_bits is 32, read from "+higher, "set vm.mmap_rnd_bits=28")
	if removeError := os.Remove(higher); removeError != nil {
		test.Fatal(removeError)
	}
	run = verifyBox(fixture, missing, probes, report.RunEventLand, merge, noTools(test))
	heldNaming(test, run, "1 gap:", "Box: ThreadSanitizer layout: vm.mmap_rnd_bits is 28, read from "+lower)
}

// A scratch with fewer free inodes and bytes than the floors holds the run naming both. Mutant: the floors compared
// the wrong way (the run passes).
func TestBoxStepHoldsABoxShortOfRoom(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		probes := withoutRoom(goodProbes(test))
		run := verifyBox(fixture, fixture.block, probes, report.RunEventLand, merge, tools)
		heldNaming(test, run, "2 gaps:", probes.scratch+" holds ", "free inodes, fewer than", "free, less than")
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
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunEventLand, merge, tools)
		heldNaming(test, run, "1 gap:", "the image's offline module cache lacks "+absentModule)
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
		run := verifyBox(fixture, fixture.block, probes, report.RunEventLand, merge, tools)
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
		run := verifyBox(fixture, fixture.block, goodProbes(test), report.RunEventLand, merge, tools)
		if run.ExitCode != 1 || len(run.Failures) != 1 ||
			!strings.HasPrefix(run.Failures[0].Message, "go list -deps -test ./... exited 1 at "+merge) {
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
			{unread, "Box: ThreadSanitizer layout: not known: " + unread.layoutPath + " can't be read"},
			{elsewhere, "Box: ThreadSanitizer layout: not read on "},
		} {
			run := verifyBox(fixture, fixture.block, row.probes, report.RunEventLand, merge, tools)
			if run.ExitCode != 0 || !strings.Contains(run.Said(), row.said) {
				test.Errorf("verify exited %d, want 0 saying %q\n%s", run.ExitCode, row.said, run.Said())
			}
		}
	})
}

// Box runs exactly when Tests runs: an Ask skips it and runs nothing, and a Land with no history is refused, exit 2,
// since judgedCommit answers both. Mutant: the box read before the run's event (the ask runs bash).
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
	asked := gate_fixture.OnTheRoad(gate_fixture.GoVariables(), fixture.base, "")
	delete(asked, steward.VariableCandidate)
	asked[steward.VariableEvent] = string(report.RunEventAsk)
	asked[steward.VariableHistory] = filepath.Join(fixture.made.Root, ".git")
	run := fixture.made.VerifyGiven([]steward.Step{step, passes}, asked, gate_fixture.Given{Tools: noTools(test)})
	if run.ExitCode != 0 || !strings.HasPrefix(stepEndedOf(run, BoxName), BoxName+" Skipped") {
		test.Errorf("an ask exited %d with %q, want 0 and Box Skipped\n%s", run.ExitCode, stepEndedOf(run, BoxName),
			run.Said())
	}
	landed := gate_fixture.OnTheRoad(gate_fixture.GoVariables(), fixture.base, merge)
	landed[steward.VariableEvent] = string(report.RunEventLand)
	run = fixture.made.VerifyGiven([]steward.Step{step, passes}, landed, gate_fixture.Given{Tools: noTools(test)})
	if run.ExitCode != 2 || !strings.Contains(run.Said(), "must lay "+steward.VariableHistory+" for a Land") {
		test.Errorf("a merge with no history exited %d, want 2 naming the history it lacks\n%s", run.ExitCode,
			run.Said())
	}
}
