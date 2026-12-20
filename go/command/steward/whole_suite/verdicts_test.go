package whole_suite

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/compiler/toolchain"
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
	step := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: tests(fixture.block, laid.lookup)}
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

// passedTests is how the step says its run of one package's one test that passed.
const passedTests = "Tests: 1 passed, 0 failed, 0 skipped, in 1 packages ok and 0 FAIL"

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
// package it reused. Mutants: an Integrate's pass naming another commit than the one it judged (the base); a merge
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
			!strings.Contains(fill.StandardOutput, passedTests) {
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
		reuses := "Tests: verdicts: " + libraryPackage + " reuses its pass recorded at " + fixture.base +
			", and leaves the run: ok  \t" + libraryPackage + "\t"
		if !strings.Contains(run.StandardOutput, reuses) {
			test.Errorf("the merge doesn't say %q\n%s", reuses, run.Said())
		}
		if !strings.Contains(run.Said(), "sandboxed-job: products settled for ./other\n") ||
			!strings.Contains(run.StandardOutput, passedTests) {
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
// the merge. The same merge with the replay a runner gives by default reuses the pass. Mutants: the replay check
// dropped (the None merge reuses the pass, and its package leaves the run); a None merge that writes nothing (its
// layer is empty).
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
		step := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: tests(fixture.block, laid.lookup)}
		none := verifyOnTheRoadWith(fixture, step, report.RunReasonIntegrate, merge, tools,
			map[string]string{steward.VariableReplay: string(steward.ReplayNone)})
		saysNone := "Tests: verdicts: STEWARD_REPLAY is None, so this run reads nothing kept: no pass recorded on " +
			"main is reused, and every package runs"
		bothRan := "Tests: 2 passed, 0 failed, 0 skipped, in 2 packages ok and 0 FAIL"
		if none.ExitCode != 0 || !strings.Contains(none.StandardOutput, saysNone) ||
			strings.Contains(none.StandardOutput, " reuses its pass ") ||
			!strings.Contains(none.StandardOutput, bothRan) {
			test.Errorf("the merge with replay None exited %d, want 0 with %q, no pass reused, and %q\n%s",
				none.ExitCode, bothRan, saysNone, none.Said())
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
		ranWhole := "Tests: 2 passed, 0 failed, 1 skipped, in 2 packages ok and 0 FAIL"
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" || !strings.Contains(run.StandardOutput, ranWhole) {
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
		bothRan := "Tests: 2 passed, 0 failed, 0 skipped, in 2 packages ok and 0 FAIL"
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" || !strings.Contains(run.StandardOutput, bothRan) {
			test.Fatalf("the proof exited %d with %q, want 0, Tests Passed and %q\n%s", run.ExitCode, endedOf(run),
				bothRan, run.Said())
		}
		if written := passesIn(test, laid.layer); len(written) != 0 {
			test.Errorf("the proof wrote %+v into its layer, want none\n%s", written, run.Said())
		}
	})
}

// A fill runs every package though the shared view holds a pass under its key, since a fill that reused one would
// carry it past the next fill, and writes the pass again from its own run. Mutant: a fill that reuses as a merge does
// (its test doesn't run, and its layer holds nothing).
func TestWholeSuiteFillRunsEveryPackageThoughTheSharedViewHoldsItsPass(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		layManifest(test, fixture.block)
		first := verdictsLaid{shared: emptyDirectory(test), layer: emptyDirectory(test)}
		if run := verifyWithVerdicts(fixture, first, report.RunReasonWarm, "", tools); run.ExitCode != 0 ||
			len(passesIn(test, first.layer)) != 1 {
			test.Fatalf("the first fill exited %d and wrote %d passes, want 0 and one\n%s", run.ExitCode,
				len(passesIn(test, first.layer)), run.Said())
		}
		second := verdictsLaid{shared: first.layer, layer: emptyDirectory(test)}
		run := verifyWithVerdicts(fixture, second, report.RunReasonWarm, "", tools)
		if run.ExitCode != 0 || !strings.Contains(run.StandardOutput, passedTests) ||
			strings.Contains(run.StandardOutput, " reuses its pass ") {
			test.Errorf("the second fill exited %d, want 0 with its one test run and no pass reused\n%s",
				run.ExitCode, run.Said())
		}
		// The pass line says how long go test took, which differs from run to run.
		was := passesIn(test, first.layer)[0]
		if again := passesIn(test, second.layer); len(again) != 1 || again[0].Key != was.Key ||
			again[0].Package != was.Package || again[0].Commit != was.Commit {
			test.Errorf("the second fill wrote %+v, want the pass the first wrote, %+v", again, was)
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
// own message rather than reusing a pass from before the program changed, and writes no pass. Mutant: the floor left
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
		if written := passesIn(test, merged.layer); len(written) != 0 {
			test.Errorf("the merge that failed wrote %+v into its layer, want none", written)
		}
	})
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
// back as the pass under its key. Mutants: a package with a failed test given a pass (its subtest's fail left
// unread); a package the census failed given one.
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
		layer:  test.TempDir(),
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
// test. Mutants: a package matched as a prefix of a reused one's path (./library leaves with ./library/inner); the
// stage that ends with every package gone left out (go test runs with no package); the stage running a program
// (`mkdir x` after it); the go function dropped.
func TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun(test *testing.T) {
	test.Parallel()
	stage := strings.TrimPrefix(reusingSuiteScript, suiteScript[:strings.Index(suiteScript, "sandboxed_products")])
	if stage == reusingSuiteScript {
		test.Fatalf("the reusing script doesn't open as the suite's does\n%s", reusingSuiteScript)
	}
	stage, _, _ = strings.Cut(stage, "sandboxed_products")
	script := "set -- 1 2 3 4 5 6 \"$1\"\ngo() { echo \"go $*\"; }\npackages=\" ./library ./library/inner ./other\"\n" +
		stage + "echo \"packages:$packages\"\n"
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
