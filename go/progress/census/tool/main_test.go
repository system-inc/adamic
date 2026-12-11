package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// census is what main runs, and main exits 1 with any error it returns, so an error here is the program's exit 1.
// The source directory holds a real program, so a census that skipped its format check would create the records
// file and reach lowering.
// Not parallel: test.Setenv sets CENSUS_MODULE_FORMAT in the shared process environment.
func TestUnknownModuleFormatStopsBeforeLowering(test *testing.T) {
	test.Setenv("CENSUS_MODULE_FORMAT", "commonjs")
	source := filepath.Join(test.TempDir(), "source")
	if makeError := os.Mkdir(source, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	program := []byte("export function value(): number { return 1; }\n")
	if writeError := os.WriteFile(filepath.Join(source, "entry.ts"), program, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	output := filepath.Join(test.TempDir(), "census.jsonl")
	censusError := census([]string{"census", source, output})
	if censusError == nil || !strings.Contains(censusError.Error(), `invalid CENSUS_MODULE_FORMAT "commonjs"`) {
		test.Fatalf("census accepted an unknown module format: %v", censusError)
	}
	if _, statError := os.Stat(output); !errors.Is(statError, fs.ErrNotExist) {
		test.Fatalf("census created its records file before checking the module format: %v", statError)
	}
}
