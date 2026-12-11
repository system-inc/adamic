package runtime_products

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runtimeFiles is what every runtime archive is keyed by, and build_cache values a directory by every name and file
// under it, so a test that sat under one of them would rebuild all of the archives each time it changed, the waste
// #tb722h2 ends. This holds every runtimeFiles entry to holding no Go test, and to being there. Its mutant:
// runtimeFiles naming go/compiler/native_runtime whole again, where the source paths guard's test sits (Performance's
// should on H1).
func TestRuntimeFilesHoldNoTest(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	for _, entry := range runtimeFiles {
		// Reads paths: go/compiler/native_runtime/*
		walkError := filepath.WalkDir(filepath.Join(
			root,
			filepath.FromSlash(entry),
		), func(path string, file fs.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			if !file.IsDir() && strings.HasSuffix(file.Name(), "_test.go") {
				relative, relativePathError := filepath.Rel(root, path)
				if relativePathError != nil {
					return relativePathError
				}
				test.Errorf(
					"runtimeFiles' %s holds the test %s, which every runtime archive's key would then hold",
					entry,
					filepath.ToSlash(relative),
				)
			}
			return nil
		})
		if os.IsNotExist(walkError) {
			test.Errorf("runtimeFiles names %s, which isn't there", entry)
		} else if walkError != nil {
			test.Fatal(walkError)
		}
	}
}
