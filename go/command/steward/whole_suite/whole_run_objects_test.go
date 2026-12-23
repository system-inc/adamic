package whole_suite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/whole_run_paths"
)

// Every key holds what judges a run, by its git objects at the commit the run judges: one byte in a listed folder's Go
// file moves the gate inputs, and so does one in the script the tests run under, a listed file made executable and an
// entry taken off the list; a file no entry covers moves none; and a merge behind one that changed steward has that
// one's, so it finds the passes made there. What neverJudge leaves out of a listed folder moves none, added, edited or
// taken away, and does once the list says so no more. A list that is gone or can't be read, an entry that names nothing
// and a link below a listed folder are errors, and no package is keyed. Mutants: an entry left out; the objects read at
// the base; an entry that names nothing passed over; what neverJudge names held all the same; a link held by where it
// leads.
func TestAnEditToWhatJudgesARunMovesEveryKey(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	const listed = `{
    // what judges a run
    "wholeRunPaths": [
        "go/command/steward/",
        "go/setup/sandboxed-job.sh",
        "libraries/inner",
        "go.mod",
    ],
    "neverJudge": { "files": ["go/command/steward/lines.txt"], "endings": ["_test.go"], "folders": ["testdata"] },
}
`
	const program = "go/command/steward/run.txt"
	script := baseTree()["go/setup/sandboxed-job.sh"]
	inputsAt := func(commit string) (string, error) {
		return gateInputsOf(gate.Change{Base: fixture.base, Candidate: commit,
			Repository: filepath.Join(fixture.made.Root, ".git")}, keyedScripts)
	}
	fixture.base = fixture.made.Commit(map[string]string{whole_run_paths.ListPath: listed, program: "one\n"})
	last, baseError := inputsAt(fixture.base)
	if baseError != nil {
		test.Fatal(baseError)
	}
	for _, row := range []struct {
		name  string
		files map[string]string
		moves bool
	}{
		{"a file no entry covers", map[string]string{judgedPath: "other\n"}, false},
		{"a listed folder's file", map[string]string{program: "two\n"}, true},
		{"what judges nothing, added to a listed folder", map[string]string{"go/command/steward/lines.txt": "one\n",
			"go/command/steward/run_test.go": "one\n", "go/command/steward/testdata/run.txt": "one\n"}, false},
		{"what judges nothing, edited", map[string]string{"go/command/steward/lines.txt": "two\n",
			"go/command/steward/run_test.go": "two\n", "go/command/steward/testdata/run.txt": "two\n"}, false},
		{"nothing listed, behind the change to steward", map[string]string{judgedPath: "behind\n"}, false},
		{"the script the tests run under", map[string]string{"go/setup/sandboxed-job.sh": script + "#\n"}, true},
		{"an entry off the list", map[string]string{
			whole_run_paths.ListPath: strings.Replace(listed, "        \"go.mod\",\n", "", 1)}, true},
		{"a test, once the list leaves none out", map[string]string{
			whole_run_paths.ListPath: strings.Replace(listed, "\"_test.go\"", "", 1)}, true},
		{"that test again", map[string]string{"go/command/steward/run_test.go": "three\n"}, true},
	} {
		inputs, inputsError := inputsAt(fixture.made.Commit(row.files))
		if inputsError != nil {
			test.Fatalf("%s: %v", row.name, inputsError)
		}
		if moved := inputs != last; moved != row.moves {
			test.Errorf("an edit to %s moved the gate inputs: %t, want %t", row.name, moved, row.moves)
		}
		last = inputs
	}
	fixture.made.Git("update-index", "--chmod=+x", "go/setup/sandboxed-job.sh")
	fixture.made.Git("commit", "--quiet", "-m", "executable")
	if inputs, inputsError := inputsAt(fixture.made.Git("rev-parse", "HEAD")); inputsError != nil || inputs == last {
		test.Errorf("a listed file made executable leaves the gate inputs as they were (%v)", inputsError)
	}
	const linked = "go/command/steward/linked.go"
	if linkError := os.Symlink("testdata/run.txt", filepath.Join(fixture.made.Root, linked)); linkError != nil {
		test.Fatal(linkError)
	}
	if _, inputsError := inputsAt(fixture.made.Commit(nil)); inputsError == nil ||
		!strings.Contains(inputsError.Error(), "\""+linked+"\", a link") {
		test.Errorf("a link in a listed folder to what neverJudge leaves out answered %v, want an error naming it",
			inputsError)
	}
	fixture.made.Commit(nil, linked)
	for _, row := range []struct {
		name string
		list string
		says string
	}{
		{"a list json can't read", "{ wholeRunPaths }\n", whole_run_paths.ListPath + ": "},
		{"an empty list", "{ \"wholeRunPaths\": [] }\n", "names no path"},
		{"an entry that names nothing", `{ "wholeRunPaths": ["go.mod", "go/gone.go"] }`, `"go/gone.go" names nothing`},
		{"a folder written as a file", `{ "wholeRunPaths": ["go/setup"] }`, `"go/setup" names nothing`},
		{"a folder of which nothing is left",
			`{ "wholeRunPaths": ["go/setup/"], "neverJudge": { "endings": [".sh"] } }`, `"go/setup/" names nothing`},
		{"a neverJudge off its form", `{ "wholeRunPaths": ["go.mod"], "neverJudge": { "endings": [""] } }`, "is empty"},
	} {
		commit := fixture.made.Commit(map[string]string{whole_run_paths.ListPath: row.list})
		if _, inputsError := inputsAt(commit); inputsError == nil || !strings.Contains(inputsError.Error(), row.says) {
			test.Errorf("%s answered %v, want an error saying %q", row.name, inputsError, row.says)
		}
	}
	fixture.made.Git("rm", "--quiet", whole_run_paths.ListPath)
	fixture.made.Git("commit", "--quiet", "-m", "no list")
	if _, inputsError := inputsAt(fixture.made.Git("rev-parse", "HEAD")); inputsError == nil ||
		!strings.Contains(inputsError.Error(), "holds no "+whole_run_paths.ListPath) {
		test.Errorf("a tree with no list answered %v, want an error saying so", inputsError)
	}
}
