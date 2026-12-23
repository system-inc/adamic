// Package program_source supplies the pinned upstream compiler corpus to Program tests.
package program_source

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// pinned is the upstream commit the corpus is taken from, as the tree at repository pins it.
func pinned(test testing.TB, repository string) string {
	test.Helper()
	data, readError := os.ReadFile(filepath.Join(repository, "adamic/language/source.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var pin struct {
		Commit string `json:"commit"`
	}
	if decodeError := json.Unmarshal(data, &pin); decodeError != nil {
		test.Fatal(decodeError)
	}
	return pin.Commit
}

// Inputs key the corpus, for a product whose build reads it to hold (build_cache.HoldingProducts). They name the pin
// and never where the checkout is, so a reader needs none.
func Inputs(test testing.TB, repository string) build_cache.Inputs {
	test.Helper()
	return build_cache.Inputs{
		Name: "program-tsc-source",
		Files: []string{
			"adamic/language/source.json",
			"go/internal/program_source",
			"go/tests/oracle/testdata/program_region/parse_manifest.json",
		},
		Flags:     []string{"typescript " + pinned(test, repository)},
		Toolchain: []string{build_cache.Tool("git", "--version"), build_cache.Tool("node", "--version")},
	}
}

// Request shares the owner's exact key and offline builder with BuiltElsewhere readers.
func Request(test testing.TB, repository string) (build_cache.Inputs, func(string) error) {
	test.Helper()
	source := os.Getenv("ADAMIC_TYPESCRIPT_SOURCE")
	if source == "" {
		test.Fatal(
			"ADAMIC_TYPESCRIPT_SOURCE must name the pinned upstream TypeScript checkout; Program sources never fetch",
		)
	}
	commit := pinned(test, repository)
	inputs := Inputs(test, repository)
	return inputs, func(directory string) error {
		files, pinnedFilesError := build_cache.PinnedFiles(source, inputs, commit, "Program compiler", func(
			path string,
		) bool {
			return strings.HasPrefix(path, "src/compiler/") || path == "scripts/processDiagnosticMessages.mjs"
		})
		if pinnedFilesError != nil {
			return pinnedFilesError
		}
		for _, file := range files {
			destination := filepath.Join(directory, filepath.FromSlash(file.Path))
			if createDirectoryError := os.MkdirAll(filepath.Dir(destination), 0o755); createDirectoryError != nil {
				return createDirectoryError
			}
			if writeError := os.WriteFile(destination, file.Data, 0o644); writeError != nil {
				return writeError
			}
		}
		command := exec.Command("node", "scripts/processDiagnosticMessages.mjs", "src/compiler/diagnosticMessages.json")
		command.Dir = directory
		if out, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("generate diagnostic messages: %w: %s", combinedOutputError, out)
		}
		data, readError := os.ReadFile(
			filepath.Join(repository, "go/tests/oracle/testdata/program_region/parse_manifest.json"),
		)
		if readError != nil {
			return readError
		}
		var manifest struct {
			Commit string `json:"typescript_commit"`
			Files  []struct {
				Path   string
				Sha256 string `json:"sha256"`
			}
		}
		if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
			return decodeError
		}
		if manifest.Commit != commit || len(manifest.Files) != 77 {
			return fmt.Errorf("wrong Program parse corpus: commit %s, %d files", manifest.Commit, len(manifest.Files))
		}
		for _, file := range manifest.Files {
			relative := strings.TrimPrefix(file.Path, "typescript/")
			data, readError := os.ReadFile(filepath.Join(directory, filepath.FromSlash(relative)))
			if readError != nil {
				return readError
			}
			if fmt.Sprintf("%x", sha256.Sum256(data)) != file.Sha256 {
				return fmt.Errorf("Program parse corpus hash mismatch: %s", relative)
			}
		}
		return nil
	}
}
