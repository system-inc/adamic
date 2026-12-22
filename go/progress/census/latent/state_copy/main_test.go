package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

func TestUnknownMutableContainerFailsLoudly(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	folder := filepath.Join(root, "go", "compiler", "lower")
	if createDirectoryError := os.MkdirAll(folder, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	input := filepath.Join(folder, "lower.go")
	output := filepath.Join(root, "copy.go")
	source := "package lower\ntype hidden []int\ntype lowering struct {state hidden}\n"
	if writeError := os.WriteFile(input, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	log, createError := os.Create(filepath.Join(root, "generation.log"))
	if createError != nil {
		test.Fatal(createError)
	}
	command := exec.Command(statecopy(test), root, input, output)
	command.Stdout = log
	command.Stderr = log
	runError := command.Run()
	if closeError := log.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	text, readError := os.ReadFile(filepath.Join(root, "generation.log"))
	if readError != nil {
		test.Fatal(readError)
	}
	if runError == nil ||
		!strings.Contains(string(text), "mutable named container hidden requires an explicit copier") {
		test.Fatalf("unknown state shape survived: %v %s", runError, text)
	}
	if _, statError := os.Stat(output); !os.IsNotExist(statError) {
		test.Fatal("generator published partial output")
	}
}

func TestUnknownForeignPointerFailsLoudly(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	folder := filepath.Join(root, "go", "compiler", "lower")
	if createDirectoryError := os.MkdirAll(folder, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	input := filepath.Join(folder, "lower.go")
	output := filepath.Join(root, "copy.go")
	source := "package lower\nimport \"sync\"\ntype lowering struct {state *sync.Mutex}\n"
	if writeError := os.WriteFile(input, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	log, createError := os.Create(filepath.Join(root, "generation.log"))
	if createError != nil {
		test.Fatal(createError)
	}
	command := exec.Command(statecopy(test), root, input, output)
	command.Stdout = log
	command.Stderr = log
	runError := command.Run()
	if closeError := log.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	text, readError := os.ReadFile(filepath.Join(root, "generation.log"))
	if readError != nil {
		test.Fatal(readError)
	}
	if runError == nil ||
		!strings.Contains(string(text), "foreign or unrecognized pointer *sync.Mutex requires an explicit copier") {
		test.Fatalf("foreign mutable state survived: %v %s", runError, text)
	}
	if _, statError := os.Stat(output); !os.IsNotExist(statError) {
		test.Fatal("generator published partial output")
	}
}

// statecopy is this package's command, a keyed product (`GOWORK=off`, as go run built it), so no test runs go.
func statecopy(test testing.TB) string {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.GoBuild(test, "statecopy", "./go/progress/census/latent/state_copy", nil, "GOWORK=off")
}

func TestProduct_Statecopy(test *testing.T) {
	test.Parallel()
	statecopy(test)
}
