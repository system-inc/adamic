package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A lowering refusal names its file as the command was typed, relative to the working directory, as
// `adamic --help` promises (#vr4g8tk). A var is refused by lowering ("use const or let"), so `adamic c refused.a`
// run beside the file stops there. Mutant (go/command/adamic/relative-paths.mutants.md, A): compileLibrary shortening
// "adamic: "+lowerWithOptionsError.Error() again, which never matches the working directory, so the absolute path comes
// back.
func TestLoweringRefusalNamesTheFileAsTyped(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	if writeError := os.WriteFile(
		filepath.Join(directory, "refused.a"),
		[]byte("var total: number = 1;\nconsole.log(String(total));\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestExplainChecksDriver$", "--", "c", "refused.a")
	command.Dir = directory
	command.Env = append(os.Environ(), "ADAMIC_EXPLAIN_TEST_DRIVER=1")
	var output bytes.Buffer
	var diagnostic bytes.Buffer
	command.Stdout, command.Stderr = &output, &diagnostic
	code := 0
	if runError := command.Run(); runError != nil {
		exit, ok := runError.(*exec.ExitError)
		if !ok {
			test.Fatal(runError)
		}
		code = exit.ExitCode()
	}
	text := diagnostic.String()
	if code != 1 ||
		!strings.HasPrefix(text, "adamic: refused.a:1:") ||
		!strings.Contains(text, "use const or let") ||
		strings.Contains(text, directory) {
		test.Fatalf(
			"adamic c refused.a from its own directory: exit %d, stderr %q; want exit 1 and the refusal at refused.a:1, with no absolute path",
			code,
			text,
		)
	}
}

// relative shortens only a text that starts with the working directory, so no call in this package hands it a text
// that starts with a prefix instead: "adamic: " goes outside the call. Mutant (relative-paths.mutants.md, B): worker's
// build error shortened with its prefix inside, which no test runs through the command.
func TestRelativeIsNeverHandedAPrefixedText(test *testing.T) {
	test.Parallel()
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/command/adamic/*
	files, globError := filepath.Glob("*.go")
	if globError != nil {
		test.Fatal(globError)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		set := token.NewFileSet()
		file, parseFileError := parser.ParseFile(set, path, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			if name, ok := call.Fun.(*ast.Ident); !ok || name.Name != "relative" {
				return true
			}
			sum, ok := call.Args[0].(*ast.BinaryExpr)
			if !ok || sum.Op != token.ADD {
				return true
			}
			if literal, ok := sum.X.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				if text, unquoteError := strconv.Unquote(literal.Value); unquoteError == nil && text != "" {
					test.Errorf(
						"%s: relative is handed a text starting %q, which it never shortens; put the prefix outside the call",
						set.Position(call.Pos()),
						text,
					)
				}
			}
			return true
		})
	}
}
