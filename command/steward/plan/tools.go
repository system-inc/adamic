package plan

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/command/steward/renames"
)

// toolsPath is the gate's list of every command the repository's Go code runs by name, each with how a gate box
// proves it has it.
const toolsPath = "cloud/fast-gate/tools.txt"

// toolsMessage is what the tools check's Failure says.
const toolsMessage = "the change's Go code runs commands by name that the base's " + toolsPath + " doesn't " +
	"declare: declare each there with the check that proves a box has it, landed first, since the list is read at " +
	"the base, and have the boxes' setup provide it"

// toolsSkipped are the trees the tools check doesn't read, as run.py's toolsSourcePathspec leaves out cohere and
// stage3/upstream: cohere is its own module, and stage3/upstream is upstream's code. libraries/ is skipped too, as
// the cohere check skips it, since every submodule there, cohere's new home among them, is its own module.
var toolsSkipped = []string{"cohere/", "libraries/", "stage3/upstream/"}

// toolPlatforms are the words tools.txt's second column says: the platform whose boxes check for the tool, every
// platform, or optional, for a tool a test probes for and skips without.
var toolPlatforms = []string{"all", "linux", "darwin", "optional"}

// toolNameArguments are the os/exec functions that run or find a command by name, each with the index of the
// argument that names it.
var toolNameArguments = map[string]int{"Command": 0, "CommandContext": 1, "LookPath": 0}

// checkTools holds the change's own Go files to the base's tools.txt, run.py's tools rule as its door read it
// (undeclaredTools over the change's paths): each command a .go file the change adds or changes runs by a literal
// name, through os/exec's Command, CommandContext or LookPath, that the list's first column doesn't name, is a red on
// the literal's line. A box that lacks a tool the list doesn't name is red on every change that reaches it, so the
// change that reaches for the tool first is the one named.
//
// Only the change's files count, as the door counted them: a stacked change's base is its unlanded parent, and the
// parent's literal is the parent's to answer for. The list is read at the base, since a change that declared its own
// tool would pass the box that lacks it. A base that holds no list declares nothing, and one whose list isn't a file
// or doesn't parse is the check not running, since the gate then has no rule to judge by and no change can fix the
// list it is judged by.
//
// Each file is read from git and parsed as Go, where run.py matched a regular expression line by line: a literal on
// the line after its call counts, as does a call through os/exec imported under another name, while words in a
// comment or a string, or a call to another package named exec, don't. A file that doesn't parse is read as far as
// the parser got, and gofmt names it.
func checkTools(judged judged) (outcome, error) {
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	declared, held, declaredError := toolsDeclaredIn(judged.git, baseTree)
	if declaredError != nil {
		return outcome{}, declaredError
	}
	var read []gate.ChangedPath
	var names []string
	for _, changed := range judged.changes {
		if changed.CandidatePath == "" || !strings.HasSuffix(changed.CandidatePath, ".go") ||
			!slices.Contains(regularFileModes, changed.CandidateMode) ||
			slices.ContainsFunc(toolsSkipped, func(prefix string) bool {
				return strings.HasPrefix(changed.CandidatePath, prefix)
			}) {
			continue
		}
		read = append(read, changed)
		names = append(names, changed.CandidateBlob)
	}
	contents, readError := gate.ReadBlobs(judged.git, names)
	if readError != nil {
		return outcome{}, readError
	}
	unnamed := "which the base's " + toolsPath + " doesn't declare"
	if !held {
		unnamed = "which nothing declares, since the base holds no " + toolsPath
	}
	found := outcome{message: toolsMessage}
	for _, changed := range read {
		source, isRead := contents[changed.CandidateBlob]
		if !isRead {
			return outcome{}, errors.New("git cat-file gave no contents for " + changed.CandidatePath)
		}
		found.reds = append(found.reds, undeclaredTools(changed.CandidatePath, source, declared, unnamed)...)
	}
	return found, nil
}

// undeclaredTools is a red for each command the Go source of file runs or finds by a literal name that declared
// doesn't hold, on the literal's line, saying unnamed after the name.
func undeclaredTools(file string, source []byte, declared map[string]bool, unnamed string) []report.Finding {
	positions := token.NewFileSet()
	// Ignored: a file that doesn't parse is read as far as the parser got, and gofmt names its fault.
	parsed, _ := parser.ParseFile(positions, file, source, parser.SkipObjectResolution)
	if parsed == nil {
		return nil
	}
	// receivers are the names this file imports os/exec under; dotted says it imports it with a dot, so its
	// functions are called by their bare names.
	receivers := map[string]bool{}
	dotted := false
	for _, imported := range parsed.Imports {
		importPath, unquoteError := strconv.Unquote(imported.Path.Value)
		if unquoteError != nil || importPath != "os/exec" {
			continue
		}
		switch {
		case imported.Name == nil:
			receivers["exec"] = true
		case imported.Name.Name == ".":
			dotted = true
		case imported.Name.Name != "_":
			receivers[imported.Name.Name] = true
		}
	}
	if len(receivers) == 0 && !dotted {
		return nil
	}
	var reds []report.Finding
	ast.Inspect(parsed, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		function := ""
		switch callee := call.Fun.(type) {
		case *ast.SelectorExpr:
			if receiver, isName := callee.X.(*ast.Ident); isName && receivers[receiver.Name] {
				function = callee.Sel.Name
			}
		case *ast.Ident:
			if dotted {
				function = callee.Name
			}
		}
		argument, runsByName := toolNameArguments[function]
		if !runsByName || len(call.Args) <= argument {
			return true
		}
		literal, isLiteral := call.Args[argument].(*ast.BasicLit)
		if !isLiteral || literal.Kind != token.STRING {
			return true
		}
		name, unquoteError := strconv.Unquote(literal.Value)
		if unquoteError != nil || declared[name] {
			return true
		}
		reds = append(reds, report.Finding{
			File:    new(file),
			Line:    new(uint64(positions.Position(literal.Pos()).Line)),
			Rule:    "ToolUndeclared",
			Message: fmt.Sprintf("runs `%s` by name, %s", name, unnamed),
		})
		return true
	})
	return reds
}

// toolsDeclaredIn is each name the tools.txt a tree's entries hold declares, and whether they hold one. A tools.txt
// that isn't a file, or doesn't parse, is an error, since the gate then has no list to judge by.
func toolsDeclaredIn(git renames.Git, entries []treeEntry) (map[string]bool, bool, error) {
	index := slices.IndexFunc(entries, func(entry treeEntry) bool { return entry.path == toolsPath })
	if index < 0 {
		return map[string]bool{}, false, nil
	}
	if !slices.Contains(regularFileModes, entries[index].mode) {
		return nil, false, fmt.Errorf(
			"the base records %s with the mode %s, not as a file, so the gate has no list of tools to judge by; "+
				"fix it at the base",
			toolsPath,
			entries[index].mode,
		)
	}
	contents, readError := gate.ReadBlobs(git, []string{entries[index].object})
	if readError != nil {
		return nil, false, readError
	}
	content, isRead := contents[entries[index].object]
	if !isRead {
		return nil, false, errors.New("git cat-file gave no contents for the base's " + toolsPath)
	}
	declared, parseError := parseTools(content)
	if parseError != nil {
		return nil, false, fmt.Errorf(
			"the base's %s doesn't parse, so the gate has no list of tools to judge by: %w; fix it at the base, "+
				"since a change can't fix the list it is judged by",
			toolsPath,
			parseError,
		)
	}
	return declared, true, nil
}

// parseTools is each name a tools.txt declares, as run.py and the boxes' tools-check.sh read it: a line that is blank
// or opens with # says nothing, and every other is a name, a platform (toolPlatforms) and a shell check, split by
// tabs, the check running to the line's end. Any other line is an error naming it.
func parseTools(content []byte) (map[string]bool, error) {
	declared := map[string]bool{}
	number := 0
	for line := range strings.Lines(string(content)) {
		number++
		text := strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.SplitN(text, "\t", 3)
		if len(fields) < 3 || fields[0] == "" || strings.TrimSpace(fields[0]) != fields[0] ||
			!slices.Contains(toolPlatforms, fields[1]) || strings.TrimSpace(fields[2]) == "" {
			return nil, fmt.Errorf(
				"line %d, %q, isn't a name, a platform (%s) and a check, split by tabs",
				number,
				text,
				strings.Join(toolPlatforms, ", "),
			)
		}
		declared[fields[0]] = true
	}
	return declared, nil
}
