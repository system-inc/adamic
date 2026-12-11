package plan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The Go files below are written with every quote escaped, so no line of this file holds a call by a literal name
// as text, and run.py's tools phase, which reads every tracked .go file line by line, finds nothing here.

// toolsList is a tools.txt that declares go and git, as the gate's own spells its lines.
const toolsList = "# Every external tool the repository's Go code runs by name.\n" +
	"go\tall\tcommand -v go\n" +
	"\n" +
	"git\tall\tcommand -v git\n"

// reachingFile is a Go file that runs declared and undeclared commands by name in each way os/exec offers, with the
// same words in a comment and a string, which run nothing. The undeclared names' literals are on lines 11, 12, 13
// and 15.
const reachingFile = "package reaching\n" +
	"\n" +
	"import (\n" +
	"\t\"context\"\n" +
	"\t\"os/exec\"\n" +
	")\n" +
	"\n" +
	"// Run runs exec.Command(\"comment\"), which is only words.\n" +
	"func Run() {\n" +
	"\t_ = exec.Command(\"git\", \"status\")\n" +
	"\t_ = exec.Command(\"perf\", \"record\")\n" +
	"\t_ = exec.CommandContext(context.Background(), \"strace\")\n" +
	"\t_, _ = exec.LookPath(`bun`)\n" +
	"\t_ = exec.Command(\n" +
	"\t\t\"wasmtime\",\n" +
	"\t)\n" +
	"\t_ = \"exec.Command(\\\"string\\\")\"\n" +
	"}\n"

// aliasedFile imports os/exec under another name, and another package under exec's; only os/exec runs a command, on
// line 10.
const aliasedFile = "package aliased\n" +
	"\n" +
	"import (\n" +
	"\trun \"os/exec\"\n" +
	"\n" +
	"\texec \"example.com/standin/exec\"\n" +
	")\n" +
	"\n" +
	"func Run() {\n" +
	"\t_ = run.Command(\"leaks\")\n" +
	"\t_ = exec.Command(\"notatool\")\n" +
	"}\n"

// dottedFile imports os/exec with a dot, and runs a command by its bare function on line 5.
const dottedFile = "package dotted\n\nimport . \"os/exec\"\n\nfunc Run() { _ = Command(\"xcrun\") }\n"

// runsPerf is a Go file that runs perf on line 5.
const runsPerf = "package perf\n\nimport \"os/exec\"\n\nfunc Run() { _ = exec.Command(\"perf\") }\n"

// runsGit is a Go file that runs git, which toolsList declares, on line 5.
const runsGit = "package modified\n\nimport \"os/exec\"\n\nfunc Run() { _ = exec.Command(\"git\") }\n"

// The tools check names each command a Go file of the change runs by a literal name that the base's tools.txt doesn't
// declare, on the literal's line, whichever of os/exec's ways runs it, and nothing else: not a declared name, not
// words in a comment or a string, not another package named exec, not a file the change didn't touch or deleted,
// not cohere's, a library's or upstream's code, not a file that isn't Go. A file that doesn't parse is read up to
// its fault. Mutants: every tracked file is read, and unchanged.go's perf is named; the skipped trees are read; os/exec
// read only under its own name, and the aliased call goes unnamed; CommandContext's name read from its first
// argument, and strace goes unnamed.
func TestToolsNamesAnUndeclaredCommandOnlyInTheChangesOwnGoFiles(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":                 goModule,
		toolsPath:                toolsList,
		"unchanged/unchanged.go": runsPerf,
		"deleted/deleted.go":     runsPerf,
		"modified/modified.go":   runsGit,
	})
	candidate := made.commit(map[string]string{
		"reaching/reaching.go":               reachingFile,
		"aliased/aliased.go":                 aliasedFile,
		"dotted/dotted.go":                   dottedFile,
		"modified/modified.go":               runsGit + "\nfunc Perf() { _ = exec.Command(\"perf\") }\n",
		"broken/broken.go":                   strings.TrimSuffix(runsPerf, "\n") + "\n\nfunc Broken( {\n",
		"cohere/inside.go":                   runsPerf,
		"libraries/cohere/inside.go":         runsPerf,
		"adamic/language/upstream/theirs.go": runsPerf,
		"notes/perf.txt":                     runsPerf,
	}, "deleted/deleted.go")
	found, checkError := checkTools(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"aliased/aliased.go:10 ToolUndeclared",
		"broken/broken.go:5 ToolUndeclared",
		"dotted/dotted.go:5 ToolUndeclared",
		"modified/modified.go:7 ToolUndeclared",
		"reaching/reaching.go:11 ToolUndeclared",
		"reaching/reaching.go:12 ToolUndeclared",
		"reaching/reaching.go:13 ToolUndeclared",
		"reaching/reaching.go:15 ToolUndeclared",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("tools found %v, want %v", got, want)
	}
	for _, finding := range found.reds {
		if !strings.Contains(finding.Message, "the base's "+toolsPath+" doesn't declare") {
			test.Errorf("the red says %q", findingLine(finding))
		}
	}
	if len(found.reds) > 0 && !strings.HasPrefix(found.message, "the change's Go code runs commands by name") {
		test.Errorf("the failure says %q", found.message)
	}
}

// A change is judged by the base's tools.txt and never its own: a tool the candidate declares for itself is still
// named, and one the candidate takes out of the list still passes, since a change to the list counts from the landing
// after it. Mutant: the list is read at the candidate, and perf passes while strace is named.
func TestToolsJudgesAChangeByTheBasesListNotItsOwn(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":  goModule,
		toolsPath: toolsList + "strace\tlinux\tcommand -v strace\n",
	})
	candidate := made.commit(map[string]string{
		toolsPath: toolsList + "perf\toptional\ttrue\n",
		"run/run.go": "package run\n\nimport \"os/exec\"\n\n" +
			"func Perf() { _ = exec.Command(\"perf\") }\n" +
			"func Strace() { _ = exec.Command(\"strace\") }\n",
	})
	found, checkError := checkTools(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got, want := places(found.reds), []string{"run/run.go:5 ToolUndeclared"}; !slices.Equal(got, want) {
		test.Errorf("tools found %v, want %v", got, want)
	}
}

// A base whose tools.txt doesn't parse, or isn't a file, keeps the check from judging, so the check doesn't run,
// which Plan ends refused, and never red, even when the candidate mends the list. Mutant: a list that doesn't parse
// reads as declaring nothing, and the change is red.
func TestToolsCantRunOnABaseListThatDoesntParse(test *testing.T) {
	test.Parallel()
	for _, each := range []struct {
		name string
		lay  func(made fixture)
		says string
	}{
		{
			name: "spaces for tabs",
			lay: func(made fixture) {
				made.commit(map[string]string{toolsPath: "perf optional true\n"})
			},
			says: "line 1, \"perf optional true\", isn't a name, a platform",
		},
		{
			name: "a symbolic link",
			lay: func(made fixture) {
				made.commit(map[string]string{"go/command/steward/policy/elsewhere.txt": toolsList})
				link := filepath.Join(made.root, filepath.FromSlash(toolsPath))
				if linkError := os.Symlink("elsewhere.txt", link); linkError != nil {
					made.test.Fatal(linkError)
				}
			},
			says: "with the mode 120000, not as a file",
		},
	} {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			made := newFixture(test)
			made.commit(map[string]string{"go.mod": goModule})
			each.lay(made)
			base := made.commit(nil)
			// The base's list goes first, since a file written over a symbolic link is written to where it points.
			if removeError := os.Remove(filepath.Join(made.root, filepath.FromSlash(toolsPath))); removeError != nil {
				test.Fatal(removeError)
			}
			candidate := made.commit(map[string]string{
				toolsPath:      toolsList + "perf\toptional\ttrue\n",
				"perf/perf.go": runsPerf,
			})
			found, checkError := checkTools(made.judged(base, candidate))
			if checkError == nil {
				test.Fatalf("tools judged a change on a base whose list is broken, and found %v", places(found.reds))
			}
			said := checkError.Error()
			if !strings.Contains(said, each.says) || !strings.Contains(said, "fix it at the base") {
				test.Errorf("tools couldn't run, saying %q, want %q and where to fix it", said, each.says)
			}
		})
	}
}

// A base that holds no tools.txt declares nothing, so every command a changed file runs by name is named, saying the
// base holds no list, while a change that runs nothing by name passes.
func TestToolsWithNoListAtTheBaseDeclareNothing(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{"go.mod": goModule})
	quiet := made.commit(map[string]string{"quiet/quiet.go": "package quiet\n"})
	candidate := made.commit(map[string]string{
		"run/run.go": "package run\n\nimport \"os/exec\"\n\nfunc Run() { _ = exec.Command(\"go\") }\n",
	})
	passed, passedError := checkTools(made.judged(base, quiet))
	if passedError != nil {
		test.Fatal(passedError)
	}
	if len(passed.reds) != 0 {
		test.Errorf("a change that runs nothing found %v, want nothing", places(passed.reds))
	}
	found, checkError := checkTools(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got, want := places(found.reds), []string{"run/run.go:5 ToolUndeclared"}; !slices.Equal(got, want) {
		test.Fatalf("tools found %v, want %v", got, want)
	}
	if !strings.Contains(found.reds[0].Message, "nothing declares, since the base holds no "+toolsPath) {
		test.Errorf("the red says %q", found.reds[0].Message)
	}
}

// tools.txt is read as the boxes' tools-check.sh reads it: comments, blank lines and a line ending in a carriage
// return are fine, the check runs to the line's end, tabs and all, and every name in the first column is declared;
// a line that isn't a name, a known platform and a check is an error naming its line.
func TestToolsListParsesAsTheBoxesReadIt(test *testing.T) {
	test.Parallel()
	declared, parseError := parseTools([]byte(toolsList +
		"/bin/sh\tall\ttest -x /bin/sh\n" +
		"node\tall\tnode --version | grep -qx 'v24.19.0'\n" +
		"taskset\tlinux\ttaskset --version\t| grep -q 'util-linux'\r\n" +
		"xcrun\tdarwin\tcommand -v xcrun\n" +
		"   \n" +
		"perf\toptional\ttrue"))
	if parseError != nil {
		test.Fatal(parseError)
	}
	var names []string
	for name := range declared {
		names = append(names, name)
	}
	slices.Sort(names)
	if want := []string{"/bin/sh", "git", "go", "node", "perf", "taskset", "xcrun"}; !slices.Equal(names, want) {
		test.Errorf("the list declares %v, want %v", names, want)
	}
	for _, line := range []string{
		"perf optional true",
		"perf\tsometimes\ttrue",
		"perf\tall\t ",
		"perf\tall",
		"\tall\tcommand -v perf",
		" perf\tall\tcommand -v perf",
	} {
		if _, lineError := parseTools([]byte(toolsList + line + "\n")); lineError == nil ||
			!strings.Contains(lineError.Error(), "line 5,") {
			test.Errorf("the line %q parsed, or its error %v doesn't name line 5", line, lineError)
		}
	}
}
