package meter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Keep these Python suites in the Go gate too. Their local fixtures include Go
// compiler witnesses; each suite has its own bound and file-backed output.
func TestReportPython(test *testing.T) {
	test.Parallel()
	runPython(test, "report_test")
}
func TestEntryPython(test *testing.T) {
	test.Parallel()
	runPython(test, "entry_test")
}
func TestCompilerPython(test *testing.T) {
	test.Parallel()
	// Its probe repository holds this tree's own copies of the pass ledger and of the reader of cohere's TypeScript
	// path.
	// Reads: go/progress/census/latent/pass_ledger.go.txt
	// Reads: go/setup/cohere-typescript-path.sh
	runPython(test, "compiler_test")
}
func TestGeneratorPython(test *testing.T) {
	test.Parallel()
	// It runs go run on the state copier from the root, so go compiles that folder and the package it imports, and
	// reads the root's go.mod for them.
	// Reads: go.mod
	// Reads: go/progress/census/latent/declared/*
	// Reads: go/progress/census/latent/state_copy/*
	runPython(test, "generator_test")
}
func TestNodeReadinessPython(test *testing.T) {
	test.Parallel()
	runPython(test, "node_readiness_test")
}

func runPython(test *testing.T, module string) {
	test.Helper()
	// report.py, which every suite here but two imports, puts the latent census's folder first on Python's path and
	// takes pass_ledger from it. Python lists that folder and this one for each module it imports, and a file in either
	// can stand in for one of the standard library.
	// Reads: go/progress/census/latent/*.py
	// Reads paths: go/progress/census/latent/*
	// Reads paths: go/progress/meter/*
	path := filepath.Join(test.TempDir(), "python.log")
	log, createError := os.Create(path)
	if createError != nil {
		test.Fatal(createError)
	}
	command := toolchain.CommandContextIn(test.Context(), ".", "python3", "-E", "-S", "-B", "-m", "unittest", module)
	command.Env = append(command.Env, "PYTHONDONTWRITEBYTECODE=1")
	// Both streams are copied into the one log as they arrive, as unittest's two streams went to it before.
	runError := child_guard.CaptureTo(test_deadline.Context(test), command, log, log)
	if closeError := log.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	output, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	if runError != nil {
		test.Fatalf("%s: %v\n%s", module, runError, output)
	}
	test.Logf("%s: %s", module, output)
}
