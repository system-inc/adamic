package whole_suite

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// landingsHeld are the landings of a main whose one commit is commit.
func landingsHeld(commit string) mainLandings {
	return mainLandings{tip: commit, oldest: commit, landed: map[string]bool{commit: true}}
}

// layList writes content as the list beside a history called name, in a directory of its own, and answers the history.
func layList(test *testing.T, name string, content string) string {
	test.Helper()
	history := filepath.Join(test.TempDir(), name)
	list := strings.TrimSuffix(history, historySuffix) + landingsSuffix
	if writeError := os.WriteFile(list, []byte(content), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return history
}

// The two lists Loom's runner wrote with its own code, over a repository its own test makes, read whole: main's four
// commits landed, and the commits that didn't are on neither, a change main merged as a second parent, a pull request's
// commit, and its merge onto main, which is the base the stacked merge stands on. The files are the runner's byte for
// byte, loom-node's job_wrapper/testdata/main-landings, so a change to its form is red here. Mutant: the form's number
// the reader asks for changed (neither list is one).
func TestTheRunnersOwnListsAreRead(test *testing.T) {
	test.Parallel()
	const tip = "efabcd86c06fe0338304081294218fc458e4107c"
	const oldest = "c92c70d23d10ce207fea6e7ac1f59b9d59dfd114"
	want := []string{
		"0cfbdbeb9ffb04fd3931193c4152022b79bb9e6a",
		"2ea5ed35344b47be3e36aee4e4cf71a39ec7b65e",
		oldest,
		tip,
	}
	for _, name := range []string{"plain", "stacked"} {
		content, readError := os.ReadFile(filepath.Join("testdata", "main-landings", name+landingsSuffix))
		if readError != nil {
			test.Fatal(readError)
		}
		landings, listError := readMainLandings(layList(test, "adamic.git", string(content)))
		if listError != nil {
			test.Errorf("the runner's %s list isn't read: %v", name, listError)
			continue
		}
		landed := slices.Sorted(maps.Keys(landings.landed))
		if landings.tip != tip || landings.oldest != oldest || !slices.Equal(landed, want) {
			test.Errorf("the runner's %s list is read as %+v, want the tip %s, the oldest %s and the landings %q",
				name, landings, tip, oldest, want)
		}
		for what, commit := range map[string]string{
			"a change main merged":                     "954b667f848de9b02f8bd3ec3f1a776d03a2d560",
			"a pull request's commit":                  "e12ceb6506c03708df259f1270380136c4236816",
			"its merge, which hasn't landed":           "af9edf46a63c58ecdb0b16d74b1cc2a3e846aee2",
			"the merge stacked on that one, as judged": "968551cbe55e8d96bef3389bc376fed6522ce4dd",
		} {
			if landings.landed[commit] {
				test.Errorf("the runner's %s list holds %s, %s", name, commit, what)
			}
		}
	}
}

// landingNamed is a commit's name for a test, unlike any other index's.
func landingNamed(index int) string {
	return fmt.Sprintf("%040x", index+1)
}

// A file that is anything but the exact form is no list, and says what it is: one cut short, at its end line or in the
// middle of any, one with an end that counts wrong, one of another repository, one with more landings than a list
// holds, and one whose tip, oldest or landings aren't as the runner writes them. The most landings a list holds are
// read. Mutants: the end line unread (a list without one is read); the repository's name unread (another's is read).
func TestOnlyAListOfTheFormIsRead(test *testing.T) {
	test.Parallel()
	first, second, third := landingNamed(0), landingNamed(1), landingNamed(2)
	whole := landingsText("standin", []string{first, second, third})
	many := make([]string, landingsMost+1)
	for index := range many {
		many[index] = landingNamed(index)
	}
	for _, row := range []struct {
		name string
		text string
		says string
	}{
		{"the whole list", whole, ""},
		{"the most landings", landingsText("standin", many[:landingsMost]), ""},
		{"an empty file", "", "its last line isn't ended"},
		{"no end line", strings.TrimSuffix(whole, "end 3\n"), "its last line is"},
		{"an end cut in its count", strings.TrimSuffix(whole, " 3\n") + "\n", "its last line is"},
		{"a last line not ended", strings.TrimSuffix(whole, "\n"), "its last line isn't ended"},
		{"an end that counts wrong", strings.Replace(whole, "end 3", "end 2", 1), "its last line is"},
		{"an end written otherwise", strings.Replace(whole, "end 3", "end 03", 1), "its last line is"},
		{"something after the end", whole + "more\n", "its last line is"},
		{"another repository's", landingsText("other", []string{first}), "it opens with \"main-landings/1 other\""},
		{"another form's number", strings.Replace(whole, "/1", "/2", 1), "it opens with"},
		{"no landing", "main-landings/1 standin\ntip " + first + "\noldest " + first + "\nend 0\n", "too few"},
		{"one landing too many", landingsText("standin", many), "past the most of 10000"},
		{"a landing twice", landingsText("standin", []string{first, second, first}), "twice"},
		{"a landing cut short", landingsText("standin", []string{first, second[:39], third}), "its landing 2 is"},
		{"a landing in capitals", landingsText("standin", []string{first, strings.Repeat("A", 40), third}),
			"its landing 2 is"},
		{"an empty line in a landing's place", strings.Replace(whole, "landing "+second+"\n", "\n", 1),
			"its landing 2 is"},
		{"another tip", strings.Replace(whole, "tip "+first, "tip "+second, 1), "its second line is"},
		{"another oldest", strings.Replace(whole, "oldest "+third, "oldest "+second, 1), "its third line is"},
		{"lines ended as on Windows", strings.ReplaceAll(whole, "\n", "\r\n"), "it opens with"},
	} {
		landings, listError := readMainLandings(layList(test, "standin.git", row.text))
		if row.says == "" && (listError != nil || len(landings.landed) == 0) {
			test.Errorf("%s isn't read: %v", row.name, listError)
		}
		if row.says != "" && (listError == nil || !strings.Contains(listError.Error(), row.says)) {
			test.Errorf("%s is read as %d landings (%v), want an error saying %q", row.name, len(landings.landed),
				listError, row.says)
		}
	}
}

// Only a plain file of a list's size, named as the history is, is read: a link to a whole list is none, nor is a
// directory, a file past the size of any list, or none at all, and a history named without `.git` has no list of its
// own. Mutant: a link followed (the list it leads to is read).
func TestOnlyAPlainFileBesideTheHistoryIsAList(test *testing.T) {
	test.Parallel()
	whole := layList(test, "standin.git", landingsText("standin", []string{landingNamed(0)}))
	list := strings.TrimSuffix(whole, historySuffix) + landingsSuffix
	beside := func(lay func(path string) error) string {
		directory := test.TempDir()
		if layError := lay(filepath.Join(directory, "standin"+landingsSuffix)); layError != nil {
			test.Fatal(layError)
		}
		return filepath.Join(directory, "standin"+historySuffix)
	}
	for _, row := range []struct {
		name    string
		history string
		says    string
	}{
		{"a link", beside(func(path string) error { return os.Symlink(list, path) }), "it isn't a plain file"},
		{"a directory", beside(func(path string) error { return os.Mkdir(path, 0o755) }), "it isn't a plain file"},
		{"a file too large", beside(func(path string) error {
			return os.WriteFile(path, make([]byte, landingsBytesMost+1), 0o644)
		}), "past the most of 1048576"},
		{"none", filepath.Join(test.TempDir(), "standin"+historySuffix), "no list of main's landings is laid at"},
		{"a history with no name", filepath.Join(filepath.Dir(whole), historySuffix), "isn't named <repository>.git"},
		{"a history named otherwise", filepath.Join(filepath.Dir(whole), "standin"), "isn't named <repository>.git"},
	} {
		if landings, listError := readMainLandings(row.history); listError == nil ||
			!strings.Contains(listError.Error(), row.says) {
			test.Errorf("%s is read as %+v (%v), want an error saying %q", row.name, landings, listError, row.says)
		}
	}
	if _, listError := readMainLandings(whole); listError != nil {
		test.Errorf("the whole list the link leads to isn't read: %v", listError)
	}
}

// A merge takes a pass whose commit is on the list, though its own history doesn't reach that commit, and runs the
// package of one that isn't. Without a list it reuses none, says why once and names no package, and counts no reuse,
// since it hasn't looked: it reports why in a PassesUnread Finding, which fails nothing, and a run that reuses nothing
// anyway, only comparing, makes none. Mutants: a list that isn't there passed over (each package is said to run by
// itself, and the merge counts none reused of those it looked at); the Finding left out.
func TestAMergeReusesByTheListAlone(test *testing.T) {
	test.Parallel()
	shared := emptyDirectory(test)
	landed, unlanded := landingNamed(7), landingNamed(8)
	keys := map[string]keyedPackage{
		libraryPackage:  {key: strings.Repeat("1", 64), directory: "./library"},
		otherImportPath: {key: strings.Repeat("2", 64), directory: "./other"},
	}
	for importPath, commit := range map[string]string{libraryPackage: landed, otherImportPath: unlanded} {
		if writeError := writePass(shared, verdictPass{Key: keys[importPath].key, Package: importPath,
			PassLine: "ok  \t" + importPath + "\t1.5s", Commit: commit}); writeError != nil {
			test.Fatal(writeError)
		}
	}
	listed := layList(test, "standin.git", landingsText("standin", []string{landingNamed(9), landed}))
	bothCounts := []string{"Tests PackagesReused 1", "Tests PackagesKeyed 2"}
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	for _, row := range []struct {
		name    string
		history string
		reused  []string
		counted []string
		unread  int
		said    []string
	}{
		{"with the list", listed, []string{libraryPackage}, bothCounts, 0, []string{
			otherImportPath + " runs: its pass is from " + unlanded + ", which isn't on the list of main's landings",
			libraryPackage + " reuses its pass recorded at " + landed,
			"1 of the 2 packages keyed reuse a pass recorded on main",
		}},
		{"without one", filepath.Join(test.TempDir(), "standin"+historySuffix), []string{}, []string{}, 1, []string{
			"every package runs, since no pass can be told to have landed on main: no list of main's landings is laid",
		}},
	} {
		plan := verdictPlan{}
		planning := func(stepContext *steward.Context) error {
			plan = planReuse(stepContext, verdictPlan{keys: keys}, shared, row.history)
			return nil
		}
		counting := func(stepContext *steward.Context) error {
			compares := verdictPlan{keys: keys, compared: shared, unlisted: errors.New("no list is laid")}
			return errors.Join(countReuse(stepContext, plan), countReuse(stepContext, compares))
		}
		steps := []steward.Step{
			{Name: ProductsName, Phase: report.PhaseTest, Run: planning},
			{Name: TestsName, Phase: report.PhaseTest, Run: counting},
		}
		run := verifyOnTheRoad(fixture, steps, report.RunReasonIntegrate, merge, noTools(test))
		said := []string{}
		for line := range strings.Lines(run.StandardOutput) {
			if planned, isPlan := strings.CutPrefix(line, "Products: verdicts: "); isPlan {
				said = append(said, strings.TrimSpace(planned))
			}
		}
		reused := []string{}
		for _, each := range plan.reused {
			reused = append(reused, each.importPath)
		}
		if run.ExitCode != 0 || !slices.Equal(reused, row.reused) ||
			!slices.EqualFunc(said, row.said, strings.HasPrefix) {
			test.Errorf("%s: the merge exited %d, reuses %q and says\n%s\nwant 0, %q and lines that open\n%s", row.name,
				run.ExitCode, reused, strings.Join(said, "\n"), row.reused, strings.Join(row.said, "\n"))
		}
		unread := findingsOf(run, "PassesUnread")
		if counted := reuseCounted(test, run); !slices.Equal(counted, row.counted) || len(unread) != row.unread {
			test.Errorf("%s: the merge counts %q and reports %+v, want %q and %d PassesUnread", row.name, counted,
				unread, row.counted, row.unread)
		}
		for _, finding := range unread {
			if !strings.HasPrefix(finding.Message, "every package ran, since no pass can be told to have landed") {
				test.Errorf("%s: the merge reports %q, which doesn't say why every package ran", row.name,
					finding.Message)
			}
		}
	}
}
