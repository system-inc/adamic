package refusal_rewrite

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"
)

func minimalRefusalSource(test *testing.T) []byte {
	test.Helper()
	source, readError := os.ReadFile("testdata/two-outer-returns.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	return source
}

func TestFullOwnerGuardRequiresFunctionDeclaration(test *testing.T) {
	test.Parallel()
	output, rewriteError := Rewrite(minimalRefusalSource(test))
	if rewriteError != nil {
		test.Fatal(rewriteError)
	}
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "rewritten.go", output, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	guards := 0
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "latentRefuse" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			conditional, ok := node.(*ast.IfStmt)
			if !ok {
				return true
			}
			condition := printed(conditional.Cond)
			if !strings.Contains(condition, "latentFullEnabled()") {
				return true
			}
			guards++
			// Evaluate the actual emitted condition with Go's constant evaluator.
			// Full mode owns a function body only when both facts hold; a non-function
			// has no body to inspect, and disabled full mode must use the ordinary path.
			for _, probe := range []struct {
				full bool
				kind int
				want bool
			}{
				{false, 0, false}, {false, 1, false}, {true, 0, false}, {true, 1, true},
			} {
				expression := strings.NewReplacer(
					"latentFullEnabled()",
					fmt.Sprint(probe.full),
					"node.Kind",
					fmt.Sprint(probe.kind),
					"ast.KindFunctionDeclaration",
					"1",
				).Replace(condition)
				evaluated, evalError := types.Eval(token.NewFileSet(), nil, token.NoPos, expression)
				if evalError != nil {
					test.Fatalf("evaluating emitted owner guard %q: %v", expression, evalError)
				}
				if evaluated.Value == nil || evaluated.Value.Kind() != constant.Bool {
					test.Fatalf("owner guard is not boolean: %q", expression)
				}
				if got := constant.BoolVal(evaluated.Value); got != probe.want {
					test.Errorf(
						"owner guard %q: full=%v function=%v got %v, want %v",
						condition,
						probe.full,
						probe.kind == 1,
						got,
						probe.want,
					)
				}
			}
			return true
		})
	}
	if guards != 2 {
		test.Fatalf("expected guards for both refusal walkers, found %d", guards)
	}
}

func TestRewriteAcceptsTwoOuterRefusalReturns(test *testing.T) {
	test.Parallel()
	source := minimalRefusalSource(test)
	before, parseFileError := parser.ParseFile(token.NewFileSet(), "before.go", source, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	returns := 0
	ast.Inspect(before, func(node ast.Node) bool {
		if _, nested := node.(*ast.FuncLit); nested {
			return false
		}
		if _, returned := node.(*ast.ReturnStmt); returned {
			returns++
		}
		return true
	})
	if returns != 2 {
		test.Fatalf("minimal supported refusal input has %d outer returns, want 2", returns)
	}
	output, rewriteError := Rewrite(source)
	if rewriteError != nil {
		test.Fatalf("supported two-return refusal rejected: %v", rewriteError)
	}
	after, parseFileError := parser.ParseFile(token.NewFileSet(), "after.go", output, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	var original *ast.FuncDecl
	var production *ast.FuncDecl
	latent := false
	for _, declaration := range before.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == "refuse" {
			original = function
		}
	}
	for _, declaration := range after.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok {
			if function.Name.Name == "refuse" {
				production = function
			}
			if function.Name.Name == "latentRefuse" {
				latent = true
			}
		}
	}
	if original == nil || production == nil || printed(original) != printed(production) {
		test.Fatal("production refusal changed")
	}
	if !latent {
		test.Fatal("two-return input did not produce the latent refusal walker")
	}
}
