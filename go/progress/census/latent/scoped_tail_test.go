package latent

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"testing"
)

// scopedStepCases are the passes latentScopedStep names, in the order of its switch.
func scopedStepCases(source []byte) ([]string, error) {
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "scoped_tail.go.txt", source, 0)
	if parseFileError != nil {
		return nil, parseFileError
	}
	var names []string
	for _, declaration := range file.Decls {
		function, isFunction := declaration.(*ast.FuncDecl)
		if !isFunction || function.Name.Name != "latentScopedStep" {
			continue
		}
		for _, statement := range function.Body.List {
			choice, isSwitch := statement.(*ast.SwitchStmt)
			if !isSwitch {
				continue
			}
			for _, statement := range choice.Body.List {
				clause, isClause := statement.(*ast.CaseClause)
				if !isClause {
					return nil, fmt.Errorf("latentScopedStep's switch holds something that isn't a case")
				}
				for _, value := range clause.List {
					text, isText := value.(*ast.BasicLit)
					if !isText || text.Kind != token.STRING {
						return nil, fmt.Errorf("a case of latentScopedStep isn't a pass's name")
					}
					name, unquoteError := strconv.Unquote(text.Value)
					if unquoteError != nil {
						return nil, unquoteError
					}
					names = append(names, name)
				}
			}
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("latentScopedStep names no pass, so this reads the wrong function")
	}
	return names, nil
}

// The table's scoped passes and latentScopedStep's cases are the same list. A pass marked scoped with no case panics on
// every unit of the census and stops every pass after it from being measured (#s21g570), and a case the table doesn't
// mark is never run.
func TestLatentScopedStepsHaveTheirCasesS21g570(test *testing.T) {
	test.Parallel()
	ledger, readError := os.ReadFile("pass_ledger.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	table, tableError := passLedgerTable(ledger)
	if tableError != nil {
		test.Fatal(tableError)
	}
	var scoped []string
	for _, step := range table {
		if step.Scoped {
			scoped = append(scoped, step.Name)
		}
	}
	source, readError := os.ReadFile("scoped_tail.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	cases, casesError := scopedStepCases(source)
	if casesError != nil {
		test.Fatal(casesError)
	}
	if !slices.Equal(scoped, cases) {
		test.Fatalf("the table's scoped passes: %v\nlatentScopedStep's cases: %v", scoped, cases)
	}
}
