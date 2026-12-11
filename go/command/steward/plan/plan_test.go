package plan

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// Each test builds its own repository under its temporary directory, with git's environment from toolchain, which
// reads no configuration but the repository's own, and an identity and clock of the test's, so nothing of the
// machine's git reaches it. The checkout is the candidate's, as a runner hands the steward one.

// fixture is a repository a test writes commits into, its checkout at root.
type fixture struct {
	test *testing.T
	root string
}

// newFixture makes an empty repository under the test's temporary directory.
func newFixture(test *testing.T) fixture {
	test.Helper()
	made := fixture{test: test, root: test.TempDir()}
	made.git("init", "--quiet")
	return made
}

// git runs git in the repository, failing the test when it fails, and is its standard output, trimmed.
func (made fixture) git(arguments ...string) string {
	made.test.Helper()
	command := toolchain.GitCommandIn(made.root, arguments...)
	command.Env = append(command.Env, "TZ=UTC", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	output, runError := command.CombinedOutput()
	if runError != nil {
		made.test.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
	}
	return strings.TrimSpace(string(output))
}

// commit writes files, removes removed, commits every change, and is the commit's full name.
func (made fixture) commit(files map[string]string, removed ...string) string {
	made.test.Helper()
	for name, content := range files {
		full := filepath.Join(made.root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			made.test.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			made.test.Fatal(writeError)
		}
	}
	for _, name := range removed {
		if removeError := os.Remove(filepath.Join(made.root, filepath.FromSlash(name))); removeError != nil {
			made.test.Fatal(removeError)
		}
	}
	made.git("add", "--all")
	made.git("commit", "--quiet", "--allow-empty", "--message", "change")
	return made.git("rev-parse", "HEAD")
}

// change is the change from base to candidate in the fixture's repository.
func (made fixture) change(base string, candidate string) gate.Change {
	return gate.Change{Base: base, Candidate: candidate, Repository: made.root}
}

// judged is what the checks read of the change from base to candidate, with the checkout at root.
func (made fixture) judged(base string, candidate string) judged {
	made.test.Helper()
	git := made.change(base, candidate).Git()
	changes, changesError := gate.ReadChangedPaths(git, base, candidate)
	if changesError != nil {
		made.test.Fatal(changesError)
	}
	return judged{root: made.root, git: git, base: base, candidate: candidate, changes: changes}
}

// places are each finding as its file, its line when it has one, and its rule, sorted.
func places(findings []report.Finding) []string {
	var listed []string
	for _, finding := range findings {
		place := "."
		if finding.File != nil {
			place = *finding.File
		}
		if finding.Line != nil {
			place = fmt.Sprintf("%s:%d", place, *finding.Line)
		}
		listed = append(listed, place+" "+finding.Rule)
	}
	slices.Sort(listed)
	return listed
}

// goModule is the go.mod of every fixture's module.
const goModule = "module example.com/standin\n\ngo 1.24\n"

// formatted and unformatted are a Go file gofmt leaves alone and one it changes.
const (
	formatted   = "package standin\n\nfunc Formatted() int { return 1 }\n"
	unformatted = "package standin\n\nfunc   Unformatted() int {\nreturn 1\n}\n"
)

// gofmt names every .go file the change adds, changes or renames into a checked tree that gofmt would change, a file
// it can't parse on its line, and nothing else: not a deleted file, not a formatted one, not one in a tree the line's
// gofmt skips.
func TestGofmtNamesEveryFileTheChangeLeavesUnformatted(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":                       goModule,
		"changed.go":                   formatted,
		"deleted.go":                   unformatted,
		"go/performance/game/moved.go": unformatted,
		"unchanged.go":                 unformatted,
		"documentation/doc.md":         "words\n",
	})
	candidate := made.commit(map[string]string{
		"changed.go":                         unformatted,
		"added.go":                           unformatted,
		"clean.go":                           formatted,
		"broken.go":                          "package standin\n\nfunc Broken( {\n",
		"adamic/language/upstream/theirs.go": unformatted,
		"moved_out_of_the_game.go":           unformatted,
		"documentation/unrelated.md":         "more words\n",
	}, "deleted.go", "go/performance/game/moved.go")
	found, checkError := checkGofmt(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"added.go Gofmt",
		"broken.go:3 GofmtUnparsed",
		"changed.go Gofmt",
		"moved_out_of_the_game.go Gofmt",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("gofmt found %v, want %v", got, want)
	}
}

// compilerFixture is a module whose one package, imports, references the compiler, with the declarations Map reads,
// committed so tracked.Files lists it.
func compilerFixture(test *testing.T) (fixture, string) {
	test.Helper()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":                         goModule,
		"imports/imports.go":             "package imports\n\nconst compiler = \"github.com/system-inc/adamic/go/compiler/lower\"\n",
		"clean/clean.go":                 "package clean\n",
		compiler_census.DeclarationsPath: "{\"version\": 1, \"edges\": {}, \"launchers\": {}}\n",
	})
	return made, base
}

// derivedMap is the compiler map compiler_census.Map derives at the fixture's checkout.
func derivedMap(test *testing.T, made fixture) compiler_census.CompilerMap {
	test.Helper()
	derived, mapError := compiler_census.Map(made.root)
	if mapError != nil {
		test.Fatal(mapError)
	}
	return derived
}

// encodedMap is a compiler map as its file holds it.
func encodedMap(test *testing.T, compilerMap compiler_census.CompilerMap) string {
	test.Helper()
	encoded, encodeError := compilerMap.Encoded()
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return string(encoded)
}

// The compiler map is read both ways: a package the census derives that the map doesn't name (as
// go/progress/drivers/scanner was), an entry the census no longer derives, and an entry whose list differs are each a
// red, and a map that is what the census writes is none. Mutant: the check reads one direction only, and the missing
// consumer goes unnamed.
func TestTheCompilerMapIsReadBothWays(test *testing.T) {
	test.Parallel()
	made, _ := compilerFixture(test)
	derived := derivedMap(test, made)
	made.commit(map[string]string{compiler_census.MapPath: encodedMap(test, derived)})
	clean, cleanError := checkCompilerMap(made.root)
	if cleanError != nil {
		test.Fatal(cleanError)
	}
	if len(clean.reds) != 0 {
		test.Errorf("the map the census writes found %v, want nothing", places(clean.reds))
	}

	stale := compiler_census.CompilerMap{Version: 1, Packages: map[string][]string{}, Launchers: derived.Launchers}
	for directory, dependencies := range derived.Packages {
		stale.Packages[directory] = dependencies
	}
	delete(stale.Packages, "imports")
	stale.Packages["retired"] = slices.Clone(compiler_census.Compiler)
	stale.Packages["go/compiler/load"] = []string{"go/compiler/lower"}
	made.commit(map[string]string{compiler_census.MapPath: encodedMap(test, stale)})
	found, checkError := checkCompilerMap(made.root)
	if checkError != nil {
		test.Fatal(checkError)
	}
	text, readError := os.ReadFile(filepath.Join(made.root, filepath.FromSlash(compiler_census.MapPath)))
	if readError != nil {
		test.Fatal(readError)
	}
	retiredLine, _ := lineOf(string(text), `"retired":`, 1)
	loadLine, _ := lineOf(string(text), `"go/compiler/load":`, 1)
	want := []string{
		compiler_census.MapPath + " CompilerPackageMissing",
		fmt.Sprintf("%s:%d CompilerPackageDiffers", compiler_census.MapPath, loadLine),
		fmt.Sprintf("%s:%d CompilerPackageUngenerated", compiler_census.MapPath, retiredLine),
	}
	slices.Sort(want)
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("the stale map found %v, want %v", got, want)
	}
	if !slices.ContainsFunc(found.reds, func(finding report.Finding) bool {
		return finding.Rule == "CompilerPackageMissing" &&
			strings.HasPrefix(finding.Message, "packages: imports is missing")
	}) {
		test.Errorf("no red names imports as the missing consumer: %v", found.reds)
	}
}

// A difference's line is its entry's under its own section, so a launcher that is a package's key too (as
// go/progress/lane is) is named on its launcher's line, and an entry the map lacks has no line.
func TestADifferenceIsNamedOnItsEntrysLine(test *testing.T) {
	test.Parallel()
	text := "{\n" +
		"    \"launchers\": {\n" +
		"        \"go/progress/lane\": {\"runs\": [\"python3\"], \"why\": \"shards\"}\n" +
		"    },\n" +
		"    \"packages\": {\n" +
		"        \"go/progress/lane\": [\"go/progress/adapted_tree\"]\n" +
		"    },\n" +
		"    \"version\": 1\n" +
		"}\n"
	for _, each := range []struct {
		difference compiler_census.Difference
		line       uint64
		held       bool
	}{
		{
			difference: compiler_census.Difference{
				Kind:      compiler_census.LauncherDiffers,
				Directory: "go/progress/lane",
			},
			line: 3,
			held: true,
		},
		{
			difference: compiler_census.Difference{
				Kind:      compiler_census.PackageDiffers,
				Directory: "go/progress/lane",
			},
			line: 6,
			held: true,
		},
		{difference: compiler_census.Difference{Kind: compiler_census.PackageMissing, Directory: "imports"}},
	} {
		line, held := entryLine(text, each.difference)
		if line != each.line || held != each.held {
			test.Errorf("%s is on line %d (%t), want %d (%t)", each.difference, line, held, each.line, each.held)
		}
	}
}

// readsFixture is a module whose package reader declares three reads: one live, one whose glob matches nothing, and
// one plain path naming nothing; its executors.txt holds the live line and a line no comment declares.
func readsFixture(test *testing.T) (fixture, string) {
	test.Helper()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod": goModule,
		"reader/reader_test.go": "package reader\n\n" +
			"// Reads: data/*.txt\n" +
			"// Reads: gone/*.txt\n" +
			"// Reads paths: missing/directory\n" +
			"const s = \"// Reads: in/a/string\"\n",
		"data/nested/a.txt":                       "a\n",
		"testdata/fixture.go":                     "package fixture\n\n// Reads: nowhere/*\n",
		"go/command/steward/policy/executors.txt": "reads reader data/*.txt\nreads reader old/*.txt\n",
	})
	return made, base
}

// Reads names each line executors.txt holds that no comment declares, each line a comment declares that it lacks,
// and each comment whose glob matches no tracked path on the comment's own line, while a glob whose * spans
// directories matches, words in a string are no comment, and testdata's comments are no package's.
func TestReadsNamesDriftAndDeadGlobs(test *testing.T) {
	test.Parallel()
	made, base := readsFixture(test)
	found, checkError := checkReads(made.judged(base, base))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"go/command/steward/policy/executors.txt ReadsLineMissing",
		"go/command/steward/policy/executors.txt ReadsLineMissing",
		"go/command/steward/policy/executors.txt:2 ReadsLineUndeclared",
		"reader/reader_test.go:4 ReadsDead",
		"reader/reader_test.go:5 ReadsDead",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("reads found %v, want %v", got, want)
	}
}

// A dead comment is exempt when an allow line of the base's executors.txt names its package and its glob, and only
// then: an allow without its why exempts nothing, and one the candidate adds can't count, since a change can't exempt
// itself. Mutant: the allows are read at the candidate, and missing/directory goes unnamed.
func TestReadsExemptsADeadCommentOnlyByTheBasesAllowLine(test *testing.T) {
	test.Parallel()
	made, _ := readsFixture(test)
	executors := "reads reader data/*.txt\nreads reader old/*.txt\n" +
		"# allow: reader gone/*.txt: the test asks for it on purpose\n" +
		"# allow: reader missing/directory\n"
	base := made.commit(map[string]string{"go/command/steward/policy/executors.txt": executors})
	candidate := made.commit(map[string]string{
		"go/command/steward/policy/executors.txt": executors +
			"# allow: reader missing/directory: the candidate's own\n",
	})
	found, checkError := checkReads(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	var dead []report.Finding
	for _, finding := range found.reds {
		if finding.Rule == "ReadsDead" {
			dead = append(dead, finding)
		}
	}
	if got, want := places(dead), []string{"reader/reader_test.go:5 ReadsDead"}; !slices.Equal(got, want) {
		test.Errorf("reads found %v dead, want %v", got, want)
	}
}

// coverageFixture is a base and a candidate on it that moves the package old/thing to new/thing, deletes the package
// gone and a document no package owns, changes and adds files of the package keep, adds a note an inert rule of the
// base's executors.txt covers and a stray file nothing covers, and adds a rule to executors.txt that would cover the
// stray, which can't count, since the rules are read at the base.
func coverageFixture(test *testing.T) (fixture, string, string) {
	test.Helper()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":                                  goModule,
		"old/thing/thing.go":                      "package thing\n\n// Thing is a thing.\nfunc Thing() int { return 1 }\n",
		"old/thing/testdata/input.txt":            "input\n",
		"gone/gone.go":                            "package gone\n",
		"keep/keep.go":                            "package keep\n",
		"darwin_only/apple.go":                    "//go:build darwin\n\npackage darwin_only\n",
		"documentation/a.md":                      "a\n",
		"go/command/steward/policy/executors.txt": "inert notes/*\n",
	})
	candidate := made.commit(map[string]string{
		"new/thing/thing.go":                      "package thing\n\n// Thing is a thing.\nfunc Thing() int { return 1 }\n",
		"new/thing/testdata/input.txt":            "input\n",
		"keep/keep.go":                            "package keep\n\n// Kept is kept.\nconst Kept = 1\n",
		"keep/extra.txt":                          "extra\n",
		"darwin_only/apple.txt":                   "an apple\n",
		"notes/note.md":                           "a note\n",
		"stray.txt":                               "stray\n",
		"go/command/steward/policy/executors.txt": "inert notes/*\ninert stray.txt\n",
	}, "old/thing/thing.go", "old/thing/testdata/input.txt", "gone/gone.go", "documentation/a.md")
	return made, base, candidate
}

// Coverage owns a path the candidate holds by its package there, a package on any platform among them, and a path
// the change deleted by its package at the base, so a moved package's old paths are covered and the move is a note,
// as a deleted package is. A path no package owns is covered only by a rule of the base's executors.txt, so a
// candidate can't cover itself, and every other path is named. Mutant: deleted paths owned at the candidate alone,
// and old/thing's and gone's paths go red.
func TestCoverageOwnsADeletedPathByItsPackageAtTheBase(test *testing.T) {
	test.Parallel()
	made, base, candidate := coverageFixture(test)
	found, checkError := checkCoverage(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	wantReds := []string{
		"documentation/a.md Uncovered",
		"go/command/steward/policy/executors.txt Uncovered",
		"stray.txt Uncovered",
	}
	if got := places(found.reds); !slices.Equal(got, wantReds) {
		test.Errorf("coverage's reds are %v, want %v", got, wantReds)
	}
	wantNotes := []string{"gone DeletedPackage", "old/thing MovedPackage"}
	if got := places(found.notes); !slices.Equal(got, wantNotes) {
		test.Errorf("coverage's notes are %v, want %v", got, wantNotes)
	}
	for _, note := range found.notes {
		if note.Rule == "MovedPackage" &&
			!strings.Contains(note.Message, "moved to new/thing, where 2 of its renamed files went") {
			test.Errorf("the move's note says %q", note.Message)
		}
	}
}

// movedFiles is past git's default rename limit, 1000, which the change's diff must lift: past it git pairs no file
// whose content changed, and lists the move as files deleted and added.
const movedFiles = 1001

// A package that moves with more files than git's default rename limit, each renamed and each changed, reads as a
// move, its files paired with their new names, and not as a package deleted beside one added. Mutant: the diff keeps
// git's limit, and old/big reads as a deleted package.
func TestAMovePastGitsRenameLimitReadsAsAMove(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := map[string]string{"go.mod": goModule}
	candidate := map[string]string{}
	var removed []string
	for index := range movedFiles {
		body := fmt.Sprintf(
			"package big\n\n// Value%04d is one of the many values the big package holds, each in a file of its own, "+
				"so that\n// moving the package moves more files than git pairs by content without a lifted limit.\n"+
				"const Value%04d = %d\n",
			index,
			index,
			index,
		)
		old := fmt.Sprintf("old/big/file%04d.go", index)
		base[old] = body
		removed = append(removed, old)
		candidate[fmt.Sprintf("new/big/moved%04d.go", index)] = body + "\n// It moved.\n"
	}
	baseCommit := made.commit(base)
	candidateCommit := made.commit(candidate, removed...)
	found, checkError := checkCoverage(made.judged(baseCommit, candidateCommit))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(found.reds) != 0 {
		test.Errorf("coverage's reds are %v, want none", places(found.reds))
	}
	if got, want := places(found.notes), []string{"old/big MovedPackage"}; !slices.Equal(got, want) {
		test.Fatalf("coverage's notes are %v, want %v", got, want)
	}
	want := fmt.Sprintf("moved to new/big, where %d of its renamed files went", movedFiles)
	if !strings.Contains(found.notes[0].Message, want) {
		test.Errorf("the move's note says %q, want it to say %q", found.notes[0].Message, want)
	}
}

// A package is a directory go list ./... lists on any of the gate's platforms: one built for darwin alone counts, as
// does one holding only tests, while a directory whose every file another platform builds, testdata, an underscore
// or dot directory, and a nested module are none.
func TestPackagesAreThoseOfEveryPlatform(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	commit := made.commit(map[string]string{
		"go.mod":                   goModule,
		"root.go":                  "package standin\n",
		"darwin_only/apple.go":     "//go:build darwin\n\npackage darwin_only\n",
		"windows_only/windows.go":  "//go:build windows\n\npackage windows_only\n",
		"tests_only/only_test.go":  "package tests_only\n",
		"ignored/ignored.go":       "//go:build ignore\n\npackage main\n",
		"nested/go.mod":            "module example.com/nested\n\ngo 1.24\n",
		"nested/inner/inner.go":    "package inner\n",
		"a/testdata/fixture.go":    "package fixture\n",
		"_hidden/hidden.go":        "package hidden\n",
		".dotted/dotted.go":        "package dotted\n",
		"deep/no_go_here/data.txt": "data\n",
		"deep/below/below.go":      "package below\n",
	})
	git := made.change(commit, commit).Git()
	entries, treeError := treeAt(git, commit)
	if treeError != nil {
		test.Fatal(treeError)
	}
	packages, packagesError := packagesIn(git, entries)
	if packagesError != nil {
		test.Fatal(packagesError)
	}
	var got []string
	for directory := range packages {
		got = append(got, directory)
	}
	slices.Sort(got)
	if want := []string{".", "darwin_only", "deep/below", "tests_only"}; !slices.Equal(got, want) {
		test.Errorf("the packages are %v, want %v", got, want)
	}
}

// planned is what one verify run of the Plan step alone said: its exit code, its output, and the Finding and Failure
// objects its report holds.
type planned struct {
	exitCode       int
	standardOutput string
	findings       []reportedObject
	failures       []reportedObject
}

// reportedObject is the fields the tests read of one object of a report, as its JSON names them.
type reportedObject struct {
	Type    string `json:"type"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
	Where   string `json:"where"`
}

// runPlan runs verify with the Plan step alone over the change from base to candidate, in the fixture's checkout.
func runPlan(test *testing.T, made fixture, base string, candidate string) planned {
	test.Helper()
	step := steward.Step{Name: "Plan", Phase: report.PhasePreflight, Run: func(stepContext *steward.Context) error {
		return Run(stepContext, made.change(base, candidate))
	}}
	project := steward.Project{Name: "adamic", Verify: &steward.Command{Steps: []steward.Step{step}}}
	// The report goes to a file of its own, since on a log it is framed and can't be read as it is.
	reportPath := filepath.Join(test.TempDir(), "report.jsonl")
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	exitCode := steward.Run(project, []string{"verify", "--report", reportPath}, steward.Environment{
		StandardOutput:   &standardOutput,
		StandardError:    &standardError,
		WorkingDirectory: made.root,
		Now:              time.Now,
	})
	reported, readError := os.ReadFile(reportPath)
	if readError != nil {
		test.Fatalf("%v\n%s", readError, standardError.String())
	}
	run := planned{exitCode: exitCode, standardOutput: standardOutput.String()}
	lines := bufio.NewScanner(bytes.NewReader(reported))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		// The report's last line is its end line, which isn't an object.
		if !bytes.HasPrefix(lines.Bytes(), []byte("{")) {
			continue
		}
		var object reportedObject
		if decodeError := json.Unmarshal(lines.Bytes(), &object); decodeError != nil {
			test.Fatalf("the report holds a line that isn't JSON: %v\n%s", decodeError, lines.Bytes())
		}
		switch object.Type {
		case string(report.TypeFinding):
			run.findings = append(run.findings, object)
		case string(report.TypeFailure):
			run.failures = append(run.failures, object)
		}
	}
	if scanError := lines.Err(); scanError != nil {
		test.Fatal(scanError)
	}
	return run
}

// One run of Plan over a change every check finds something in names all of it: an unformatted file, a compiler map
// missing its consumer, a dead reads glob, and an uncovered path each fail their own check, and every check records
// one Failure with its own name as its Where. Mutant: Plan stops after the first check that fails, and the other
// three Failures go missing.
func TestPlanListsEveryCheckInOneRun(test *testing.T) {
	test.Parallel()
	made, base := compilerFixture(test)
	candidate := made.commit(map[string]string{
		"imports/unformatted.go":                  "package imports\n\nfunc   Unformatted() {\n}\n",
		compiler_census.MapPath:                   "{\"version\": 1, \"packages\": {}, \"launchers\": {}}\n",
		"clean/clean_test.go":                     "package clean\n\n// Reads: gone/*.txt\n",
		"go/command/steward/policy/executors.txt": "reads clean gone/*.txt\n",
		"stray.txt":                               "stray\n",
	})
	run := runPlan(test, made, base, candidate)
	if run.exitCode != 1 {
		test.Errorf("verify exited %d, want 1\n%s", run.exitCode, run.standardOutput)
	}
	var messages []string
	var wheres []string
	for _, failure := range run.failures {
		messages = append(messages, failure.Message)
		wheres = append(wheres, failure.Where)
	}
	if want := []string{"gofmt", "compiler map", "reads", "coverage"}; !slices.Equal(wheres, want) {
		test.Errorf("the failures are where %q, want %q", wheres, want)
	}
	wantOpenings := []string{
		"gofmt would change",
		"the committed " + compiler_census.MapPath,
		"the // Reads comments",
		"no package and no rule covers",
	}
	if len(messages) != len(wantOpenings) {
		test.Fatalf(
			"the report holds %d failures, want %d, one a check:\n%s\n%s",
			len(messages),
			len(wantOpenings),
			strings.Join(messages, "\n"),
			run.standardOutput,
		)
	}
	for index, opening := range wantOpenings {
		if !strings.HasPrefix(messages[index], opening) {
			test.Errorf("failure %d says %q, want it to open %q", index, messages[index], opening)
		}
	}
	rules := map[string]bool{}
	for _, finding := range run.findings {
		rules[finding.Rule] = true
	}
	for _, rule := range []string{"Gofmt", "CompilerPackageMissing", "ReadsDead", "Uncovered"} {
		if !rules[rule] {
			test.Errorf("no finding has the rule %s; the findings: %v", rule, run.findings)
		}
	}
}

// A change every check passes passes Plan, with no finding and no failure.
func TestPlanPassesAChangeEveryCheckPasses(test *testing.T) {
	test.Parallel()
	made, _ := compilerFixture(test)
	base := made.commit(map[string]string{compiler_census.MapPath: encodedMap(test, derivedMap(test, made))})
	candidate := made.commit(map[string]string{
		"clean/clean.go": "package clean\n\n// Clean is clean.\nconst Clean = 1\n",
	})
	run := runPlan(test, made, base, candidate)
	if run.exitCode != 0 || len(run.findings) != 0 || len(run.failures) != 0 {
		test.Errorf("verify exited %d with findings %v and failures %v, want 0 and none\n%s",
			run.exitCode, run.findings, run.failures, run.standardOutput)
	}
}

// A check that couldn't run judged nothing, so Plan ends refused, exit 2, naming it, and never failed, whatever the
// others found; the others still run and record their findings. Here the compiler map's declarations don't read, so
// its census can't run, while gofmt finds an unformatted file. Mutant: the checks that couldn't run are dropped, and
// Plan fails on gofmt's red alone, exit 1.
func TestACheckThatCouldntRunRefusesPlan(test *testing.T) {
	test.Parallel()
	made, base := compilerFixture(test)
	candidate := made.commit(map[string]string{
		compiler_census.DeclarationsPath: "{\"version\": 1, \"edges\": {\n",
		"imports/unformatted.go":         "package imports\n\nfunc   Unformatted() {\n}\n",
	})
	run := runPlan(test, made, base, candidate)
	if run.exitCode != 2 {
		test.Errorf("verify exited %d, want 2\n%s", run.exitCode, run.standardOutput)
	}
	for _, said := range []string{"Plan compiler map: couldn't run", "Plan gofmt: 1 finding fails", "Plan coverage:"} {
		if !strings.Contains(run.standardOutput, said) {
			test.Errorf("the step's output doesn't say %q\n%s", said, run.standardOutput)
		}
	}
	if !slices.ContainsFunc(run.findings, func(finding reportedObject) bool { return finding.Rule == "Gofmt" }) {
		test.Errorf("gofmt's red wasn't recorded beside the refusal: %v", run.findings)
	}
}
