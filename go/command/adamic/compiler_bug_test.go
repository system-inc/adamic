package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// A panic in the compiler exits 4 with "adamic: compiler bug:", its value and its stack, never Go's 2, which is
// usage's. Mutants: reportCompilerBug without its recover (the panic escapes the test), or setting 2.
func TestCompilerBugExitsFour(test *testing.T) {
	test.Parallel()
	var output bytes.Buffer
	code := func() (code int) {
		defer reportCompilerBug(&code, &output)
		panic("probe")
	}()
	if code != 4 ||
		!strings.HasPrefix(output.String(), "adamic: compiler bug: probe\n") ||
		!strings.Contains(output.String(), "goroutine ") {
		test.Fatalf(
			"a compiler panic: exit %d, stderr %q; want exit 4, the panic's value and its stack",
			code,
			output.String(),
		)
	}
	output.Reset()
	code = func() (code int) {
		defer reportCompilerBug(&code, &output)
		return 1
	}()
	if code != 1 || output.Len() != 0 {
		test.Fatalf(
			"no panic: exit %d, stderr %q; want the command's own exit 1 and nothing written",
			code,
			output.String(),
		)
	}
}

// supplierPanic is what the driver's runtime supplier panics with, so the command's report can be read for it.
const supplierPanic = "probe: the runtime supplier panicked"

// A panic deep in a real build, through the real command: the driver below supplies native's runtime archive with a
// function that panics, so `adamic build` panics inside native.Build on run's goroutine, as a compiler bug there
// would. Real programs that panic the compiler come and go as they're fixed (#my60v84), which is why this one is made.
// Mutant: delete run's defer (exit 2).
func TestCompilerPanicExitsFourThroughTheCommand(test *testing.T) {
	test.Parallel()
	// No deadline of its own: the unit's bounds a hang, and one here would read a loaded box as a red.
	command := exec.Command(
		os.Args[0],
		"-test.run=^TestCompilerBugDriver$",
		"--",
		"build",
		"testdata/build_target.a",
		"-o",
		filepath.Join(test.TempDir(), "program"),
	)
	command.Env = append(os.Environ(), "ADAMIC_COMPILER_BUG_DRIVER=1")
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
	if code != 4 ||
		output.Len() != 0 ||
		!strings.HasPrefix(diagnostic.String(), "adamic: compiler bug: "+supplierPanic+"\n") ||
		!strings.Contains(diagnostic.String(), "goroutine ") {
		test.Fatalf(
			"adamic build whose runtime supplier panics: exit %d, stdout %q, stderr %q; want exit 4 and the compiler bug with its stack",
			code,
			output.String(),
			diagnostic.String(),
		)
	}
}

// Not parallel: it replaces native's process-wide runtime supplier, in the driver's own process only.
func TestCompilerBugDriver(test *testing.T) {
	if os.Getenv("ADAMIC_COMPILER_BUG_DRIVER") != "1" {
		return
	}
	native_runtime.SupplyRuntimes(func(native_runtime.RuntimeRequest) (string, error) { panic(supplierPanic) })
	for index, argument := range os.Args {
		if argument == "--" {
			os.Exit(run(os.Args[index+1:]))
		}
	}
	test.Fatal("missing driver arguments")
}

// run's first statement defers reportCompilerBug on its own exit code, so every command is covered. Mutant: delete
// the defer.
func TestRunRecoversCompilerBugs(test *testing.T) {
	test.Parallel()
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "run" {
			continue
		}
		if len(function.Body.List) > 0 {
			if deferred, ok := function.Body.List[0].(*ast.DeferStmt); ok {
				if called, ok := deferred.Call.Fun.(*ast.Ident); ok &&
					called.Name == "reportCompilerBug" &&
					len(deferred.Call.Args) == 2 {
					if code, ok := deferred.Call.Args[0].(*ast.UnaryExpr); ok && code.Op == token.AND {
						if name, ok := code.X.(*ast.Ident); ok && name.Name == "code" {
							return
						}
					}
				}
			}
		}
		test.Fatal("run's first statement is not defer reportCompilerBug(&code, ...)")
	}
	test.Fatal("main.go has no run")
}
