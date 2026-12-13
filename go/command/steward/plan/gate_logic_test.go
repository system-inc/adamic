package plan

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// gateTest is the Python test every gate logic fixture edits, and gateScript the gate script that runs it.
const (
	gateTest   = "go/setup/test_setup.py"
	gateScript = "go/setup/setup-mutants.py"
)

// gateBase is a base whose gate script runs gateTest, beside files that name it without reading it: a test, a .md, a
// .txt, a record, a script that only prints it or names it in a comment, and one that names another file of its name.
var gateBase = map[string]string{
	"go.mod":                     goModule,
	gateTest:                     "def test_setup():\n    assert True\n",
	gateScript:                   "import subprocess\nsubprocess.run([\"python3\", \"go/setup/test_setup.py\"])\n",
	"go/setup/README.md":         "Run test_setup.py.\n",
	"go/setup/notes.txt":         "test_setup.py\n",
	"go/setup/other_test.py":     "# reads test_setup.py\nopen(\"test_setup.py\")\n",
	"go/setup/evidence/run.json": "{\"ran\": \"go/setup/test_setup.py\"}\n",
	"go/setup/run.log":           "go/setup/test_setup.py passed\n",
	"go/setup/says.py":           "print(\"run go/setup/test_setup.py\")\n# go/setup/test_setup.py\n",
	"go/setup/says.sh":           "echo test_setup.py\n",
	"go/scratch/copy.py":         "open(\"test_setup.py\")\n",
	"go/scratch/test_setup.py":   "def test_copy():\n    pass\n",
	"go/setup/longer_name.py":    "open(\"go/setup/test_setup.py.bak\")\n",
}

// gateEdit is the edit to gateTest every gate logic fixture's change makes.
var gateEdit = map[string]string{gateTest: "def test_setup():\n    assert 1 == 1\n"}

// The gate logic check names a Python test the change edits that a file other than a test reads, with that file, and
// nothing that only names it: not a test, a .md, a .txt or a record, not a print or a comment, not a mention of
// another file of its name or of a longer name. A change that leaves the reader out of the tree passes. Mutants: a
// comment read as a read, and says.py is named; another file of the name read as the test, and copy.py is named; the
// test-only files read, and other_test.py is named.
func TestGateLogicNamesAPythonTestAFileThatIsNoTestReads(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(gateBase)
	candidate := made.commit(gateEdit)
	found, checkError := checkGateLogic(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got := places(found.reds); !slices.Equal(got, []string{gateTest + " GateLogic"}) ||
		!strings.HasPrefix(found.reds[0].Message, "is read by "+gateScript+", 1 file that isn't a test") {
		test.Errorf("gate logic found %v (%v), want %s named by %s alone", got, found.reds, gateTest, gateScript)
	}

	made.git("checkout", "--quiet", "--detach", base)
	alone := made.commit(gateEdit, gateScript)
	found, checkError = checkGateLogic(made.judged(base, alone))
	if checkError != nil || len(found.reds) != 0 {
		test.Errorf("the edit with no reader left found %v (%v), want nothing", places(found.reds), checkError)
	}
}

// gatedEntry is a gated-tests.json of one entry excusing gateTest at head, with its blob, and gateScript with its.
func gatedEntry(head string, testBlob string, scriptBlob string) string {
	return fmt.Sprintf(`[
    {
        "head": %q,
        "test": %q,
        "testBlob": %q,
        "users": [{"path": %q, "blob": %q}],
        "gatedBy": "a reviewer",
        "why": "the edit was read line by line"
    }
]
`, head, gateTest, testBlob, gateScript, scriptBlob)
}

// reviewedChange is a change as GitHub's merge queue makes it: the pull request's commit, which edits gateTest, made
// on the first base, the base after it with gated, the base's gated-tests.json, and the candidate, the queue's merge
// of the pull request onto that base. gated is handed the pull request's commit and the blobs of gateTest and
// gateScript there.
func reviewedChange(test *testing.T, gated func(head string, testBlob string, scriptBlob string) string) (
	fixture,
	string,
	string,
) {
	test.Helper()
	made := newFixture(test)
	first := made.commit(gateBase)
	pull := made.commit(gateEdit)
	testBlob := made.git("rev-parse", pull+":"+gateTest)
	scriptBlob := made.git("rev-parse", pull+":"+gateScript)
	made.git("checkout", "--quiet", "--detach", first)
	base := made.commit(map[string]string{gatedTestsPath: gated(pull, testBlob, scriptBlob)})
	made.git("merge", "--quiet", "--no-ff", "--no-edit", pull)
	return made, base, made.git("rev-parse", "HEAD")
}

// A reviewed entry of the base's gated-tests.json excuses the pair it names exactly, its head a commit the change
// brings, as GitHub's merge queue merges a pull request; an entry short of it by one blob, or naming a commit the
// change doesn't bring, excuses nothing. The list names the test without reading it, so it is no user of its own.
// Mutants: the head left unread, and the entry naming another commit passes; a user's blob left unread, and the entry
// with the wrong one passes; the list read as a user, and the exact entry is red.
func TestGateLogicExcusesThePairABaseEntryNamesExactly(test *testing.T) {
	test.Parallel()
	for _, each := range []struct {
		name  string
		gated func(head string, testBlob string, scriptBlob string) string
		red   bool
	}{
		{"exact", gatedEntry, false},
		{"another user blob", func(head string, testBlob string, _ string) string {
			return gatedEntry(head, testBlob, strings.Repeat("0", 40))
		}, true},
		{"another test blob", func(head string, _ string, scriptBlob string) string {
			return gatedEntry(head, strings.Repeat("1", 40), scriptBlob)
		}, true},
		{"a commit the change doesn't bring", func(_ string, testBlob string, scriptBlob string) string {
			return gatedEntry(strings.Repeat("2", 40), testBlob, scriptBlob)
		}, true},
	} {
		made, base, candidate := reviewedChange(test, each.gated)
		found, checkError := checkGateLogic(made.judged(base, candidate))
		if checkError != nil {
			test.Fatal(checkError)
		}
		if red := len(found.reds) > 0; red != each.red {
			test.Errorf("an entry with %s found %v, want red %t", each.name, places(found.reds), each.red)
		}
	}
}

// The reviewed list is read at the base, so a change that writes its own entry is still red, and a base list that
// doesn't parse keeps the check from running, which Plan ends refused, never red. Mutant: the list read at the
// candidate, and the change that excused itself passes.
func TestGateLogicReadsTheReviewedListAtTheBase(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(gateBase)
	pull := made.commit(gateEdit)
	excused := made.commit(map[string]string{gatedTestsPath: gatedEntry(
		pull,
		made.git("rev-parse", pull+":"+gateTest),
		made.git("rev-parse", pull+":"+gateScript),
	)})
	found, checkError := checkGateLogic(made.judged(base, excused))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got := places(found.reds); !slices.Equal(got, []string{gateTest + " GateLogic"}) {
		test.Errorf("a change excusing itself found %v, want GateLogic", got)
	}

	for _, broken := range []string{
		"{}\n",
		"null\n",
		"[{\"head\": \"short\"}]\n",
		gatedEntry(strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)) + "[]\n",
		strings.Replace(gatedEntry(strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)),
			"a reviewer", " ", 1),
	} {
		brokenBase := newFixture(test)
		brokenBase.commit(gateBase)
		listed := brokenBase.commit(map[string]string{gatedTestsPath: broken})
		edited := brokenBase.commit(gateEdit)
		_, brokenError := checkGateLogic(brokenBase.judged(listed, edited))
		if brokenError == nil || !strings.Contains(brokenError.Error(), "doesn't parse") {
			test.Errorf("a base list of %q ran (%v), want the check not to run", broken, brokenError)
		}
	}
}

// A pair that is only a move is no gate logic: the test and its gate script moved to another folder, the script's
// mention of the test respelled to its new place and nothing else changed, as the change's own moves say. The same
// move with the test edited too, or the script's mention pointed elsewhere, is red. Mutants: a test edited beside its
// move read as pure, and the edited move passes; the respelling skipped, and the pure move is red.
func TestGateLogicExcusesAPairThatIsOnlyAMove(test *testing.T) {
	test.Parallel()
	moved := map[string]string{
		"go/setup_moved/test_setup.py":     gateBase[gateTest],
		"go/setup_moved/setup-mutants.py":  strings.ReplaceAll(gateBase[gateScript], "go/setup/", "go/setup_moved/"),
		"go/setup_moved/README.md":         gateBase["go/setup/README.md"],
		"go/setup_moved/notes.txt":         gateBase["go/setup/notes.txt"],
		"go/setup_moved/other_test.py":     gateBase["go/setup/other_test.py"],
		"go/setup_moved/evidence/run.json": gateBase["go/setup/evidence/run.json"],
		"go/setup_moved/run.log":           gateBase["go/setup/run.log"],
		"go/setup_moved/says.py":           gateBase["go/setup/says.py"],
		"go/setup_moved/says.sh":           gateBase["go/setup/says.sh"],
		"go/setup_moved/longer_name.py":    gateBase["go/setup/longer_name.py"],
	}
	var removed []string
	for each := range gateBase {
		if strings.HasPrefix(each, "go/setup/") {
			removed = append(removed, each)
		}
	}
	for _, each := range []struct {
		name  string
		edits map[string]string
		red   bool
	}{
		{"a pure move", nil, false},
		{"the test edited too", map[string]string{"go/setup_moved/test_setup.py": gateEdit[gateTest]}, true},
		{"the script pointed elsewhere", map[string]string{
			"go/setup_moved/setup-mutants.py": strings.ReplaceAll(gateBase[gateScript], "go/setup/", "./"),
		}, true},
	} {
		made := newFixture(test)
		base := made.commit(gateBase)
		files := map[string]string{}
		for path, content := range moved {
			files[path] = content
		}
		for path, content := range each.edits {
			files[path] = content
		}
		candidate := made.commit(files, removed...)
		found, checkError := checkGateLogic(made.judged(base, candidate))
		if checkError != nil {
			test.Fatal(checkError)
		}
		if red := len(found.reds) > 0; red != each.red {
			test.Errorf("%s found %v, want red %t", each.name, places(found.reds), each.red)
		}
	}
}
