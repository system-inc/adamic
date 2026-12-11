package gate

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// A step built from the base, with a candidate named, runs the candidate's code as the thing under test in the run's
// work tree (steward.Tool's UnderTest): a git checkout of the candidate, its files read-only, which the library makes
// and doesn't name. Adamic's steps read the tree they judge through git and through the paths their tools print, which
// the library's git-free copy, TreeUnderTest, can't answer. So until the library names a git-free tree a step can
// list (#rn5cz2q, Adamic Loom's road 1), a step reads the work tree itself, at JudgedRoot, under one rule (her road 2):
// a read of a working file is made at a tree TreeUnmoved has just found to hold the candidate's commit and nothing
// else, and any other read comes from git's objects. A tool may write in the work tree, and a step never passes on
// what it read of a tree a tool changed: a tool under test is the candidate's own code, so a tree it moved is the
// change's red, the same on every run (Keys' question on #rn5cz2q, ruled red), never a refusal a runner would retry.
//
// With no candidate named, or a steward built from the candidate, the tree judged is the checkout, as it is on Loom's
// line: JudgedRoot is the working directory and TreeUnmoved reads nothing, so neither runs a tool and the line's run
// is the same as it was.

// TreeMovedReason opens the Failure a step ends with when the work tree no longer holds the candidate's commit, then
// ": ", so a reader of the report tells it from every other red.
const TreeMovedReason = "treeMoved"

// TreeMovedRule is the rule of the Finding TreeUnmoved records at each path a tool under test moved.
const TreeMovedRule = "TreeMoved"

// gitUnset are the run's variables JudgedRoot's and TreeUnmoved's git runs without: `GOWORK`, which git never reads,
// and which the library refuses for any tool under test when it names a go.work by its path, since go would build that
// file's modules in place of the candidate's.
var gitUnset = []string{"GOWORK"}

// readsWorkTree says whether stepContext's tools under test run in the run's work tree: the steward was built from the
// base and a candidate is named, as the library decides it (steward.Tool's UnderTest).
func readsWorkTree(stepContext *steward.Context) bool {
	return stepContext.Inputs.BuiltFrom == steward.BuiltFromBase && stepContext.Inputs.Candidate != nil
}

// JudgedRoot is the directory the step reads the tree it judges in: the working directory, unless the step's tools
// under test run in the run's work tree, when it is that tree's top, as git run there names it. The top is held to the
// library's own: asked again with the library keeping git's words, which it writes relative to the roots it knows,
// the work tree's among them, git must name it `.`. A top that can't be read, or that the library doesn't hold as its
// work tree, is a refusal, since no read could be trusted to be the candidate's.
func JudgedRoot(stepContext *steward.Context) (string, error) {
	if !readsWorkTree(stepContext) {
		return stepContext.WorkingDirectory, nil
	}
	ask := steward.Tool{
		Name:      "git",
		Arguments: []string{"rev-parse", "--show-toplevel"},
		UnderTest: true,
		Unset:     gitUnset,
	}
	var printed bytes.Buffer
	shown := ask
	shown.StandardOutput = &printed
	top, topError := runUnderTest(stepContext, shown, "top")
	if topError != nil {
		return "", topError
	}
	root := strings.TrimSpace(printed.String())
	if root == "" {
		return "", steward.Refuse(fmt.Sprintf("git named no top for the candidate's work tree: %s",
			strings.TrimSpace(string(top.Output))))
	}
	named, namedError := runUnderTest(stepContext, ask, "top")
	if namedError != nil {
		return "", namedError
	}
	if said := strings.TrimSpace(string(named.Output)); said != "." {
		return "", steward.Refuse(fmt.Sprintf("git names the candidate's work tree %s, which isn't the tree steward "+
			"runs the candidate's tools in (it says %q of it), so nothing read there is known to be the candidate's",
			root, said))
	}
	return root, nil
}

// TreeUnmoved fails the step, treeMoved, when the run's work tree no longer holds the candidate's commit and nothing
// else, as `git status --porcelain --untracked-files=all` run in it reads it: a tool under test, the candidate's own
// code, wrote, added or removed something there, so what the step would read of the tree next isn't the commit it
// judges. Each path moved is a Finding, TreeMovedRule, saying how it moved, and the step's Failure names them all. A
// step calls it before each read of a working file, and before it judges what a tool under test said. With no work
// tree, see JudgedRoot, it reads nothing.
func TreeUnmoved(stepContext *steward.Context) error {
	if !readsWorkTree(stepContext) {
		return nil
	}
	var printed bytes.Buffer
	if _, statusError := runUnderTest(stepContext, steward.Tool{
		Name:           "git",
		Arguments:      []string{"status", "--porcelain", "--untracked-files=all"},
		UnderTest:      true,
		Unset:          gitUnset,
		StandardOutput: &printed,
	}, "status"); statusError != nil {
		return statusError
	}
	var lines []string
	for line := range strings.Lines(printed.String()) {
		line = strings.TrimRight(line, "\n")
		if line == "" {
			continue
		}
		path, how := movedPath(line)
		lines = append(lines, path+" "+how)
		if findingError := stepContext.Finding(report.Finding{
			File: new(path),
			Rule: TreeMovedRule,
			Message: TreeMovedReason + ": " + how + " in the candidate's work tree by a tool the run ran as the " +
				"thing under test, the candidate's own code, so nothing read of the tree after it is the commit " +
				"judged; a tool that writes in the tree it is judged by fails every run",
		}); findingError != nil {
			return findingError
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("%s: a tool the run ran as the thing under test moved %d %s of the candidate's work "+
			"tree, and the step judges nothing of a tree that isn't the candidate's commit; make the candidate's "+
			"tools leave the tree they run in as they found it", TreeMovedReason, len(lines),
			map[bool]string{true: "path", false: "paths"}[len(lines) == 1]),
		Lines: lines,
	})
}

// movedPath is the path of one line of `git status --porcelain`, `XY <path>` or `XY <from> -> <to>`, unquoted where git
// quoted it, and how it moved: added, for a path git doesn't track or one staged as added; deleted; renamed from
// another; or modified.
func movedPath(line string) (path string, how string) {
	code, named := line[:min(2, len(line))], strings.TrimPrefix(line[min(2, len(line)):], " ")
	from, to, renamed := strings.Cut(named, " -> ")
	if !renamed {
		to = named
	}
	path = unquoted(to)
	switch {
	case code == "??" || strings.Contains(code, "A"):
		return path, "added"
	case strings.Contains(code, "D"):
		return path, "deleted"
	case renamed:
		return path, "renamed from " + unquoted(from)
	}
	return path, "modified"
}

// unquoted is a path as git status printed it, with the quotes and escapes git puts around a name holding an unusual
// character taken off.
func unquoted(path string) string {
	if !strings.HasPrefix(path, `"`) {
		return path
	}
	if plain, unquoteError := strconv.Unquote(path); unquoteError == nil {
		return plain
	}
	return path
}

// runUnderTest runs tool, a git asking the work tree for what, and answers its result, or a refusal when it couldn't
// run or failed: a tree git can't answer for is no tree a step can judge.
func runUnderTest(stepContext *steward.Context, tool steward.Tool, what string) (steward.ToolResult, error) {
	ran, runError := stepContext.RunTool(tool)
	if runError != nil {
		if stepContext.Err() != nil {
			return ran, runError
		}
		return ran, steward.Refuse(fmt.Sprintf("git couldn't be asked the candidate's work tree's %s: %v", what,
			runError))
	}
	if ran.Failed() {
		return ran, steward.Refuse(fmt.Sprintf("git %s exited %d asked the candidate's work tree's %s: %s",
			strings.Join(tool.Arguments, " "), ran.ExitCode, what, strings.TrimSpace(string(ran.Output))))
	}
	return ran, nil
}
