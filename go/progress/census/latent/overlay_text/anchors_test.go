// Package overlay_text holds make_overlay.py's plain-text edits on go/compiler/lower to main's own files, so a compiler
// change that reshapes a line the overlay rewrites reds at its author's change, not at the next meter run.
package overlay_text

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/progress/census/latent/declared"
)

// mainLower is main's own go/compiler/lower, from this package's directory.
const mainLower = "../../../../compiler/lower"

// overlayAnchor is one edit make_overlay.py makes inside a declaration of go/compiler/lower, which it finds by its
// header in whichever file declares it (declared.py). anchor is the text it edits there, which its replace_once needs
// exactly once; once is false where the script needs it at least once, its .index cut. An empty anchor is an edit
// of the header itself.
type overlayAnchor struct {
	declaration string
	anchor      string
	once        bool
}

// overlayAnchors mirrors make_overlay.py's own edits on go/compiler/lower, in its order; an edit there is an edit here.
// The statement and refusal rewrites and the lowering struct's copier are left out: statement_rewrite, refusal_rewrite
// and state_copy each test theirs.
var overlayAnchors = []overlayAnchor{
	{"func lowerTarget(", "\tfiles := program.Files()", false},
	{"func lowerChecked(", "", true},
	{"func lowerCheckedWithCycleTypes(", "", true},
	{"func lowerWithElementKey(", "", true},
	{"type lowering struct {", "", true},
	{"func (lowering *lowering) entriesProgramHasRecords() bool {", "", true},
	{"func (lowering *lowering) entriesRecordLiteral(literal *ast.Node) bool {", "", true},
	{
		"func (lowering *lowering) callFunction(call *ast.CallExpression, function int) (ir.Expression, error) {",
		"",
		true,
	},
	{"func (lowering *lowering) functionValue(node *ast.Node, target int) (ir.Expression, error) {", "", true},
	{
		"func (lowering *lowering) arraySort(node *ast.Node, array ir.Expression, element ir.Type) " +
			"(ir.Expression, bool, error) {",
		"\n\tdeclared := lowering.result.Functions[function]\n",
		true,
	},
	{
		"func (lowering *lowering) implementationSignature(",
		"lowering.signed[index] = signed{this: this, defaults: defaults, patterns: patterns}",
		true,
	},
	{"func (lowering *lowering) lowerFunction(index int, declaration *ast.Node, this int) error {", "", true},
	{
		"func (lowering *lowering) instantiateFunctionSignature(",
		"func (lowering *lowering) instantiateFunctionSignature(\n\tcall *ast.Node,\n\tdeclaration *ast.Node,\n" +
			"\tresolved *checker.Signature,\n) (int, error) {",
		true,
	},
	{
		"func (lowering *lowering) instantiateFunctionSignature(",
		"\tconcreteTypes := lowering.instanceTypes(declaration, target, resolved)",
		true,
	},
	{
		"func (lowering *lowering) instantiateFunctionSignature(",
		"if lowerFunctionError := lowering.lowerFunction(index, declaration, -1); lowerFunctionError != nil {",
		true,
	},
	{"func (lowering *lowering) localOf(", "local, isLocal := lowering.locals[symbol]", true},
	{"func (lowering *lowering) declareLocal(name *ast.Node) (int, error) {", "", true},
	{"func (lowering *lowering) expression(node *ast.Node) (ir.Expression, error) {", "", true},
	{"func (lowering *lowering) lowerImplementation(", "\tpending := lowering.signed[index]", true},
}

// declarationText is the text of the one declaration header opens across files, as declared.py reads it: from the
// line header starts to the first brace alone at a line's start after it, or the header's own line when it closes
// there. found counts the lines header starts across every file.
func declarationText(files map[string]string, header string) (text string, found int) {
	pattern := regexp.MustCompile("(?m)^" + regexp.QuoteMeta(header))
	for _, file := range slices.Sorted(maps.Keys(files)) {
		source := files[file]
		for _, start := range pattern.FindAllStringIndex(source, -1) {
			found++
			rest := source[start[0]:]
			line, _, _ := strings.Cut(rest, "\n")
			if strings.HasSuffix(strings.TrimSpace(line), "}") && strings.Count(line, "{") == strings.Count(line, "}") {
				text = line
				continue
			}
			if end := strings.Index(rest, "\n}"); end >= 0 {
				text = rest[:end+2]
			}
		}
	}
	return text, found
}

// overlayAnchorGaps is every make_overlay.py edit main's go/compiler/lower, as read gives it, would miss, in the
// script's order. read gives each non-test file of the package by name.
func overlayAnchorGaps(read func() (map[string]string, error)) []string {
	files, readError := read()
	if readError != nil {
		return []string{readError.Error()}
	}
	gaps := []string{}
	for _, overlayAnchor := range overlayAnchors {
		text, found := declarationText(files, overlayAnchor.declaration)
		if found != 1 {
			gaps = append(gaps, fmt.Sprintf("%q is declared %d times, want 1", overlayAnchor.declaration, found))
			continue
		}
		if overlayAnchor.anchor == "" {
			continue
		}
		count := strings.Count(text, overlayAnchor.anchor)
		if overlayAnchor.once && count != 1 {
			gaps = append(gaps, fmt.Sprintf(
				"%q in %q: found %d, want 1",
				overlayAnchor.anchor,
				overlayAnchor.declaration,
				count,
			))
		} else if count == 0 {
			gaps = append(gaps, fmt.Sprintf(
				"%q in %q: found 0, want at least 1",
				overlayAnchor.anchor,
				overlayAnchor.declaration,
			))
		}
	}
	// A package with no signatureReturn has signature renamed and a signatureReturn appended beside it, so one of the
	// two has to be declared exactly once.
	declaration := "func (lowering *lowering) signatureReturn(" +
		"index int, declaration *ast.Node, this int, returns *checker.Type) error {"
	if _, found := declarationText(files, "func (lowering *lowering) signatureReturn("); found == 0 {
		declaration = "func (lowering *lowering) signature(index int, declaration *ast.Node, this int) error {"
	}
	if _, found := declarationText(files, declaration); found != 1 {
		gaps = append(gaps, fmt.Sprintf("%q is declared %d times, want 1", declaration, found))
	}
	return gaps
}

// readMainLowerFiles reads every non-test file of main's own go/compiler/lower, by name.
func readMainLowerFiles() (map[string]string, error) {
	// Reads: go/compiler/lower/*.go
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/compiler/lower/*
	paths, globError := filepath.Glob(filepath.Join(mainLower, "*.go"))
	if globError != nil {
		return nil, globError
	}
	files := map[string]string{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		text, readError := os.ReadFile(path)
		if readError != nil {
			return nil, readError
		}
		files[filepath.Base(path)] = string(text)
	}
	return files, nil
}

// readMainLowerDeclaring reads the file of main's own go/compiler/lower that declares name, a method of receiver, or a
// plain function when receiver is "".
func readMainLowerDeclaring(test testing.TB, receiver, name string) string {
	test.Helper()
	find := func() (string, error) { return declared.Method(mainLower, receiver, name) }
	if receiver == "" {
		find = func() (string, error) { return declared.Function(mainLower, name) }
	}
	path, findError := find()
	if findError != nil {
		test.Fatal(findError)
	}
	text, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return string(text)
}

// Main's own go/compiler/lower holds every declaration make_overlay.py edits, and every text it edits in one, as many
// times as it asserts.
func TestMakeOverlayTextEditsHoldOnMainLower(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	if gaps := overlayAnchorGaps(readMainLowerFiles); len(gaps) > 0 {
		test.Fatalf("make_overlay.py's text edits miss main's go/compiler/lower:\n%s", strings.Join(gaps, "\n"))
	}
}

// A reshape is named by its declaration and text. Mutants on main's own text: lowerImplementation's pending read
// renamed, signature declared a second time, instantiateFunctionSignature's instanceTypes call respelled, and the
// lowering struct renamed.
func TestMakeOverlayTextEditsNameAReshape(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	mutants := []struct {
		name   string
		old    string
		new    string
		wanted []string
	}{
		{"pending renamed", "\tpending := lowering.signed[index]", "\tpending := lowering.signed[at]",
			[]string{
				`"\tpending := lowering.signed[index]" in "func (lowering *lowering) lowerImplementation(": found 0, want 1`,
			}},
		{
			"signature twice",
			"func (lowering *lowering) signature(index int, declaration *ast.Node, this int) error {",
			"func (lowering *lowering) signature(index int, declaration *ast.Node, this int) error {\n" +
				"\treturn nil\n}\n\n" +
				"func (lowering *lowering) signature(index int, declaration *ast.Node, this int) error {",
			[]string{
				`"func (lowering *lowering) signature(index int, declaration *ast.Node, this int) error {" ` +
					`is declared 2 times, want 1`,
			},
		},
		{
			"instanceTypes anchor gone",
			"\tconcreteTypes := lowering.instanceTypes(declaration, target, resolved)",
			"\tconcreteTypes := lowering.instanceTypes(declaration, target, resolvedSignature)",
			[]string{
				`"\tconcreteTypes := lowering.instanceTypes(declaration, target, resolved)" ` +
					`in "func (lowering *lowering) instantiateFunctionSignature(": found 0, want 1`,
			},
		},
		{"lowering struct gone", "\ntype lowering struct {", "\ntype lowered struct {",
			[]string{`"type lowering struct {" is declared 0 times, want 1`}},
	}
	for _, mutant := range mutants {
		gaps := overlayAnchorGaps(func() (map[string]string, error) {
			files, readError := readMainLowerFiles()
			if readError != nil {
				return nil, readError
			}
			holders := []string{}
			for name, text := range files {
				if strings.Contains(text, mutant.old) {
					holders = append(holders, name)
				}
			}
			if len(holders) != 1 {
				return nil, fmt.Errorf(
					"mutant %s: main's go/compiler/lower holds %q in %v, want one file",
					mutant.name,
					mutant.old,
					holders,
				)
			}
			files[holders[0]] = strings.Replace(files[holders[0]], mutant.old, mutant.new, 1)
			return files, nil
		})
		if !slices.Equal(gaps, mutant.wanted) {
			test.Errorf("mutant %s: gaps = %q, want %q", mutant.name, gaps, mutant.wanted)
		}
	}
}
