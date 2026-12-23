package adaptation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// The stock JavaScript rule's pieces: the candidate's adamic/language/apply.py, run from a worktree of the candidate so
// what it writes beside itself reaches no tree another step reads, with adamic/language/api's install in it, the
// checkout's linked in where it holds one and otherwise laid there (layAndApply); and the candidate's
// go/command/adamic_stock_js, built from that worktree and run in it, since it compares with that install. The steward
// that judges a change is built from it, so the tool is the change's own too: a change that edits the tool is held by
// the review of its guarded paths on Loom's integrate road. The candidate must hold the tool's directory for the rule
// to judge.
const (
	applyScript      = "adamic/language/apply.py"
	apiInstall       = "adamic/language/api/node_modules"
	stockJsDirectory = "go/command/adamic_stock_js"
	stockJsPackage   = "./" + stockJsDirectory
)

// layAndApply is the script bash applies the adapters with where the checkout holds no install, as in a merge, whose
// suite lays one only after this step: from the worktree's root it lays the install there by the candidate's
// go/setup/sandboxed-job.sh, as a planted fault's row does, and runs its first argument, apply.py, on its second. The
// image's TypeScript source is root's, so git won't say its commit to the job, which apply.py asks, and the job's own
// copy stands in for it. With no source named, the product store may still hold the tree.
const layAndApply = `source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api &&
	{ [ -z "${ADAMIC_TYPESCRIPT_SOURCE:-}" ] || sandboxed_typescript_source; } && exec python3 "$1" "$2"`

// worktreeRole says which tree the rule's tools run in, for steward's own words about them.
const worktreeRole = "a checkout of the change"

// What the rule's scratch holds: the candidate's worktree, the adapted tree apply.py writes, and the candidate's tool,
// built. The scratch is made in the machine's temporary directory under scratchPrefix, and removed whole by that name
// alone.
const (
	worktreeName    = "candidate"
	adaptedTreeName = "adapted"
	stockJsBinary   = "adamic_stock_js"
	scratchPrefix   = "steward-stock-js-"
)

// lastLinesKept is how many of a tool's last lines a hold says, and errorLineKept how many characters of the one line
// that says why a tool failed.
const (
	lastLinesKept = 8
	errorLineKept = 240
)

// checkStockJs is the stock JavaScript rule over the type-only adapters the change adds or edits, by their
// directories: each leaves tsc's emitted JavaScript meaning what stock's does, since that is what type-only says. It
// writes the candidate's adapted tree (`python3 adamic/language/apply.py <tree>`, which restores it from the product
// store or builds it; layAndApply lays the install first where the checkout holds none), builds the candidate's tool
// (`go build -C <worktree> -o <tool> ./go/command/adamic_stock_js`) and runs it (`<tool> --json --tree <tree>
// <adapter>...`), each in the worktree with the gate's variables. Every place the tool finds an adapter's JavaScript
// different is a red on the adapter.
//
// A box that holds no adamic/language/api install and can't lay it, or whose tree apply.py can't make, with no product
// store to restore it from and no TypeScript source to build it with, answers why as its second answer, and so does a
// candidate that holds no tool or whose tool doesn't build here, and a tool that judged nothing here; none of these is
// ever a red. An error is the step's refusal, or its run's end. Everything the rule writes is in one scratch directory,
// removed as it ends (removeStockScratch).
func checkStockJs(
	stepContext *steward.Context,
	change gate.Change,
	adapters []string,
) ([]report.Finding, string, error) {
	git := change.Git()
	held, heldError := git(nil, "ls-tree", "--name-only", change.Candidate, "--", stockJsDirectory)
	if heldError != nil {
		return nil, "", steward.Refuse(fmt.Sprintf("the candidate %s can't be read for %s: %v", change.Candidate,
			stockJsDirectory, heldError))
	}
	if strings.TrimSpace(string(held)) == "" {
		if deletedError := gate.RefuseDeletedPolicy(change, stockJsDirectory); deletedError != nil {
			return nil, "", deletedError
		}
		return nil, fmt.Sprintf("the candidate %s holds no %s, and the type-only adapters' JavaScript is judged by "+
			"that tool, so it wasn't judged", change.Candidate, stockJsDirectory), nil
	}
	gitlinks, gitlinksError := gate.GitlinksAt(git, change.Candidate)
	if gitlinksError != nil {
		return nil, "", steward.Refuse(fmt.Sprintf("the submodules the candidate %s pins can't be read: %v",
			change.Candidate, gitlinksError))
	}
	// The worktree links the submodules of the change's tree, at the candidate's pins: go reads them only for the
	// go.mod files the module's replace lines name, since the tool's packages import nothing from a submodule.
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return nil, "", rootError
	}
	links := gate.SubmoduleLinks(root, gitlinks)
	install := filepath.Join(stepContext.WorkingDirectory, filepath.FromSlash(apiInstall))
	information, statError := os.Stat(install)
	isLaid := statError == nil && information.IsDir()
	if isLaid {
		links[apiInstall] = install
	}
	scratch, scratchError := os.MkdirTemp("", scratchPrefix)
	if scratchError != nil {
		return nil, fmt.Sprintf("this box can't make a scratch directory for the adapted tree: %v", scratchError), nil
	}
	defer removeStockScratch(stepContext, scratch)
	worktree, addError := gate.AddWorktree(change, change.Candidate, filepath.Join(scratch, worktreeName), links)
	defer removeWorktree(stepContext, worktree)
	if addError != nil {
		return nil, "", steward.Refuse(fmt.Sprintf("no worktree of %s to apply its adapters in: %v",
			change.Candidate, addError))
	}
	var reds []report.Finding
	var unjudged string
	var judgeError error
	if treeError := stepContext.InTree(worktreeRole, worktree.Directory, func() error {
		reds, unjudged, judgeError = judgeStockJs(stepContext, adapters, worktree.Directory, scratch, isLaid)
		return nil
	}); treeError != nil {
		return nil, "", treeError
	}
	return reds, unjudged, judgeError
}

// judgeStockJs is checkStockJs's work once its worktree is there, every tool it runs running in the worktree: the
// adapted tree and the candidate's tool, each made in scratch, and the tool run over the tree. isLaid says the worktree
// holds the checkout's install, so nothing lays one. Its answers are checkStockJs's.
func judgeStockJs(
	stepContext *steward.Context,
	adapters []string,
	worktree string,
	scratch string,
	isLaid bool,
) ([]report.Finding, string, error) {
	tree := filepath.Join(scratch, adaptedTreeName)
	// apply.py's standard output goes to the step's, so what the run keeps is its error stream alone, whose last line
	// says why it failed.
	apply := steward.Tool{
		Name:           "python3",
		Arguments:      []string{filepath.Join(worktree, filepath.FromSlash(applyScript)), tree},
		Variables:      gate.Variables(""),
		StandardOutput: stepContext.StandardOutput,
	}
	if !isLaid {
		apply.Name = "bash"
		apply.Arguments = append([]string{"-c", layAndApply, AdaptationName}, apply.Arguments...)
	}
	applied, applyError := stepContext.RunTool(apply)
	if applyError != nil {
		if stepContext.Err() != nil {
			return nil, "", applyError
		}
		return nil, fmt.Sprintf("%s couldn't run %s on this box: %v", apply.Name, applyScript, applyError), nil
	}
	if applied.Failed() {
		made := applyScript
		if !isLaid {
			made = "laying " + apiInstall + " and running " + applyScript
		}
		return nil, fmt.Sprintf("the adapted tree couldn't be made on this box, so the type-only adapters' "+
			"JavaScript wasn't judged (%s exited %d: %s); a box whose product store holds the tree, or with "+
			"adamic/language/api's install and the pinned TypeScript source to build it, can judge it", made,
			applied.ExitCode, errorLine(applied.Lines())), nil
	}
	tool := filepath.Join(scratch, stockJsBinary)
	built, buildError := stepContext.RunTool(steward.Tool{
		Name:      "go",
		Arguments: []string{"build", "-C", worktree, "-o", tool, stockJsPackage},
		Variables: gate.Variables(""),
	})
	if buildError != nil {
		if stepContext.Err() != nil {
			return nil, "", buildError
		}
		return nil, fmt.Sprintf("go couldn't run on this box to build the candidate's %s: %v", stockJsPackage,
			buildError), nil
	}
	if built.Failed() {
		return nil, fmt.Sprintf("the candidate's %s didn't build on this box (go build exited %d: %s), so the "+
			"type-only "+
			"adapters' JavaScript wasn't judged", stockJsPackage, built.ExitCode, errorLine(built.Lines())), nil
	}
	var printed bytes.Buffer
	judged, judgeError := stepContext.RunTool(steward.Tool{
		Name:           tool,
		Arguments:      append([]string{"--json", "--tree", tree}, names(adapters)...),
		Variables:      gate.Variables(""),
		StandardOutput: &printed,
	})
	if judgeError != nil {
		if stepContext.Err() != nil {
			return nil, "", judgeError
		}
		return nil, fmt.Sprintf("the candidate's %s couldn't run on this box: %v", stockJsPackage, judgeError), nil
	}
	var reds []report.Finding
	var stock stockReport
	if (judged.ExitCode != 0 && judged.ExitCode != 1) || json.Unmarshal(printed.Bytes(), &stock) != nil {
		return nil, fmt.Sprintf(
			"the candidate's %s judged nothing on this box (exit %d: %s); a box with Node and "+
				"adamic/language/api's install can judge it",
			stockJsPackage,
			judged.ExitCode,
			lastLines(judged.Lines()),
		), nil
	}
	judgedNames := map[string][]string{}
	for _, adapter := range stock.Adapters {
		judgedNames[adapter.Name] = adapter.Different
	}
	for _, adapter := range adapters {
		different, isJudged := judgedNames[path.Base(adapter)]
		if !isJudged {
			return nil, "", steward.Refuse(fmt.Sprintf("the candidate's %s printed no verdict on %s, which it was "+
				"asked "+
				"to judge", stockJsPackage, path.Base(adapter)))
		}
		for _, place := range different {
			// A place is `<file>: lines a-b:` then the code before and after it, one line each, or `<file>: <words>`
			// alone, for a file added, removed or not TypeScript.
			where, code, hasCode := strings.Cut(place, "\n")
			var lines []string
			if hasCode {
				lines = strings.Split(code, "\n")
			}
			reds = append(reds, report.Finding{
				File: new(adapter),
				Rule: "TypeOnlyAdapterChangesJavaScript",
				Message: fmt.Sprintf("its ledger says type-only, and its JavaScript doesn't mean what stock's does at "+
					"%s; make the edit change types alone, or add a ledger entry that says JavaScript-changing, "+
					"which then owes a test.cjs of its output", strings.TrimSuffix(where, ":")),
				Lines: lines,
			})
		}
	}
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every red.
	fmt.Fprintf(stepContext.StandardOutput, "%s: stock JavaScript of %d type-only adapters (%s), %d places "+
		"differing\n", AdaptationName, len(adapters), strings.Join(names(adapters), ", "), len(reds))
	return reds, "", nil
}

// typeOnlyAdapters are the adapters whose ledger at the candidate says type-only (TypeOnly), in order.
func typeOnlyAdapters(adapters []string, ledgers map[string][]byte) []string {
	return slices.DeleteFunc(slices.Clone(adapters), func(adapter string) bool {
		return !TypeOnly(ledgers[adapter])
	})
}

// removeWorktree has git take the candidate's worktree away, its links first, so the repository lists it no more.
// One that stays is said on the step's output, since it changes no verdict.
func removeWorktree(stepContext *steward.Context, worktree gate.Worktree) {
	if removeError := worktree.Remove(); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the worktree %s stays: %v\n", AdaptationName,
			worktree.Directory, removeError)
	}
}

// removeStockScratch removes the rule's scratch whole, the adapted tree apply.py wrote in it among what it holds: the
// very path os.MkdirTemp answered, and only when it is a directory directly in the machine's temporary directory
// named with scratchPrefix, so a path that isn't the rule's own is never removed. One that stays is said on the
// step's output, since a directory left in the temporary directory changes no verdict.
func removeStockScratch(stepContext *steward.Context, scratch string) {
	if filepath.Dir(scratch) != filepath.Clean(os.TempDir()) ||
		!strings.HasPrefix(filepath.Base(scratch), scratchPrefix) {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch %s stays: it isn't a %s* directory in %s\n",
			AdaptationName, scratch, scratchPrefix, os.TempDir())
		return
	}
	if removeError := os.RemoveAll(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch %s stays: %v\n", AdaptationName, scratch,
			removeError)
	}
}

// errorLine is the line that says why a tool failed: its last that holds anything, as a Python traceback's last line
// names its error and go build's names its last, cut to errorLineKept characters; "nothing said" when it said nothing.
func errorLine(lines []string) string {
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			continue
		}
		if characters := []rune(line); len(characters) > errorLineKept {
			return string(characters[:errorLineKept]) + "..."
		}
		return line
	}
	return "nothing said"
}

// lastLines is the last of a tool's lines in one line, "nothing said" when there are none.
func lastLines(lines []string) string {
	if len(lines) == 0 {
		return "nothing said"
	}
	return strings.Join(lines[max(0, len(lines)-lastLinesKept):], "; ")
}
