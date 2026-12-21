package build_cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// settleCallsSum is testdata/settle-calls.txt's sha256. Loom's planner/testdata/settle-calls.txt holds the same bytes,
// and loom's coverage tests hold every name in it to what its BPF tracer records (#9tr6c6j): a call Settle starts
// parsing changes this list, this sum and loom's copy together, or a read in it is invisible to every BPF trace.
const settleCallsSum = "3b1429cee2b83bd711bb4bbfc24a914c1defc5e39715fa987ece01b8a502eb63"

// pinnedSettleCalls is the pinned list's names.
func pinnedSettleCalls(test *testing.T) []string {
	test.Helper()
	text, readError := os.ReadFile("testdata/settle-calls.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	if sum := sha256.Sum256(text); hex.EncodeToString(sum[:]) != settleCallsSum {
		test.Fatalf(
			"testdata/settle-calls.txt's sha256 is %x, pinned %s: loom's copy changes with it",
			sum,
			settleCallsSum,
		)
	}
	var names []string
	for _, line := range strings.Split(string(text), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			names = append(names, line)
		}
	}
	return names
}

// settleParsedCalls is every call name this package matches, in each of its non-test Go files, by the rule loom's
// coverage tests use on its own reader: the string literals in the value of each var named *Calls, those a call is
// compared with by == or != (call, x.call, or call.Name, a TraceCall's name), the case lists of a switch on a call, and
// the prefixes strings.HasPrefix tests a call against. It reads what the code matches, never a comment, and a parse
// added in any file of the package is seen.
func settleParsedCalls(test *testing.T) []string {
	test.Helper()
	paths, globError := filepath.Glob("*.go")
	if globError != nil || len(paths) == 0 {
		test.Fatalf("no Go files here: %v", globError)
	}
	names := map[string]bool{}
	literal := func(expression ast.Expr) {
		if basic, ok := expression.(*ast.BasicLit); ok && basic.Kind == token.STRING {
			value, unquoteError := strconv.Unquote(basic.Value)
			if unquoteError != nil {
				test.Fatal(unquoteError)
			}
			names[value] = true
		}
	}
	isCall := func(expression ast.Expr) bool {
		switch node := expression.(type) {
		case *ast.Ident:
			return node.Name == "call"
		case *ast.SelectorExpr:
			if identifier, isIdentifier := node.X.(*ast.Ident); isIdentifier && identifier.Name == "call" {
				return node.Sel.Name == "call" || node.Sel.Name == "Name"
			}
			return node.Sel.Name == "call"
		}
		return false
	}
	inspect := func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.GenDecl:
			if node.Tok != token.VAR {
				return true
			}
			for _, spec := range node.Specs {
				value, isValue := spec.(*ast.ValueSpec)
				if !isValue {
					test.Fatalf("a var declaration holds a %T, not a value spec", spec)
				}
				for index, name := range value.Names {
					if strings.HasSuffix(name.Name, "Calls") && index < len(value.Values) {
						ast.Inspect(value.Values[index], func(inner ast.Node) bool {
							if expression, ok := inner.(ast.Expr); ok {
								literal(expression)
							}
							return true
						})
					}
				}
			}
		case *ast.SwitchStmt:
			if node.Tag != nil && isCall(node.Tag) {
				for _, clause := range node.Body.List {
					caseClause, isCaseClause := clause.(*ast.CaseClause)
					if !isCaseClause {
						test.Fatalf("a switch on a call holds a %T, not a case clause", clause)
					}
					for _, expression := range caseClause.List {
						literal(expression)
					}
				}
			}
		case *ast.BinaryExpr:
			if node.Op == token.EQL || node.Op == token.NEQ {
				if isCall(node.X) {
					literal(node.Y)
				}
				if isCall(node.Y) {
					literal(node.X)
				}
			}
		case *ast.CallExpr:
			if selector, ok := node.Fun.(*ast.SelectorExpr); ok &&
				selector.Sel.Name == "HasPrefix" &&
				len(node.Args) == 2 &&
				isCall(node.Args[0]) {
				literal(node.Args[1])
			}
		}
		return true
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		ast.Inspect(file, inspect)
	}
	for _, calls := range []map[string]bool{atCalls, plainCalls, statCalls, writeCalls, forkCalls} {
		for name := range calls {
			if !names[name] {
				test.Fatalf(
					"settle.go's sets hold %s and the package's syntax didn't yield it: the rule reads less than the code",
					name,
				)
			}
		}
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	return sorted
}

// Settle parses exactly the pinned calls: one it gains is red until the list, its sum and loom's copy move with it, so
// loom's tracer is held to it; one it drops is red too, so the list never names a call no reader parses.
func TestSettleParsesExactlyThePinnedCalls(test *testing.T) {
	test.Parallel()
	parsed, pinned := settleParsedCalls(test), pinnedSettleCalls(test)
	for _, name := range parsed {
		if !slices.Contains(pinned, name) {
			test.Errorf(
				"Settle parses %s, and testdata/settle-calls.txt doesn't list it: pin it here and in loom's copy, whose tests hold its tracer to it",
				name,
			)
		}
	}
	for _, name := range pinned {
		if !slices.Contains(parsed, name) {
			test.Errorf("testdata/settle-calls.txt lists %s, and Settle doesn't parse it", name)
		}
	}
}

// A namedCallExclusion is a string literal in this package's non-test files that spells a call strace 6.8's x86_64
// table knows and is no parse of a trace line: how many times its file holds it, in the same enclosing expression, and
// what it is.
type namedCallExclusion struct {
	count  int
	reason string
}

// namedCallExclusions are those literals, by file, the call they name, and the source text of the expression around
// each (Tests' ruling on 873f35e1: what the literal is, never the line it sits on, so an edit above it moves nothing).
// Every other such literal is one Settle parses, so it's in testdata/settle-calls.txt.
var namedCallExclusions = map[string]namedCallExclusion{
	`buildcache.go "read" in os.Getenv("ADAMIC_BUILD_CACHE") == "read"`: {
		1,
		"ADAMIC_BUILD_CACHE=read, the cache mode that reads products and never builds them",
	},
	`reads.go "read" in os.Getenv("ADAMIC_BUILD_CACHE") == "read"`: {
		1,
		"ADAMIC_BUILD_CACHE=read, readMode's test of the same mode",
	},
}

// Every string literal in this package's non-test files (import paths aside) that names a call strace 6.8's x86_64
// table knows, whole or as "name(" the way strace's line spells it (namedCalls), is either one the pinned list holds or
// a pinned exclusion, by file and enclosing expression, counted. It's the proof under the shape reader above (Tests'
// and Node's rule, Oct 17): a parse that names its call is seen whatever carries the name, a helper's parameter of any
// name, a map that isn't a *Calls, a switch, a table of its own. Its one blind spot is a call name the code builds
// rather than writes, "open" + "at", which no literal spells. An exclusion whose expression is gone, or held a
// different number of times, is red too, so the list stays exactly the literals there are.
func TestEveryCallNamedInTheReaderIsPinned(test *testing.T) {
	test.Parallel()
	// The table is the nested cmd/traced package's file, never this package's own.
	// Reads: go/compiler/build_cache/cmd/traced/testdata/strace-6.8-x86_64.txt
	table, readError := os.ReadFile("cmd/traced/testdata/strace-6.8-x86_64.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	known := map[string]bool{}
	for _, line := range strings.Split(string(table), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 && !strings.HasPrefix(line, "#") {
			known[fields[1]] = true
		}
	}
	pinned := pinnedSettleCalls(test)
	paths, globError := filepath.Glob("*.go")
	if globError != nil {
		test.Fatal(globError)
	}
	seen := map[string]int{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		source, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		files := token.NewFileSet()
		file, parseFileError := parser.ParseFile(files, path, source, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		imports := map[*ast.BasicLit]bool{}
		for _, spec := range file.Imports {
			imports[spec.Path] = true
		}
		// The nodes enclosing the one inspected, outermost first: a literal's enclosing expression is the nearest.
		var stack []ast.Node
		ast.Inspect(file, func(node ast.Node) bool {
			if node == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, node)
			basic, ok := node.(*ast.BasicLit)
			if !ok || basic.Kind != token.STRING || imports[basic] {
				return true
			}
			value, unquoteError := strconv.Unquote(basic.Value)
			if unquoteError != nil {
				return true
			}
			enclosing := literalExpression(basic, stack)
			text := string(source[files.Position(enclosing.Pos()).Offset:files.Position(enclosing.End()).Offset])
			for _, name := range namedCalls(value) {
				if !known[name] || slices.Contains(pinned, name) {
					continue
				}
				at := fmt.Sprintf("%s %q in %s", path, name, text)
				if _, excluded := namedCallExclusions[at]; !excluded {
					test.Errorf(
						"%s:%d names a call strace traces (%s), and testdata/settle-calls.txt doesn't pin it: pin it (and loom's copy) if Settle parses it, or add it to namedCallExclusions with what it is",
						path,
						files.Position(basic.Pos()).Line,
						at,
					)
				}
				seen[at]++
			}
			return true
		})
	}
	for at, exclusion := range namedCallExclusions {
		if seen[at] != exclusion.count {
			test.Errorf(
				"namedCallExclusions holds %s %d times, and the package holds it %d: an exclusion is exactly the literals there are",
				at,
				exclusion.count,
				seen[at],
			)
		}
	}
}

// callInLine is a call as strace's line spells it, a name directly followed by its opening parenthesis, at a word
// boundary: "fanotify_mark(" in a literal a parse matches line text with.
var callInLine = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])([a-z0-9_]+)\(`)

// namedCalls are the call names a string literal spells: the whole literal, and every name in it followed by "(",
// as strace writes a call in its line (Tests' mutant on fb94405b4c: a parse by HasPrefix(call.arguments,
// "fanotify_mark(")).
func namedCalls(value string) []string {
	names := []string{value}
	for _, match := range callInLine.FindAllStringSubmatch(value, -1) {
		names = append(names, match[1])
	}
	return names
}

// literalExpression is the expression a literal is pinned by: its parent when that's an expression, so
// os.Getenv("X") == "read" keys a comparison and a map entry its own key and value; but the literal alone when it's
// an element of a table or a case's list, whose parent is the whole table or the whole case, body and all, which any
// edit in it would move (Reads' and Mentat's shoulds on loom 3203ee33, the same line as loom's). stack holds the
// literal last.
func literalExpression(literal *ast.BasicLit, stack []ast.Node) ast.Node {
	if len(stack) < 2 {
		return literal
	}
	switch parent := stack[len(stack)-2].(type) {
	case *ast.CompositeLit, *ast.CaseClause:
		return literal
	case ast.Expr:
		return parent
	}
	return literal
}

// literalExpression keys each shape a literal sits in: a comparison by the comparison, a call by the call, a map entry
// by its key and value, but a table's element, a case's list and a declaration by the literal alone (Mentat's should on
// loom eb4decef: no committed exclusion keys one yet, so the rule is held here).
func TestLiteralExpressionKeysEachShape(test *testing.T) {
	test.Parallel()
	source := `package p

var declared = "declared"

func f(x string) {
	_ = x == "compared"
	g("argument")
	_ = map[string]bool{"key": true}
	_ = []string{"element", "other"}
	switch x {
	case "cased":
		_ = 1
	}
}
`
	want := map[string]string{
		`"declared"`: `"declared"`,
		`"compared"`: `x == "compared"`,
		`"argument"`: `g("argument")`,
		`"key"`:      `"key": true`,
		`"element"`:  `"element"`,
		`"other"`:    `"other"`,
		`"cased"`:    `"cased"`,
	}
	files := token.NewFileSet()
	file, parseFileError := parser.ParseFile(files, "p.go", source, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	got := map[string]string{}
	var stack []ast.Node
	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, node)
		if basic, ok := node.(*ast.BasicLit); ok && basic.Kind == token.STRING {
			enclosing := literalExpression(basic, stack)
			got[basic.Value] = source[files.Position(enclosing.Pos()).Offset:files.Position(enclosing.End()).Offset]
		}
		return true
	})
	for literal, key := range want {
		if got[literal] != key {
			test.Errorf("%s is keyed by %q, want %q", literal, got[literal], key)
		}
	}
}
