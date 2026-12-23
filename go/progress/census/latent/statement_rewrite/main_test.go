package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/progress/census/latent/declared"
)

func TestMissingStatementFailsWithMethodName(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	input := filepath.Join(root, "source.go")
	output := filepath.Join(root, "output.go")
	if writeError := os.WriteFile(
		input,
		[]byte("package lower\nfunc (lowering *lowering) another() {}\n"),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	log, createError := os.Create(filepath.Join(root, "rewrite.log"))
	if createError != nil {
		test.Fatal(createError)
	}
	command := exec.Command(statementrewrite(test), input, output)
	command.Stdout = log
	command.Stderr = log
	runError := command.Run()
	if closeError := log.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	text, readError := os.ReadFile(filepath.Join(root, "rewrite.log"))
	if readError != nil {
		test.Fatal(readError)
	}
	if runError == nil ||
		!strings.Contains(string(text), "lowering.statement: expected exactly one function, found 0") {
		test.Fatalf("missing statement mutant survived: %v %s", runError, text)
	}
	if _, statError := os.Stat(output); !os.IsNotExist(statError) {
		test.Fatal("rewrite published partial output")
	}
}

// rewritten runs the command on source and returns its output file's text (empty if none) and its log.
func rewritten(test *testing.T, source string) (string, string, error) {
	test.Helper()
	root := test.TempDir()
	input := filepath.Join(root, "source.go")
	output := filepath.Join(root, "output.go")
	if writeError := os.WriteFile(input, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return rewrittenFile(test, input, output)
}

func rewrittenFile(test *testing.T, input, output string) (string, string, error) {
	test.Helper()
	log, createError := os.Create(output + ".log")
	if createError != nil {
		test.Fatal(createError)
	}
	command := exec.Command(statementrewrite(test), input, output)
	command.Stdout = log
	command.Stderr = log
	runError := command.Run()
	if closeError := log.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	text, readError := os.ReadFile(output + ".log")
	if readError != nil {
		test.Fatal(readError)
	}
	// A refused rewrite writes no output, which reads as empty.
	result, readError := os.ReadFile(output)
	if readError != nil && !errors.Is(readError, fs.ErrNotExist) {
		test.Fatal(readError)
	}
	return string(result), string(text), runError
}

// The signature's types are the contract, not its names: the named results Diagnostics' debug source lines need
// (f2cf1ebb, #mdaed6m) rewrite as the unnamed form does, and the raw method keeps them.
func TestStatementRewriteAcceptsNamedAndUnnamedResults(test *testing.T) {
	test.Parallel()
	for name, signature := range map[string]string{
		"unnamed": "(node *ast.Node) ([]ir.Statement, error)",
		"named":   "(node *ast.Node) (result []ir.Statement, statementError error)",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			output, log, rewrittenError := rewritten(
				test,
				"package lower\nfunc (lowering *lowering) statement"+signature+" { return nil, nil }\n",
			)
			if rewrittenError != nil {
				test.Fatalf("%s signature refused: %v %s", name, rewrittenError, log)
			}
			if !strings.Contains(output, "func (lowering *lowering) latentStatementRaw"+signature) {
				test.Fatalf("the raw method lost its signature:\n%s", output)
			}
			if !strings.Contains(output, "return lowering.latentStatement(node)") {
				test.Fatalf("no latent wrapper:\n%s", output)
			}
		})
	}
}

// Any other shape still fails closed, naming the signature it met.
func TestStatementRewriteRefusesOtherSignatures(test *testing.T) {
	test.Parallel()
	for name, signature := range map[string]string{
		"one result":        "(node *ast.Node) []ir.Statement",
		"another type":      "(node *ast.Node) ([]ir.Expression, error)",
		"two parameters":    "(node *ast.Node, depth int) ([]ir.Statement, error)",
		"another parameter": "(node ast.Node) ([]ir.Statement, error)",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			output, log, rewrittenError := rewritten(
				test,
				"package lower\nfunc (lowering *lowering) statement"+signature+" { panic(0) }\n",
			)
			if rewrittenError == nil || !strings.Contains(log, "lowering.statement: unsupported signature") {
				test.Fatalf("%s survived: %v %s", name, rewrittenError, log)
			}
			if output != "" {
				test.Fatal("rewrite published partial output")
			}
		})
	}
}

// Main's own lowering.statement rewrites, so a signature change in go/compiler/lower reds here, at its author's change,
// not at the next meter run.
func TestStatementRewriteReadsMainStatements(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	lower, absolutePathError := filepath.Abs("../../../../compiler/lower")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	input, findError := declared.Method(lower, "lowering", "statement")
	if findError != nil {
		test.Fatal(findError)
	}
	output, log, rewrittenFileError := rewrittenFile(test, input, filepath.Join(test.TempDir(), filepath.Base(input)))
	if rewrittenFileError != nil || !strings.Contains(output, "func (lowering *lowering) latentStatementRaw(") {
		test.Fatalf("main's lowering.statement doesn't rewrite: %v %s", rewrittenFileError, log)
	}
}

// statementrewrite is this package's command, a keyed product (`GOWORK=off`, as go run built it), so no test runs go.
func statementrewrite(test testing.TB) string {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.GoBuild(
		test,
		"statementrewrite",
		"./go/progress/census/latent/statement_rewrite",
		nil,
		"GOWORK=off",
	)
}

func TestProduct_Statementrewrite(test *testing.T) {
	test.Parallel()
	statementrewrite(test)
}
