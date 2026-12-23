package whole_suite

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// libraryPackage is the fixture's package with tests, as go names it.
const libraryPackage = "standin/library"

// verdictsLaid is a runner's verdicts cache for a test: its shared view and its layer, each a directory of the test's
// own unless named, read with no job's scratch, so the step's scratch goes in the machine's temporary directory, where
// a recorded run names it.
type verdictsLaid struct {
	shared string
	layer  string
}

// lookup reads the cache's variables, as os.LookupEnv reads a job's.
func (laid verdictsLaid) lookup(name string) (string, bool) {
	sharedVariable, layerVariable := cacheVariables(verdictCacheName)
	value, set := map[string]string{sharedVariable: laid.shared, layerVariable: laid.layer}[name]
	return value, set
}

// emptyDirectory is a new directory of the test's own.
func emptyDirectory(test *testing.T) string {
	test.Helper()
	directory := filepath.Join(test.TempDir(), "verdicts")
	if makeError := os.Mkdir(directory, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	return directory
}

// layManifest writes the image's manifest into block, which names the image in every key.
func layManifest(test *testing.T, block string) {
	test.Helper()
	if writeError := os.WriteFile(filepath.Join(block, manifestName), []byte(`{"commit":"fixture"}`+"\n"),
		0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// verifyWithVerdicts runs Tests with laid as the runner's verdicts cache, then passes, over fixture's history as
// Loom's integrate road hands it.
func verifyWithVerdicts(
	fixture suiteFixture,
	laid verdictsLaid,
	event report.RunReason,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	step := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: tests(fixture.block, laid.lookup, noKeys)}
	return verifyOnTheRoad(fixture, step, event, candidate, tools)
}

// passesIn are the passes directory holds, each read as a merge reads one, by its key.
func passesIn(test *testing.T, directory string) []verdictPass {
	test.Helper()
	entries, readError := os.ReadDir(directory)
	if readError != nil {
		test.Fatal(readError)
	}
	passes := []verdictPass{}
	for _, entry := range entries {
		key, isPass := strings.CutSuffix(entry.Name(), passSuffix)
		if !isPass {
			test.Errorf("%s holds %s, which is no pass", directory, entry.Name())
			continue
		}
		pass, found, passError := readPass(directory, key)
		if !found || passError != nil || pass.Key != key {
			test.Errorf("%s's %s doesn't read as the pass under its key: %v", directory, entry.Name(), passError)
		}
		passes = append(passes, pass)
	}
	return passes
}

// otherImportPath is otherPackage's import path, as go names it.
const otherImportPath = "standin/other"

// otherPackage is a package with a test of its own, one no fill has a pass for.
var otherPackage = map[string]string{
	"other/other.go": "package other\n\n// Name is the package's name.\nfunc Name() string { return \"other\" }\n",
	"other/other_test.go": "package other\n\nimport \"testing\"\n\nfunc TestNameIsOther(test *testing.T) {\n" +
		"\tif Name() != \"other\" {\n\t\ttest.Errorf(\"the name is %s\", Name())\n\t}\n}\n",
}

// A fill runs its package and writes its pass, under its key, naming the fill's commit and go test's ok line; a
// merge whose package's key is the same reuses that pass from the shared view: the package leaves the run, its
// products aren't settled, the step says it with the commit it came from, and a package with no pass runs; and the
// merge, which passed whole, writes into its layer the pass of the package it ran, naming the merge, and none of the
// package it reused. Its Tests step counts the one package reused of the two keyed, and the fill's counts neither.
// Mutants: an Integrate's pass naming another commit than the one it judged (the base); a merge
// that writes no pass; the reused package left in the run (library's products settle, two tests pass, and its pass is
// written).
func TestWholeSuiteMergeReusesThePassMainsFillWrote(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		filled := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		fill := verifyWithVerdicts(fixture, filled, report.RunReasonWarm, "", tools)
		if fill.ExitCode != 0 || endedOf(fill) != TestsName+" Passed" ||
			!countsSaid(fill.StandardOutput, 1, 0, 0, 1, 0) {
			test.Fatalf("the fill exited %d with %q, want 0, Tests Passed and its test run\n%s", fill.ExitCode,
				endedOf(fill), fill.Said())
		}
		passes := passesIn(test, filled.layer)
		if len(passes) != 1 || passes[0].Package != libraryPackage || passes[0].Commit != fixture.base ||
			!strings.HasPrefix(passes[0].PassLine, "ok  \t"+libraryPackage+"\t") {
			test.Fatalf("the fill's layer holds %+v, want the one pass of %s at %s with go test's ok line\n%s",
				passes, libraryPackage, fixture.base, fill.Said())
		}
		files := maps.Clone(otherPackage)
		files[judgedPath] = "merge\n"
		merge := fixture.made.Commit(files)
		merged := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, merged, report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" {
			test.Fatalf("the merge exited %d with %q, want 0 and Tests Passed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		if counted := reuseCounted(test, fill); len(counted) != 0 {
			test.Errorf("the fill, which reuses nothing, counted %q, want nothing", counted)
		}
		want := []string{"Tests PackagesReused 1", "Tests PackagesKeyed 2"}
		if counted := reuseCounted(test, run); !slices.Equal(counted, want) {
			test.Errorf("the merge counted %q, want %q\n%s", counted, want, run.Said())
		}
		reuses := "Tests: verdicts: " + libraryPackage + " reuses its pass recorded at " + fixture.base +
			", and leaves the run: ok  \t" + libraryPackage + "\t"
		if !strings.Contains(run.StandardOutput, reuses) {
			test.Errorf("the merge doesn't say %q\n%s", reuses, run.Said())
		}
		if !strings.Contains(run.Said(), "sandboxed-job: products settled for ./other\n") ||
			!countsSaid(run.StandardOutput, 1, 0, 0, 1, 0) {
			test.Errorf("the merge didn't run ./other alone, its products and its one test\n%s", run.Said())
		}
		written := passesIn(test, merged.layer)
		if len(written) != 1 || written[0].Package != otherImportPath || written[0].Commit != merge ||
			!strings.HasPrefix(written[0].PassLine, "ok  \t"+otherImportPath+"\t") {
			test.Errorf("the merge's layer holds %+v, want the one pass of %s, naming the merge %s, and none of %s, "+
				"which it reused\n%s", written, otherImportPath, merge, libraryPackage, run.Said())
		}
	})
}

// A merge whose `STEWARD_REPLAY` is None reads nothing kept: though the shared view holds the pass main's fill wrote
// for its package, under its key and from main's line, it reuses none, runs every package, and says why in one line;
// its writes are still an Integrate's, so having passed whole it writes the pass of every package it ran, each naming
// the merge, and counts no reuse. The same merge with the replay a runner gives by default reuses the pass. Mutants:
// the replay check dropped (the None merge reuses the pass, and its package leaves the run); a None merge that writes
// nothing (its layer is empty).
func TestWholeSuiteMergeWhoseReplayIsNoneReusesNoPass(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		filled := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		if fill := verifyWithVerdicts(fixture, filled, report.RunReasonWarm, "", tools); fill.ExitCode != 0 ||
			len(passesIn(test, filled.layer)) != 1 {
			test.Fatalf("the fill exited %d and wrote %d passes, want 0 and one\n%s", fill.ExitCode,
				len(passesIn(test, filled.layer)), fill.Said())
		}
		files := maps.Clone(otherPackage)
		files[judgedPath] = "merge\n"
		merge := fixture.made.Commit(files)
		laid := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		step := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: tests(fixture.block, laid.lookup, noKeys)}
		none := verifyOnTheRoadWith(fixture, step, report.RunReasonIntegrate, merge, tools,
			map[string]string{steward.VariableReplay: string(steward.ReplayNone)})
		saysNone := "Tests: verdicts: STEWARD_REPLAY is None, so this run reads nothing kept: no pass recorded on " +
			"main is reused, and every package runs"
		bothRan := "2 passed, 0 failed, 0 skipped, in 2 packages ok and 0 FAIL"
		if none.ExitCode != 0 || !strings.Contains(none.StandardOutput, saysNone) ||
			strings.Contains(none.StandardOutput, " reuses its pass ") ||
			!countsSaid(none.StandardOutput, 2, 0, 0, 2, 0) {
			test.Errorf("the merge with replay None exited %d, want 0 with %q, no pass reused, and %q\n%s",
				none.ExitCode, bothRan, saysNone, none.Said())
		}
		if counted := reuseCounted(test, none); len(counted) != 0 {
			test.Errorf("the merge told to reuse nothing counted %q, want nothing", counted)
		}
		written := passesIn(test, laid.layer)
		namingTheMerge := []string{}
		for _, pass := range written {
			if pass.Commit == merge {
				namingTheMerge = append(namingTheMerge, pass.Package)
			}
		}
		slices.Sort(namingTheMerge)
		if len(written) != 2 || !slices.Equal(namingTheMerge, []string{libraryPackage, otherImportPath}) {
			test.Errorf("the merge with replay None wrote %+v, want the passes of %s and %s, each naming the merge "+
				"%s\n%s", written, libraryPackage, otherImportPath, merge, none.Said())
		}
		keptLaid := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		kept := verifyWithVerdicts(fixture, keptLaid, report.RunReasonIntegrate, merge, tools)
		reuses := "Tests: verdicts: " + libraryPackage + " reuses its pass recorded at " + fixture.base
		if kept.ExitCode != 0 || !strings.Contains(kept.StandardOutput, reuses) ||
			strings.Contains(kept.StandardOutput, "STEWARD_REPLAY is None") {
			test.Errorf("the merge with the default replay exited %d, want 0 and %q\n%s", kept.ExitCode, reuses,
				kept.Said())
		}
	})
}

// readsTheImage is a test of the library's that holds a variable the image's environment.sh exports, which the image's
// manifest doesn't name, so a key holds the manifest and not what this test reads: an image changed under the same
// manifest fails the test under the same key, a key too narrow.
const readsTheImage = "package shape\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
	"func TestImageIsTheFixture(test *testing.T) {\n" +
	"\tif image := os.Getenv(\"WHOLE_SUITE_IMAGE\"); image != \"fixture\" {\n" +
	"\t\ttest.Errorf(\"the image is %q\", image)\n\t}\n}\n"

// failingOtherPackage is otherPackage with a test that fails wherever it runs.
var failingOtherPackage = map[string]string{
	"other/other.go": otherPackage["other/other.go"],
	"other/other_test.go": "package other\n\nimport \"testing\"\n\nfunc TestOtherFails(test *testing.T) {\n" +
		"\ttest.Error(\"the other package fails\")\n}\n",
}

// reuseCounted are the counts of a run's reuse its report holds, in order, each as `<step> <name> <value>`.
func reuseCounted(test *testing.T, run gate_fixture.Verified) []string {
	test.Helper()
	counted := []string{}
	for line := range strings.Lines(string(run.Report)) {
		var count struct {
			Type, Step, Name string
			Value            uint64
		}
		if !strings.HasPrefix(line, "{") {
			continue
		}
		if decodeError := json.Unmarshal([]byte(line), &count); decodeError != nil {
			test.Fatalf("the report holds a line that isn't JSON: %v\n%s", decodeError, line)
		}
		if count.Type == "Count" && strings.HasPrefix(count.Name, "Packages") {
			counted = append(counted, fmt.Sprintf("%s %s %d", count.Step, count.Name, count.Value))
		}
	}
	return counted
}

// findingsOf are run's findings under rule.
func findingsOf(run gate_fixture.Verified, rule string) []gate_fixture.Reported {
	found := []gate_fixture.Reported{}
	for _, finding := range run.Findings {
		if finding.Rule == rule {
			found = append(found, finding)
		}
	}
	return found
}

// A cold Integrate, a merge whose `STEWARD_REPLAY` is None, compares each package that failed with the shared view: the
// library, whose image changed under the same manifest, fails under the key main's fill recorded its pass under, and is
// a KeyTooNarrow Finding naming the package, the key and the fill's commit, beside its failed test; the other package
// fails with no pass recorded and is none. The library alone is named as one a merge would reuse, with the commit it
// was recorded at and the seconds it took. A warm merge of the same tree, whose library pass is from off main's line so
// the library runs and fails, compares nothing and says no key too narrow. Mutants: the comparison dropped (the cold
// merge has no KeyTooNarrow); the comparison made only when the replay isn't None (the cold merge has none, and the
// warm merge has one).
func TestWholeSuiteColdIntegrateSaysAKeyTooNarrowForAPackageThatFailsUnderItsPass(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		fixture.base = fixture.made.Commit(map[string]string{"library/image_test.go": readsTheImage})
		filled := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		fill := verifyWithVerdicts(fixture, filled, report.RunReasonWarm, "", tools)
		if fill.ExitCode != 0 || len(passesIn(test, filled.layer)) != 1 {
			test.Fatalf("the fill exited %d and wrote %d passes, want 0 and the library's\n%s", fill.ExitCode,
				len(passesIn(test, filled.layer)), fill.Said())
		}
		recorded := passesIn(test, filled.layer)[0]
		environment := filepath.Join(fixture.block, environmentScript)
		laidEnvironment, readError := os.ReadFile(environment)
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := child_guard.WriteProgram(
			environment,
			append(laidEnvironment, "export WHOLE_SUITE_IMAGE=changed\n"...),
		); writeError != nil {
			test.Fatal(writeError)
		}
		files := maps.Clone(failingOtherPackage)
		files[judgedPath] = "merge\n"
		merge := fixture.made.Commit(files)
		coldLaid := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		step := steward.Step{Name: TestsName, Phase: report.PhaseTest,
			Run: tests(fixture.block, coldLaid.lookup, noKeys)}
		cold := verifyOnTheRoadWith(fixture, step, report.RunReasonIntegrate, merge, tools,
			map[string]string{steward.VariableReplay: string(steward.ReplayNone)})
		if cold.ExitCode != 1 || endedOf(cold) != TestsName+" Failed" || len(findingsOf(cold, TestFailedRule)) != 2 {
			test.Fatalf("the cold merge exited %d with %q, want 1, Tests Failed and both packages' tests failed\n%s",
				cold.ExitCode, endedOf(cold), cold.Said())
		}
		narrow := findingsOf(cold, KeyTooNarrowRule)
		says := libraryPackage + " failed fresh under the key " + recorded.Key + ", which holds its pass recorded at " +
			fixture.base
		names := []string{recorded.PassLine, "key " + recorded.Key, "package " + libraryPackage,
			"commit " + fixture.base}
		if len(narrow) != 1 || !strings.HasPrefix(narrow[0].Message, says) || narrow[0].File != nil ||
			!slices.Equal(narrow[0].Lines, names) {
			test.Errorf("the cold merge's KeyTooNarrow findings are %+v, want the one saying %q with the lines %q\n%s",
				narrow, says, names, cold.Said())
		}
		for _, counted := range []string{
			"Tests: verdicts: contradicted, KeyTooNarrow: " + says,
			"Tests: verdicts: 1 of the 2 keyed packages that failed hold a pass under their key in the shared view",
		} {
			if !strings.Contains(cold.StandardOutput, counted) {
				test.Errorf("the cold merge doesn't say %q\n%s", counted, cold.Said())
			}
		}
		laidLine := regexp.MustCompile("(?m)^Tests: verdicts: (.*) has a pass laid, recorded at (.*), that a merge " +
			`would reuse: [0-9]+\.[0-9] s of work, not of the merge's time$`)
		laidSaid := laidLine.FindAllStringSubmatch(cold.StandardOutput, -1)
		if len(laidSaid) != 1 || laidSaid[0][1] != libraryPackage || laidSaid[0][2] != fixture.base {
			test.Errorf("the cold merge names %q as reusable, want the library alone, at %s\n%s", laidSaid,
				fixture.base, cold.Said())
		}
		// The other package holds no pass, and its key is said all the same, so a pass can be planted under it.
		otherKey := regexp.MustCompile("(?m)^Tests: verdicts: " + otherImportPath +
			" failed under the key [0-9a-f]{64}$")
		if !otherKey.MatchString(cold.StandardOutput) {
			test.Errorf("the cold merge doesn't say the key the other package failed under\n%s", cold.Said())
		}
		if again := strings.Count(cold.StandardOutput, " ran again alone: "); again != 1 ||
			!strings.Contains(cold.StandardOutput, libraryPackage+" ran again alone: ") {
			test.Errorf("the cold merge ran %d packages again, want the library alone, since no pass is kept for the "+
				"other\n%s", again, cold.Said())
		}
		offMain := recorded
		offMain.Commit = strings.Repeat("c", 40)
		if writeError := writePass(filled.layer, offMain); writeError != nil {
			test.Fatal(writeError)
		}
		warmLaid := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		warm := verifyWithVerdicts(fixture, warmLaid, report.RunReasonIntegrate, merge, tools)
		if warm.ExitCode != 1 || len(findingsOf(warm, TestFailedRule)) != 2 ||
			!strings.Contains(warm.StandardOutput, "isn't on main's first-parent line") {
			test.Fatalf("the warm merge exited %d, want 1 with the library run, its pass from off main's line, and "+
				"both packages' tests failed\n%s", warm.ExitCode, warm.Said())
		}
		if narrow := findingsOf(warm, KeyTooNarrowRule); len(narrow) != 0 ||
			strings.Contains(warm.StandardOutput, "keyed packages that failed") {
			test.Errorf("the warm merge compared its failed packages and found %+v, want nothing compared\n%s",
				narrow, warm.Said())
		}
	})
}

// The Finding for a contradicted pass takes its rule from the second run: KeyTooNarrow when the package failed again,
// FlakyPackage when it passed and UnansweredPackage, saying why, when it has no second verdict. Whichever it is, its
// lines name the pass, letter for letter as Loom's server reads them to drop it and hold its key: go test's line, then
// the key, the package and the pass's own commit. Mutants: the package named before the key; the commit's word changed;
// a flake said as a key too narrow, which would count against turning reuse on; a package with no second verdict said
// as a key too narrow, which counts one bad box as many; the rule's name changed, which Loom holds nothing for.
func TestVerdictsContradictedFindingNamesItsPassAsLoomReadsIt(test *testing.T) {
	test.Parallel()
	pass := verdictPass{
		Key:      "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Package:  "standin/go/internal/split",
		PassLine: "ok  \tstandin/go/internal/split\t0.010s",
		Commit:   "89abcdef0123456789abcdef0123456789abcdef",
	}
	want := []string{
		"ok  \tstandin/go/internal/split\t0.010s",
		"key 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"package standin/go/internal/split",
		"commit 89abcdef0123456789abcdef0123456789abcdef",
	}
	for _, row := range []struct {
		second secondRun
		rule   string
		says   string
	}{
		{secondRun{outcome: secondFailed}, "KeyTooNarrow", "it failed again when it ran alone"},
		{secondRun{outcome: secondPassed}, "FlakyPackage", "it passed when it ran again alone"},
		{secondRun{outcome: secondUnanswered, why: "it was stopped"}, "UnansweredPackage",
			"it has no second verdict (it was stopped)"},
	} {
		finding := contradictedFinding(pass, row.second)
		if finding.Rule != row.rule || !slices.Equal(finding.Lines, want) ||
			!strings.Contains(finding.Message, row.says) {
			test.Errorf("a second run %s gives a %s saying %q with the lines %q, want a %s saying %q with %q",
				row.second.outcome, finding.Rule, finding.Message, finding.Lines, row.rule, row.says, want)
		}
	}
}

// A run runs again at most five in a hundred of the packages it keyed, one at least, in their order, and each one past
// that is unanswered, saying the most it runs. Mutant: every contradicted package run again.
func TestVerdictsSecondRunsAreCapped(test *testing.T) {
	test.Parallel()
	passes := []verdictPass{{Package: "s/a"}, {Package: "s/b"}, {Package: "s/c"}}
	for _, row := range []struct {
		keyed int
		ran   []string
		rules []string
	}{
		{1, []string{"s/a"}, []string{FlakyPackageRule, UnansweredPackageRule, UnansweredPackageRule}},
		{59, []string{"s/a", "s/b"}, []string{FlakyPackageRule, FlakyPackageRule, UnansweredPackageRule}},
		{60, []string{"s/a", "s/b", "s/c"}, []string{FlakyPackageRule, FlakyPackageRule, FlakyPackageRule}},
	} {
		ran := []string{}
		rules := []string{}
		againError := findContradicted(passes, row.keyed, func(pass verdictPass) (secondRun, error) {
			ran = append(ran, pass.Package)
			return secondRun{outcome: secondPassed}, nil
		}, func(finding report.Finding) error {
			rules = append(rules, finding.Rule)
			return nil
		})
		if againError != nil || !slices.Equal(ran, row.ran) || !slices.Equal(rules, row.rules) {
			test.Errorf("of %d keyed, %q ran again and the rules are %q (%v), want %q and %q", row.keyed, ran, rules,
				againError, row.ran, row.rules)
		}
	}
}

// Each contradicted pass is written as its own second run ends, before the next starts, and a run cut off during one
// writes that pass and each after it as unanswered, saying so, and then answers its error, so nothing known is lost and
// no wrong pass goes unnamed. An error of the report's ends it. Mutant: the findings gathered and written at the end.
func TestVerdictsARunCutOffStillNamesEachContradictedPass(test *testing.T) {
	test.Parallel()
	passes := []verdictPass{{Package: "s/a"}, {Package: "s/b"}, {Package: "s/c"}}
	cutOff := errors.New("context canceled")
	happened := []string{}
	againError := findContradicted(passes, 60, func(pass verdictPass) (secondRun, error) {
		happened = append(happened, "ran "+pass.Package)
		if pass.Package == "s/b" {
			return secondRun{}, cutOff
		}
		return secondRun{outcome: secondFailed}, nil
	}, func(finding report.Finding) error {
		happened = append(happened, finding.Rule+" "+finding.Lines[2])
		if finding.Rule == UnansweredPackageRule && !strings.Contains(finding.Message, "the run was cut off") {
			test.Errorf("the finding says %q, want it to say the run was cut off", finding.Message)
		}
		return nil
	})
	want := []string{"ran s/a", "KeyTooNarrow package s/a", "ran s/b", "UnansweredPackage package s/b",
		"UnansweredPackage package s/c"}
	if !errors.Is(againError, cutOff) || !slices.Equal(happened, want) {
		test.Errorf("a run cut off gives %q (%v), want %q and its error", happened, againError, want)
	}
	unwritten := errors.New("the report is gone")
	if writeError := findContradicted(passes, 60, func(verdictPass) (secondRun, error) {
		return secondRun{outcome: secondFailed}, nil
	}, func(report.Finding) error { return unwritten }); !errors.Is(writeError, unwritten) {
		test.Errorf("a finding that can't be written answers %v, want its error", writeError)
	}
}

// A second run runs under timeout, with the time to lay and build the tree and three times what its package took the
// first time, and one that never ends is stopped there and unanswered, saying so, where one that ended has its own
// verdict whatever the exit. Mutant: a second run with no limit, which holds the step until the run is cut off.
func TestVerdictsASecondRunThatNeverEndsIsStopped(test *testing.T) {
	test.Parallel()
	limit := secondRunLimit(100 * time.Second)
	if limit != 15*time.Minute {
		test.Errorf("a package that took 100 s has %s, want ten minutes and three times that", limit)
	}
	tool := limited(steward.Tool{Name: "bash", Arguments: []string{"-c", "script", "name"}}, limit)
	if want := []string{"--kill-after=30", "900", "bash", "-c", "script", "name"}; tool.Name != "timeout" ||
		!slices.Equal(tool.Arguments, want) {
		test.Errorf("a second run is %s %q, want timeout %q", tool.Name, tool.Arguments, want)
	}
	pass := verdictPass{Package: "s/a"}
	ended := &suiteEvents{failedPackages: map[string]time.Duration{"s/a": time.Second}}
	for _, row := range []struct {
		name    string
		events  *suiteEvents
		exit    int
		outcome secondOutcome
		why     string
	}{
		{"stopped", &suiteEvents{}, 124, secondUnanswered, "it ran out of time, 15m0s"},
		{"killed", &suiteEvents{}, 137, secondUnanswered, "it was killed, out of its 15m0s or of memory"},
		{"never built", &suiteEvents{}, 95, secondUnanswered, "it exited 95 before its tests ended: said"},
		{"ended, then stopped", ended, 124, secondFailed, ""},
	} {
		if second := secondRunOf(pass, row.events, row.exit, "said", limit); second.outcome != row.outcome ||
			second.why != row.why {
			test.Errorf("%s: the second run is %+v, want %s with %q", row.name, second, row.outcome, row.why)
		}
	}
}

// A fill compares as a cold Integrate does, since once merges reuse it is the run left that runs everything: a
// ReleaseCandidate laid the pass main's fill recorded, over an image changed under the same manifest, still runs the
// library, which fails under that pass's key, and fails again when it runs once more, alone. It names the contradicted
// pass on its output, after the test that failed and before anything of the packages' reads, and as a KeyTooNarrow
// Finding, and writes no pass. Mutants: a fill's comparison skipped (nothing is contradicted); a fill that leaves out a
// package whose pass is laid (nothing runs and it passes); the contradicted pass left off the output; the reads said
// before the run's outcome; the test that failed named after the second run; the key the library failed under unsaid.
func TestWholeSuiteFillNamesAPassItContradicts(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		fixture.base = fixture.made.Commit(map[string]string{"library/image_test.go": readsTheImage})
		filled := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		fill := verifyWithVerdicts(fixture, filled, report.RunReasonWarm, "", tools)
		if fill.ExitCode != 0 || len(passesIn(test, filled.layer)) != 1 {
			test.Fatalf("the fill exited %d and wrote %d passes, want 0 and the library's\n%s", fill.ExitCode,
				len(passesIn(test, filled.layer)), fill.Said())
		}
		recorded := passesIn(test, filled.layer)[0]
		environment := filepath.Join(fixture.block, environmentScript)
		laidEnvironment, readError := os.ReadFile(environment)
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := child_guard.WriteProgram(
			environment,
			append(laidEnvironment, "export WHOLE_SUITE_IMAGE=changed\n"...),
		); writeError != nil {
			test.Fatal(writeError)
		}
		laid := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, laid, report.RunReasonReleaseCandidate, "", tools)
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" || len(findingsOf(run, TestFailedRule)) != 1 {
			test.Fatalf("the fill laid a wrong pass exited %d with %q, want 1, Tests Failed and the library's test "+
				"failed\n%s", run.ExitCode, endedOf(run), run.Said())
		}
		says := libraryPackage + " failed fresh under the key " + recorded.Key +
			", which holds its pass recorded at " + fixture.base
		names := []string{recorded.PassLine, "key " + recorded.Key, "package " + libraryPackage,
			"commit " + fixture.base}
		if narrow := findingsOf(run, KeyTooNarrowRule); len(narrow) != 1 ||
			!strings.HasPrefix(narrow[0].Message, says) || !slices.Equal(narrow[0].Lines, names) {
			test.Errorf("the fill's KeyTooNarrow findings are %+v, want the one saying %q with the lines %q\n%s",
				narrow, says, names, run.Said())
		}
		named := func(rule string) int {
			return slices.IndexFunc(run.Findings, func(found gate_fixture.Reported) bool { return found.Rule == rule })
		}
		if named(TestFailedRule) > named(KeyTooNarrowRule) {
			test.Errorf("the findings are %+v, want the test that failed named before any second run", run.Findings)
		}
		at := 0
		for _, line := range []string{
			"Tests: verdicts: 1 of the 1 packages keyed have a pass laid under their key; this ReleaseCandidate runs",
			"Tests: failed: " + libraryPackage + " TestImageIsTheFixture\n",
			"Tests: verdicts: " + libraryPackage + " failed under the key " + recorded.Key + "\n",
			"Tests: verdicts: " + libraryPackage + " ran again alone: 0 packages ok and 1 FAIL",
			"Tests: verdicts: contradicted, KeyTooNarrow: " + says + ": it failed again when it ran alone",
			"Tests: reads: ",
		} {
			next := strings.Index(run.StandardOutput[at:], line)
			if next < 0 {
				test.Fatalf("the fill doesn't say %q after what comes before it\n%s", line, run.Said())
			}
			at += next
		}
		if written := passesIn(test, laid.layer); len(written) != 0 {
			test.Errorf("the fill that failed wrote %+v into its layer, want none", written)
		}
	})
}

// flakesOnce is a test of the library's that fails the first time it runs in an image other than the fixture's and
// passes from then on, by a file it leaves in the run's temporary directory: a flake, under a key its pass is kept for.
const flakesOnce = "package shape\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\n" +
	"func TestFlakesOnce(test *testing.T) {\n" +
	"\tif os.Getenv(\"WHOLE_SUITE_IMAGE\") == \"fixture\" {\n\t\treturn\n\t}\n" +
	"\tran := filepath.Join(os.TempDir(), \"flaked-once\")\n" +
	"\tif _, statError := os.Stat(ran); statError == nil {\n\t\treturn\n\t}\n" +
	"\tif writeError := os.WriteFile(ran, nil, 0o600); writeError != nil {\n\t\ttest.Fatal(writeError)\n\t}\n" +
	"\ttest.Error(\"the first run in another image fails\")\n}\n"

// A package that fails under a key holding a pass and passes when it runs once more, alone, is a flake: a FlakyPackage
// Finding naming the pass, and no KeyTooNarrow, so it isn't counted as one. The second run changes no verdict: the test
// that failed is still a Finding, the counts are the suite's, the run is red, and it writes no pass, not the healthy
// other package's either. The other package, which passed, doesn't run again. Mutants: a run whose every contradicted
// package passed again passing; the second run running the whole suite.
func TestWholeSuiteFillSaysAPackageThatPassesAgainIsAFlake(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		files := maps.Clone(otherPackage)
		files["library/flakes_test.go"] = flakesOnce
		fixture.base = fixture.made.Commit(files)
		filled := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		fill := verifyWithVerdicts(fixture, filled, report.RunReasonWarm, "", tools)
		recorded := passesIn(test, filled.layer)
		at := slices.IndexFunc(recorded, func(pass verdictPass) bool { return pass.Package == libraryPackage })
		if fill.ExitCode != 0 || len(recorded) != 2 || at < 0 {
			test.Fatalf("the fill exited %d and wrote %+v, want 0 and both packages' passes\n%s", fill.ExitCode,
				recorded, fill.Said())
		}
		environment := filepath.Join(fixture.block, environmentScript)
		laidEnvironment, readError := os.ReadFile(environment)
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := child_guard.WriteProgram(
			environment,
			append(laidEnvironment, "export WHOLE_SUITE_IMAGE=changed\n"...),
		); writeError != nil {
			test.Fatal(writeError)
		}
		laid := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, laid, report.RunReasonWarm, "", tools)
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" || len(findingsOf(run, TestFailedRule)) != 1 ||
			!strings.Contains(run.StandardOutput, "Tests: 1 packages ok and 1 FAIL") {
			test.Fatalf("the fill with a flake exited %d with %q, want 1, Tests Failed, the test that failed and the "+
				"suite's own counts\n%s", run.ExitCode, endedOf(run), run.Said())
		}
		names := []string{recorded[at].PassLine, "key " + recorded[at].Key, "package " + libraryPackage,
			"commit " + fixture.base}
		flakes := findingsOf(run, FlakyPackageRule)
		if len(flakes) != 1 || !slices.Equal(flakes[0].Lines, names) || len(findingsOf(run, KeyTooNarrowRule)) != 0 {
			test.Errorf("the fill's findings are %+v, want one FlakyPackage with the lines %q and no KeyTooNarrow\n%s",
				run.Findings, names, run.Said())
		}
		for _, says := range []string{
			"Tests: verdicts: " + libraryPackage + " ran again alone: 1 packages ok and 0 FAIL, exited 0\n",
			"Tests: verdicts: contradicted, FlakyPackage: " + libraryPackage + " failed fresh under the key " +
				recorded[at].Key,
			"Tests: verdicts: 1 of the 1 keyed packages that failed hold a pass under their key in the shared view: " +
				"0 KeyTooNarrow, 1 FlakyPackage, 0 UnansweredPackage\n",
		} {
			if !strings.Contains(run.StandardOutput, says) {
				test.Errorf("the fill doesn't say %q\n%s", says, run.Said())
			}
		}
		if strings.Contains(run.StandardOutput, otherImportPath+" failed under the key ") {
			test.Errorf("the fill says a key for the other package, which passed\n%s", run.Said())
		}
		if written := passesIn(test, laid.layer); len(written) != 0 {
			test.Errorf("the fill with a flake wrote %+v into its layer, want none", written)
		}
	})
}

// A cold Integrate, or a fill, contradicts the pass of each keyed package that failed fresh, in a test or outside any,
// where the shared view holds a pass under its key that reads whole and names that key and that package. A package that
// passed, one the census alone failed, one that failed with no pass under its key, and one that isn't keyed contradict
// none; a pass that doesn't read, or names another key or another package, is a line said and contradicted by nothing.
// Mutants: passing packages compared too (s/passed's pass is one); the package's failure outside any test left out
// (s/crashed's isn't); the key the pass names left unread (s/misnamed's is one).
func TestVerdictsOnlyAFailedPackageContradictsThePassUnderItsKey(test *testing.T) {
	test.Parallel()
	const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	keyOf := func(digit string) string { return strings.Repeat(digit, 64) }
	stream := strings.Join([]string{
		`{"Action":"fail","Package":"s/narrow","Test":"TestA"}`,
		`{"Action":"fail","Package":"s/narrow"}`,
		`{"Action":"output","Package":"s/crashed","Test":"TestWaits","Output":"panic: a goroutine panics\n"}`,
		`{"Action":"fail","Package":"s/crashed"}`,
		`{"Action":"pass","Package":"s/passed","Test":"TestB"}`,
		`{"Action":"output","Package":"s/passed","Output":"ok  \ts/passed\t0.010s\n"}`,
		`{"Action":"pass","Package":"s/passed"}`,
		`{"Action":"skip","Package":"s/census","Test":"TestC"}`,
		`{"Action":"output","Package":"s/census","Output":"ok  \ts/census\t0.010s\n"}`,
		`{"Action":"pass","Package":"s/census"}`,
		`{"Action":"fail","Package":"s/fresh","Test":"TestD"}`,
		`{"Action":"fail","Package":"s/fresh"}`,
		`{"Action":"fail","Package":"s/elsewhere","Test":"TestE"}`,
		`{"Action":"fail","Package":"s/elsewhere"}`,
		`{"Action":"fail","Package":"s/misnamed","Test":"TestF"}`,
		`{"Action":"fail","Package":"s/misnamed"}`,
		`{"Action":"fail","Package":"s/another","Test":"TestG"}`,
		`{"Action":"fail","Package":"s/another"}`,
		`{"Action":"fail","Package":"s/malformed","Test":"TestH"}`,
		`{"Action":"fail","Package":"s/malformed"}`,
		`{"Action":"fail","Package":"s/unkeyed","Test":"TestI"}`,
		`{"Action":"fail","Package":"s/unkeyed"}`,
	}, "\n") + "\n"
	events := &suiteEvents{}
	// Ignored: suiteEvents' Write never fails.
	_, _ = events.Write([]byte(stream))
	events.flush()
	events.failCensus("s/census")
	keys := map[string]keyedPackage{}
	for importPath, digit := range map[string]string{"s/narrow": "1", "s/crashed": "2", "s/passed": "3",
		"s/census": "4", "s/fresh": "5", "s/elsewhere": "6", "s/misnamed": "7", "s/another": "8", "s/malformed": "9"} {
		keys[importPath] = keyedPackage{key: keyOf(digit), directory: "./" + importPath}
	}
	shared := filepath.Join(test.TempDir(), "shared")
	if makeError := os.Mkdir(shared, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	for _, pass := range []verdictPass{
		{Key: keyOf("1"), Package: "s/narrow"},
		{Key: keyOf("2"), Package: "s/crashed"},
		{Key: keyOf("3"), Package: "s/passed"},
		{Key: keyOf("4"), Package: "s/census"},
		{Key: keyOf("a"), Package: "s/elsewhere"},
		{Key: keyOf("b"), Package: "s/unkeyed"},
	} {
		pass.PassLine = "ok  \t" + pass.Package + "\t0.010s"
		pass.Commit = commit
		if writeError := writePass(shared, pass); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for key, content := range map[string]string{
		keyOf("7"): `{"key":"` + keyOf("c") + `","package":"s/misnamed","passLine":"ok  \ts/misnamed\t0.010s",` +
			`"commit":"` + commit + `"}`,
		keyOf("8"): `{"key":"` + keyOf("8") + `","package":"s/narrow","passLine":"ok  \ts/narrow\t0.010s",` +
			`"commit":"` + commit + `"}`,
		keyOf("9"): "ok",
	} {
		if writeError := os.WriteFile(filepath.Join(shared, key+passSuffix), []byte(content+"\n"),
			0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	contradicted, said, failed := contradictedPasses(verdictPlan{keys: keys, compared: shared}, events)
	want := []verdictPass{
		{Key: keyOf("2"), Package: "s/crashed", PassLine: "ok  \ts/crashed\t0.010s", Commit: commit},
		{Key: keyOf("1"), Package: "s/narrow", PassLine: "ok  \ts/narrow\t0.010s", Commit: commit},
	}
	if !slices.Equal(contradicted, want) {
		test.Errorf("the contradicted passes are\n%+v\nwant\n%+v", contradicted, want)
	}
	wantSaid := []string{"s/another failed, and the pass under its key " + keyOf("8") + " in the shared view says " +
		"the key " + keyOf("8") + " and the package s/narrow", "s/malformed failed, and the pass under its key " +
		keyOf("9") + " in the shared view can't be read", "s/misnamed failed, and the pass under its key " +
		keyOf("7") + " in the shared view says the key " + keyOf("c")}
	if len(said) != len(wantSaid) {
		test.Fatalf("said %q, want one line opening with each of %q", said, wantSaid)
	}
	for index, line := range said {
		if !strings.HasPrefix(line, wantSaid[index]) {
			test.Errorf("said %q, want it to open with %q", line, wantSaid[index])
		}
	}
	if failed != 7 {
		test.Errorf("counted %d keyed packages failed, want the 7 that failed and are keyed", failed)
	}
}

// A merge that didn't pass whole writes no pass at all, though a package it ran passed whole: here every test that ran
// passed and go test exited 0, and the census failed the library's skip, which ends the step Failed. A fill of the
// same tree would write the other package's pass; an Integrate that didn't pass doesn't land, so it writes none.
// Mutant: an Integrate that writes on red as a fill does (the other package's pass is in the layer).
func TestWholeSuiteMergeThatDidntPassWholeWritesNoPass(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		files := maps.Clone(otherPackage)
		files["library/skipping_test.go"] = skippingTests
		merge := fixture.made.Commit(files)
		laid := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, laid, report.RunReasonIntegrate, merge, tools)
		ranWhole := "2 passed, 0 failed, 1 skipped, in 2 packages ok and 0 FAIL"
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" || !countsSaid(run.StandardOutput, 2, 0, 1, 2, 0) {
			test.Fatalf("the merge exited %d with %q, want 1, Tests Failed by the census, and %q\n%s", run.ExitCode,
				endedOf(run), ranWhole, run.Said())
		}
		saysNone := "Tests: verdicts: this Integrate didn't pass whole, so no pass is written to the layer"
		if written := passesIn(test, laid.layer); len(written) != 0 || !strings.Contains(run.StandardOutput, saysNone) {
			test.Errorf("the merge that didn't pass whole wrote %+v into its layer, want none and %q\n%s", written,
				saysNone, run.Said())
		}
	})
}

// A Preview, a proof of a pull request, writes nothing, though it ran every package and passed whole: the commit it
// judges is a pull request's test merge, which never becomes main's. Mutant: a Preview that writes as an Integrate does
// (its layer holds both passes).
func TestWholeSuiteProofWritesNoPass(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		files := maps.Clone(otherPackage)
		files[judgedPath] = "proof\n"
		proof := fixture.made.Commit(files)
		laid := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, laid, report.RunReasonPreview, proof, tools)
		bothRan := "2 passed, 0 failed, 0 skipped, in 2 packages ok and 0 FAIL"
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" || !countsSaid(run.StandardOutput, 2, 0, 0, 2, 0) {
			test.Fatalf("the proof exited %d with %q, want 0, Tests Passed and %q\n%s", run.ExitCode, endedOf(run),
				bothRan, run.Said())
		}
		if written := passesIn(test, laid.layer); len(written) != 0 {
			test.Errorf("the proof wrote %+v into its layer, want none\n%s", written, run.Said())
		}
	})
}

// A fill runs every package though the shared view holds a pass under its key, since a fill that reused one would carry
// it past the next fill, and writes the pass of its own run, never the one laid, which here names the commit before its
// own on main's line, one a merge would reuse. It says how many passes it was laid, and the first fill, laid an empty
// view, that it compares nothing. Mutants: a fill that reuses as a merge does (its test doesn't run, and its layer
// holds nothing); the laid pass written as the fill's own (its layer names the laid pass's commit); an empty view said
// as one compared.
func TestWholeSuiteFillRunsEveryPackageThoughTheSharedViewHoldsItsPass(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		first := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		emptyRun := verifyWithVerdicts(fixture, first, report.RunReasonWarm, "", tools)
		comparesNothing := "Tests: verdicts: this Warm compares nothing, since no pass is laid under any of the 1 " +
			"packages' keys"
		if emptyRun.ExitCode != 0 || len(passesIn(test, first.layer)) != 1 ||
			!strings.Contains(emptyRun.StandardOutput, comparesNothing) {
			test.Fatalf("the first fill exited %d and wrote %d passes, want 0, one and %q\n%s", emptyRun.ExitCode,
				len(passesIn(test, first.layer)), comparesNothing, emptyRun.Said())
		}
		was := passesIn(test, first.layer)[0]
		laid := was
		laid.Commit = fixture.made.Git("rev-parse", fixture.base+"^")
		if writeError := writePass(first.layer, laid); writeError != nil {
			test.Fatal(writeError)
		}
		second := verdictsLaid{shared: first.layer, layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, second, report.RunReasonWarm, "", tools)
		holdsOne := "Tests: verdicts: 1 of the 1 packages keyed have a pass laid under their key; this Warm runs " +
			"each"
		if run.ExitCode != 0 || !countsSaid(run.StandardOutput, 1, 0, 0, 1, 0) ||
			strings.Contains(run.StandardOutput, " reuses its pass ") ||
			!strings.Contains(run.StandardOutput, holdsOne) {
			test.Errorf("the second fill exited %d, want 0 with its one test run, no pass reused and %q\n%s",
				run.ExitCode, holdsOne, run.Said())
		}
		// The pass line says how long go test took, which differs from run to run.
		if again := passesIn(test, second.layer); len(again) != 1 || again[0].Key != was.Key ||
			again[0].Package != was.Package || again[0].Commit != was.Commit {
			test.Errorf("the second fill wrote %+v, want the pass of its own run, as the first's %+v", again, was)
		}
	})
}

// toolSays is the fixture's program, which says a number of sides.
func toolSays(sides string) string {
	return "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"" + sides + "\") }\n"
}

// runsTheTool is a test of the library's that runs the fixture's program with go run and holds what it says, a
// program its package doesn't import, so the package's key doesn't hold it.
const runsTheTool = "package shape\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\n" +
	"func TestToolSaysFour(test *testing.T) {\n" +
	"\tsaid, runError := exec.Command(\"go\", \"run\", \"../tool\").Output()\n" +
	"\tif runError != nil {\n\t\ttest.Fatal(runError)\n\t}\n" +
	"\tif string(said) != \"four\\n\" {\n\t\ttest.Errorf(\"the tool says %q\", said)\n\t}\n}\n"

// A package whose test runs a program its key doesn't hold runs when only that program changed, since the unit key's
// build floor reads the test's `go run` of it and keys the unit on the whole tree, so the merge fails on the test's
// own message rather than reusing a pass from before the program changed, and writes no pass. It could reuse none, and
// counts that as zero of the one keyed. Mutant: the floor left
// out of the key (the package reuses its pass and the merge passes).
func TestWholeSuiteMergeRunsAPackageWhoseTestRunsAProgramThatChanged(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		fixture.base = fixture.made.Commit(map[string]string{"tool/main.go": toolSays("four"),
			"library/runs_test.go": runsTheTool})
		filled := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		if fill := verifyWithVerdicts(fixture, filled, report.RunReasonWarm, "", tools); fill.ExitCode != 0 ||
			len(passesIn(test, filled.layer)) != 1 {
			test.Fatalf("the fill exited %d and wrote %d passes, want 0 and the library's\n%s", fill.ExitCode,
				len(passesIn(test, filled.layer)), fill.Said())
		}
		merge := fixture.made.Commit(map[string]string{"tool/main.go": toolSays("five")})
		merged := verdictsLaid{shared: filled.layer, layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, merged, report.RunReasonIntegrate, merge, tools)
		reuses := "Tests: verdicts: " + libraryPackage + " reuses its pass recorded at " + fixture.base
		none := "Tests: verdicts: 0 of the 1 packages keyed reuse a pass recorded on main; every other package runs"
		if run.ExitCode == 0 || strings.Contains(run.StandardOutput, reuses) ||
			!strings.Contains(run.StandardOutput, none) || !strings.Contains(run.StandardOutput, "Tests Failed") {
			test.Errorf("the merge exited %d, want it to fail with the library's test run and its pass not "+
				"reused\n%s", run.ExitCode, run.Said())
		}
		want := []string{"Tests PackagesReused 0", "Tests PackagesKeyed 1"}
		if counted := reuseCounted(test, run); !slices.Equal(counted, want) {
			test.Errorf("the merge that could reuse none counted %q, want %q\n%s", counted, want, run.Said())
		}
		if written := passesIn(test, merged.layer); len(written) != 0 {
			test.Errorf("the merge that failed wrote %+v into its layer, want none", written)
		}
	})
}

// Of the packages with a pass laid, a run that compares names with its seconds only the one a merge would reuse, and
// says of every other what a merge says as it runs it: a held package, whose key may leave out what a product is built
// from, one whose pass is from off main's line, and one whose pass can't be read. A package with none is said nowhere.
// Mutants: a held package's pass said as reusable; one from off the line said so; a package with no pass named.
func TestVerdictsOnlyAPassAMergeWouldReuseIsSaidToSaveItsSeconds(test *testing.T) {
	test.Parallel()
	shared := emptyDirectory(test)
	onLine, offLine := strings.Repeat("a", 40), strings.Repeat("b", 40)
	keys := map[string]keyedPackage{}
	for index, name := range []string{"free", "held", "off", "torn", "none"} {
		keys["standin/"+name] = keyedPackage{key: strings.Repeat(fmt.Sprint(index+1), 64), directory: "./" + name}
	}
	held := keys["standin/held"]
	held.held = []string{"held.go:7: an input that is a function result"}
	keys["standin/held"] = held
	for name, commit := range map[string]string{"free": onLine, "held": onLine, "off": offLine} {
		importPath := "standin/" + name
		if writeError := writePass(shared, verdictPass{Key: keys[importPath].key, Package: importPath,
			PassLine: "ok  \t" + importPath + "\t1.5s", Commit: commit}); writeError != nil {
			test.Fatal(writeError)
		}
	}
	torn := filepath.Join(shared, keys["standin/torn"].key+passSuffix)
	if writeError := os.WriteFile(torn, []byte("{"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	events := &suiteEvents{tookPackages: map[string]time.Duration{}}
	for importPath := range keys {
		events.tookPackages[importPath] = 1500 * time.Millisecond
	}
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	step := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: func(stepContext *steward.Context) error {
		sayLaid(stepContext, verdictPlan{keys: keys, compared: shared, onLine: func(commit string) (bool, error) {
			return commit == onLine, nil
		}}, events)
		return nil
	}}
	run := verifyOnTheRoad(fixture, step, report.RunReasonIntegrate, merge, noTools(test))
	said := []string{}
	for line := range strings.Lines(run.StandardOutput) {
		if laid, isVerdict := strings.CutPrefix(line, "Tests: verdicts: "); isVerdict {
			said = append(said, strings.TrimSpace(laid))
		}
	}
	want := []string{
		"standin/free has a pass laid, recorded at " + onLine + ", that a merge would reuse: 1.5 s of work, not of " +
			"the merge's time",
		"in a merge, standin/held runs: at 1 sites its tests give a product inputs the floor can't read",
		"in a merge, standin/off runs: its pass is from " + offLine + ", which isn't on main's first-parent line",
		"in a merge, standin/torn runs: its pass in the shared view can't be read",
	}
	if len(said) != len(want) || !slices.EqualFunc(said, want, strings.HasPrefix) {
		test.Errorf("the run says\n%s\nwant lines that open\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
}

// A merge reuses a pass only when it is there under the package's own key, reads whole, names that key and that
// package, and comes from a fill on main's first-parent line from the base; every other pass runs its package, and a
// pass that is there and can't be trusted is said. Mutants: a pass looked up by its package (the pass under another
// key is reused); the key it names left unread (the pass naming another key is reused); the commit's line left unread
// (the pass from off the line is reused); a line that can't be read taken as on it.
func TestVerdictsReuseOnlyAPassUnderTheKeyFromMainsLine(test *testing.T) {
	test.Parallel()
	const key = "1111111111111111111111111111111111111111111111111111111111111111"
	const otherKey = "2222222222222222222222222222222222222222222222222222222222222222"
	const onMain = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const offMain = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const passLine = "ok  \t" + libraryPackage + "\t0.004s"
	const unreadable = "unreadable"
	passOf := func(key string, importPath string, commit string) string {
		encoded, encodeError := json.Marshal(verdictPass{Key: key, Package: importPath, PassLine: passLine,
			Commit: commit})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		return string(encoded)
	}
	for _, row := range []struct {
		name   string
		files  map[string]string
		line   string
		reused bool
		says   string
	}{
		{"a pass under its key from main's line", map[string]string{key: passOf(key, libraryPackage, onMain)}, "",
			true, ""},
		{"no pass", map[string]string{}, "", false, ""},
		{"a pass under another key", map[string]string{otherKey: passOf(otherKey, libraryPackage, onMain)}, "",
			false, ""},
		{"a pass naming another key", map[string]string{key: passOf(otherKey, libraryPackage, onMain)}, "", false,
			"says the key " + otherKey},
		{"a pass of another package", map[string]string{key: passOf(key, "standin/other", onMain)}, "", false,
			"the package standin/other"},
		{"a pass from off main's line", map[string]string{key: passOf(key, libraryPackage, offMain)}, "", false,
			"isn't on main's first-parent line"},
		{"a line that can't be read", map[string]string{key: passOf(key, libraryPackage, onMain)}, unreadable,
			false, "the history answered nothing"},
		{"a pass that isn't JSON", map[string]string{key: "ok"}, "", false, "can't be read"},
		{"a pass with a field it doesn't know", map[string]string{key: strings.TrimSuffix(passOf(key,
			libraryPackage, onMain), "}") + `,"seconds":3}`}, "", false, "unknown field"},
		{"a pass whose commit is short", map[string]string{key: passOf(key, libraryPackage, onMain[:12])}, "",
			false, "isn't named whole"},
	} {
		shared := filepath.Join(test.TempDir(), "shared")
		if makeError := os.Mkdir(shared, 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		for name, content := range row.files {
			if writeError := os.WriteFile(filepath.Join(shared, name+passSuffix), []byte(content+"\n"),
				0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		onLine := func(commit string) (bool, error) {
			if row.line == unreadable {
				return false, errors.New("the history answered nothing")
			}
			return commit == onMain, nil
		}
		keys := map[string]keyedPackage{libraryPackage: {key: key, directory: "./library"}}
		reused, said := reusableOf(keys, shared, onLine)
		if row.reused != (len(reused) == 1) {
			test.Errorf("%s: reused %+v, want reused %v", row.name, reused, row.reused)
		}
		if row.reused && (reused[0].directory != "./library" || reused[0].pass.Commit != onMain ||
			reused[0].pass.PassLine != passLine) {
			test.Errorf("%s: reused %+v, want ./library with its pass", row.name, reused[0])
		}
		if row.says == "" && len(said) != 0 || row.says != "" && (len(said) != 1 ||
			!strings.Contains(said[0], row.says)) {
			test.Errorf("%s: said %q, want one line saying %q", row.name, said, row.says)
		}
	}
}

// A package a product input the floor can't read holds from reuse (unit_key's Result.Held) never reuses a pass, though
// the pass is there under its key from main's line, and the step says why, naming the first such site; the same
// package held by nothing reuses it. Mutant: the reuse refusal dropped, and the held package reuses its pass.
func TestVerdictsReuseNoPassOfAPackageAProductInputHolds(test *testing.T) {
	test.Parallel()
	const key = "1111111111111111111111111111111111111111111111111111111111111111"
	const onMain = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const site = "a product input the floor can't read: x_test.go:3 (build_cache.Inputs.Files in TestX) unread"
	shared := filepath.Join(test.TempDir(), "shared")
	if makeError := os.Mkdir(shared, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	encoded, encodeError := json.Marshal(verdictPass{Key: key, Package: libraryPackage,
		PassLine: "ok  \t" + libraryPackage + "\t0.004s", Commit: onMain})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(filepath.Join(shared, key+passSuffix), append(encoded, '\n'), 0o644); writeError !=
		nil {
		test.Fatal(writeError)
	}
	onLine := func(commit string) (bool, error) {
		return commit == onMain, nil
	}
	held := map[string]keyedPackage{libraryPackage: {key: key, directory: "./library", held: []string{site}}}
	reused, said := reusableOf(held, shared, onLine)
	if len(reused) != 0 {
		test.Errorf("a held package reused %+v, want it to run", reused)
	}
	if len(said) != 1 || !strings.Contains(said[0], "reuses no pass until a whole traced run of it reads nothing "+
		"outside its key") || !strings.Contains(said[0], site) {
		test.Errorf("said %q, want one line saying the package reuses no pass, naming %q", said, site)
	}
	free := map[string]keyedPackage{libraryPackage: {key: key, directory: "./library"}}
	if reused, said := reusableOf(free, shared, onLine); len(reused) != 1 || len(said) != 0 {
		test.Errorf("the package held by nothing reused %+v and said %q, want its pass reused", reused, said)
	}
}

// main's first-parent line from a base holds the base and each first parent below it, and never a commit a merge
// brought in as its second parent. Mutant: the line read without --first-parent (the side branch's commit is on it).
func TestVerdictsFirstParentLineHoldsMainsCommitsAlone(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	first := made.Commit(map[string]string{"main.txt": "first\n"})
	trunk := made.Git("rev-parse", "--abbrev-ref", "HEAD")
	made.Git("checkout", "--quiet", "-b", "side")
	side := made.Commit(map[string]string{"side.txt": "side\n"})
	made.Git("checkout", "--quiet", trunk)
	second := made.Commit(map[string]string{"main.txt": "second\n"})
	made.Git("merge", "--quiet", "--no-ff", "--no-edit", "side")
	base := made.Git("rev-parse", "HEAD")
	onLine := firstParentLine(filepath.Join(made.Root, ".git"), base)
	for commit, want := range map[string]bool{first: true, second: true, base: true, side: false} {
		on, lineError := onLine(commit)
		if lineError != nil || on != want {
			test.Errorf("%s is on the line: %v (%v), want %v", commit, on, lineError, want)
		}
	}
	if _, lineError := firstParentLine(filepath.Join(made.Root, ".git"), strings.Repeat("c", 40))(first); lineError ==
		nil {
		test.Error("a base the history doesn't hold read a line, want an error")
	}
}

// A fill's passes are the keyed packages that passed whole: the package's own pass with go test's ok line, no test of
// it failed and no skip of it the census failed, each naming the fill's commit; and each written to the layer reads
// back as the pass under its key, the layer made by the write, since a Linux runner makes no layer but go's. Mutants:
// a package with a failed test given a pass (its subtest's fail left unread); a package the census failed given one;
// the layer left unmade (the write finds no directory).
func TestVerdictsFillPassesThePackagesThatPassedWhole(test *testing.T) {
	test.Parallel()
	stream := strings.Join([]string{
		`{"Action":"pass","Package":"s/whole","Test":"TestA"}`,
		`{"Action":"output","Package":"s/whole","Output":"PASS\n"}`,
		`{"Action":"output","Package":"s/whole","Output":"ok  \ts/whole\t0.010s\n"}`,
		`{"Action":"pass","Package":"s/whole"}`,
		`{"Action":"fail","Package":"s/failed","Test":"TestB/inner"}`,
		`{"Action":"pass","Package":"s/failed","Test":"TestB"}`,
		`{"Action":"output","Package":"s/failed","Output":"ok  \ts/failed\t0.010s\n"}`,
		`{"Action":"pass","Package":"s/failed"}`,
		`{"Action":"skip","Package":"s/skipped","Test":"TestC"}`,
		`{"Action":"output","Package":"s/skipped","Output":"ok  \ts/skipped\t0.010s\n"}`,
		`{"Action":"pass","Package":"s/skipped"}`,
		`{"Action":"output","Package":"s/unkeyed","Output":"ok  \ts/unkeyed\t0.010s\n"}`,
		`{"Action":"pass","Package":"s/unkeyed"}`,
	}, "\n") + "\n"
	events := &suiteEvents{}
	// Ignored: suiteEvents' Write never fails.
	_, _ = events.Write([]byte(stream))
	events.flush()
	events.censusFailing = map[string]bool{"s/skipped": true}
	commit := strings.Repeat("a", 40)
	plan := verdictPlan{
		keys: map[string]keyedPackage{
			"s/whole":   {key: strings.Repeat("1", 64), directory: "./s/whole"},
			"s/failed":  {key: strings.Repeat("2", 64), directory: "./s/failed"},
			"s/skipped": {key: strings.Repeat("3", 64), directory: "./s/skipped"},
		},
		layer:  filepath.Join(test.TempDir(), "caches", "verdicts"),
		commit: commit,
	}
	passes := passesOf(plan, events)
	want := []verdictPass{{Key: strings.Repeat("1", 64), Package: "s/whole", PassLine: "ok  \ts/whole\t0.010s",
		Commit: commit}}
	if !slices.Equal(passes, want) {
		test.Fatalf("the fill's passes are %+v, want %+v", passes, want)
	}
	if writeError := writePass(plan.layer, passes[0]); writeError != nil {
		test.Fatal(writeError)
	}
	if written := passesIn(test, plan.layer); !slices.Equal(written, want) {
		test.Errorf("the layer holds %+v, want %+v", written, want)
	}
}

// The reuse stage takes the packages handed it out of the suite's list, each by its whole `./<path>`, so a package
// inside a reused one, or holding one, stays; and with every package taken out it builds and vets and ends, running no
// test. The test runs bash over the stage, go a function that says what it was asked, with a `PATH` naming an empty
// directory: bash itself runs by the absolute path toolchain.Command resolved, builtins and the script's functions need
// no `PATH`, and any other program, a real go among them, fails to start and says so on standard error, which fails the
// test. A program named by its path from the root would start all the same, and a builtin can read a file, so the
// stage's text is read first (stageReach) and one that names either fails the test. Mutants: a package matched as a
// prefix of a reused one's path (./library leaves with ./library/inner); the stage that ends with every package gone
// left out (go test runs with no package); the stage running a program (`mkdir x` after it); the go function dropped;
// the stage running `/bin/mkdir x`; the stage holding a `source` line.
func TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun(test *testing.T) {
	test.Parallel()
	stage := strings.TrimPrefix(reusingSuiteScript, suiteScript[:strings.Index(suiteScript, "sandboxed_products")])
	if stage == reusingSuiteScript {
		test.Fatalf("the reusing script doesn't open as the suite's does\n%s", reusingSuiteScript)
	}
	stage, _, _ = strings.Cut(stage, "sandboxed_products")
	if reach := stageReach(stage); reach != "" {
		test.Fatalf("the reuse stage %s, which the empty PATH doesn't stop:\n%s", reach, stage)
	}
	script := "set -- 1 2 3 4 5 6 7 8 \"$1\"\ngo() { echo \"go $*\"; }\n" +
		"packages=\" ./library ./library/inner ./other\"\n" + stage + "echo \"packages:$packages\"\n"
	emptyDirectory := test.TempDir()
	for _, row := range []struct {
		name   string
		reused string
		want   string
	}{
		{"none", "", "packages: ./library ./library/inner ./other\n"},
		{"one", "./library", "packages: ./library/inner ./other\n"},
		{"one inside another", "./library/inner", "packages: ./library ./other\n"},
		{"every one", "./other ./library/inner ./library", "go build ./...\ngo vet ./...\n"},
	} {
		command := toolchain.Command("bash", "-c", script, "stage", row.reused)
		if command.Err != nil {
			test.Fatal(command.Err)
		}
		command.Env = []string{"PATH=" + emptyDirectory}
		var standardError strings.Builder
		command.Stderr = &standardError
		said, runError := command.Output()
		if runError != nil || string(said) != row.want || standardError.Len() != 0 {
			test.Errorf(
				"%s: the stage said %q and %q on standard error (%v), want %q and nothing on standard error",
				row.name,
				said,
				standardError.String(),
				runError,
				row.want,
			)
		}
	}
}

// stageRootPath is a path from the root as a shell word begins one: at the start of the text or a line, or after a
// blank, `=`, `:`, a quote, `(`, `;`, `|` or `&`.
var stageRootPath = regexp.MustCompile(`(^|[\s=:'"(;|&])/`)

// stageReadingWords are the builtins that read a file, or run text as code: source and `.` read a script, read,
// mapfile and readarray read lines, eval runs words, enable -f loads a shared object, history -r reads a history file.
var stageReadingWords = []string{"source", ".", "read", "mapfile", "readarray", "eval", "enable", "history"}

// stageReach is what a stage's text could reach past an empty `PATH`, or "": a path from the root, which starts a
// program wherever `PATH` points; a `<` anywhere, a redirection or a here-document reading a file or text; or a word
// naming a builtin of stageReadingWords. It reads the text as written, word by word, so it can't see what a variable
// holds or what an expansion builds at run time: the stage's words are its own constants, and the test hands it only
// fixed arguments and a `PATH` naming an empty directory.
func stageReach(text string) string {
	if location := stageRootPath.FindStringIndex(text); location != nil {
		line := text[strings.LastIndex(text[:location[1]], "\n")+1:]
		line, _, _ = strings.Cut(line, "\n")
		return fmt.Sprintf("names a path from the root (%q)", strings.TrimSpace(line))
	}
	if strings.Contains(text, "<") {
		return "holds a <, which reads a file or text"
	}
	for _, word := range strings.FieldsFunc(text, func(character rune) bool {
		return strings.ContainsRune(" \t\n;|&(){}`\"'", character)
	}) {
		if slices.Contains(stageReadingWords, word) {
			return fmt.Sprintf("holds %s, a builtin that reads a file or runs text", word)
		}
	}
	return ""
}

// The stage's scan refuses a path from the root wherever a word begins one, a `<`, and a builtin that reads, and passes
// words that only look alike. Mutants: the root path's leading characters narrowed to a blank, and x=/bin/mkdir
// passes; the word list without `.`, and `. ./lib.sh` passes.
func TestTheStageScanRefusesARootPathAReadAndAReadingBuiltin(test *testing.T) {
	test.Parallel()
	for _, text := range []string{
		"/bin/mkdir x\n",
		"go build ./... && /bin/mkdir x\n",
		"x=/bin/mkdir\n$x d\n",
		"PATH=/bin mkdir x\n",
		"\"/bin/mkdir\" x\n",
		"source ./lib.sh\n",
		". ./lib.sh\n",
		"while read line; do :; done\n",
		"packages=$(echo x) < input\n",
		"cat <<EOF\nx\nEOF\n",
		"eval \"$1\"\n",
	} {
		if stageReach(text) == "" {
			test.Errorf("the scan passed %q, which reaches past an empty PATH", text)
		}
	}
	for _, text := range []string{
		"go build ./... || exit 3\n",
		"for package in $packages; do\n\tcase \"$reused\" in\n\t\t*\" $package \"*) ;;\n\tesac\ndone\n",
		"if [ -z \"$packages\" ]; then\n\texit 0\nfi\n",
		"echo \"packages:$packages\" # a reader's note\n",
	} {
		if reach := stageReach(text); reach != "" {
			test.Errorf("the scan refused %q: it %s", text, reach)
		}
	}
}

// The verdicts cache is laid as the products are, under its own name, and taken as they are: both its variables or
// neither. Mutant: the cache read under the products' variables.
func TestVerdictsCacheIsTakenAsTheProductCacheIs(test *testing.T) {
	test.Parallel()
	sharedVariable, layerVariable := cacheVariables(verdictCacheName)
	if sharedVariable != "LOOM_CACHE_VERDICTS_SHARED" || layerVariable != "LOOM_CACHE_VERDICTS_LAYER" {
		test.Fatalf("the verdicts cache's variables are %s and %s", sharedVariable, layerVariable)
	}
	shared, layer, notTaken := layeredCacheOf(verdictCacheName, verdictsLaid{shared: "/run/verdicts/"}.lookup)
	if shared != "" || layer != "" || notTaken == nil || !strings.Contains(notTaken.Error(), "both or neither") {
		test.Errorf("a shared view alone answered %q, %q and %v, want neither and why", shared, layer, notTaken)
	}
	shared, layer, notTaken = layeredCacheOf(verdictCacheName,
		verdictsLaid{shared: "/run/verdicts/", layer: "/scratch/verdicts"}.lookup)
	if shared != "/run/verdicts" || layer != "/scratch/verdicts" || notTaken != nil {
		test.Errorf("both answered %q, %q and %v, want both, cleaned", shared, layer, notTaken)
	}
}
