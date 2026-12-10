package overlay_text

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestRelationViewScanAndUnitsShareFileChecker(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../lower.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	_, run, found := strings.Cut(string(source), "func latentRun(")
	if !found {
		test.Fatal("missing latentRun")
	}
	run, _, _ = strings.Cut(run, "\nfunc ")
	// The file loop borrows one checker. Both fresh lowerings capture it and
	// the scan map stays inside that same iteration.
	previous := -1
	for _, line := range []string{
		"for _, file := range program.Files() {",
		"checker, release := program.Checker(ctx, file)",
		"fresh := func() *lowering {",
		"checker: checker,",
		"var relationViews map[*ast.Node]relationView",
		"scan := fresh()",
		"scan.latentScan(file, &namespaceFacts)",
		"relationViews = scan.relationViews",
		"for _, node := range file.Statements.Nodes {",
		"l := fresh()",
		"l.relationViews = maps.Clone(relationViews)",
		"release()",
	} {
		at := strings.Index(run, line)
		if at <= previous || strings.Count(run, line) != 1 {
			test.Fatalf("expected one ordered occurrence of %q in latentRun", line)
		}
		previous = at
	}
	if strings.Count(run, ".Checker(") != 1 || strings.Count(run, "checker:") != 1 ||
		strings.Contains(run, ".checker =") {
		test.Fatal("revisit carrying the scan's checker types if units change checker")
	}
}

func TestRelationViewUntakenCheckStaysOutOfScopedTail(test *testing.T) {
	test.Parallel()
	// Reads: measure/typescript/census/latent/pass_ledger.go.txt
	source, readError := os.ReadFile("../pass_ledger.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "pass_ledger.go.txt", source, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	const name = "checkRelationViewsTaken"
	entries := 0
	ast.Inspect(file, func(node ast.Node) bool {
		literal, ok := node.(*ast.CompositeLit)
		if !ok {
			return true
		}
		for _, element := range literal.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, named := field.Key.(*ast.Ident)
			quotedName, quoted := field.Value.(*ast.BasicLit)
			if named && key.Name == "Name" && quoted && quotedName.Value == strconv.Quote(name) {
				entries++
				if len(literal.Elts) != 1 {
					test.Error("revisit the whole-file relation-view install before scoping the untaken check")
				}
			}
		}
		return true
	})
	if entries != 1 {
		test.Fatalf("found %d ledger entries for %s, want one omitted entry", entries, name)
	}
	// Reads: measure/typescript/census/latent/scoped_tail.go.txt
	tail, readError := os.ReadFile("../scoped_tail.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	if strings.Contains(string(tail), name) {
		test.Fatal("revisit the whole-file relation-view install before adding the untaken check to the scoped tail")
	}
}
