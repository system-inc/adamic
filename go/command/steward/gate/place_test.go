package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A position go prints is read as the tree's file by any of its spellings: relative as go prints the package it ran
// in, under the tree by its path or its resolved path, or by a tail that names a file of the tree, as a cached vet's
// output names another checkout's and -trimpath names a module's. One that names no file of the tree isn't placed.
func TestPlaceReadsEverySpellingOfATreesFile(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	if makeError := os.MkdirAll(filepath.Join(root, "internal", "apple"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	witness := filepath.Join(root, "internal", "apple", "witness_test.go")
	if writeError := os.WriteFile(witness, []byte("package apple\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	roots := []string{filepath.Join(root, "link")}
	if linkError := os.Symlink(root, roots[0]); linkError != nil {
		test.Fatal(linkError)
	}
	roots = append(roots, root)
	for position, want := range map[string]string{
		"./internal/apple/witness_test.go:5:19":                  "internal/apple/witness_test.go:5:19",
		"internal/apple/witness_test.go:5:19":                    "internal/apple/witness_test.go:5:19",
		roots[0] + "/internal/apple/witness_test.go:7:2":         "internal/apple/witness_test.go:7:2",
		root + "/internal/apple/witness_test.go:7:2":             "internal/apple/witness_test.go:7:2",
		"/elsewhere/checkout/internal/apple/witness_test.go:9:1": "internal/apple/witness_test.go:9:1",
		"example.com/standin/internal/apple/witness_test.go:9:1": "internal/apple/witness_test.go:9:1",
		"/elsewhere/checkout/internal/apple/missing_test.go:9:1": "",
		"internal/apple/witness_test.go:x:1":                     "",
		"../outside/internal/apple/witness_test.go:9:1":          "internal/apple/witness_test.go:9:1",
		"internal/apple/witness_test.go":                         "",
	} {
		file, line, column, placed := Place(position, roots)
		got := ""
		if placed {
			got = fmt.Sprintf("%s:%d:%d", file, line, column)
		}
		if got != want {
			test.Errorf("Place(%q) = %q, want %q", position, got, want)
		}
	}
}
