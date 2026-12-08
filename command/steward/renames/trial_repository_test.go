//go:build record_replay

package renames

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// trialRepository is a bare repository the generator lists its cuts in, each blob written once.
type trialRepository struct {
	built          repository
	indexDirectory string
	blobs          map[string]string
}

// commit writes files, path to content, as a commit's whole tree, and answers the commit's name.
func (trials trialRepository) commit(test *testing.T, files map[string]string) string {
	test.Helper()
	indexed := CommandGit(
		trials.built.directory,
		append(slices.Clone(trials.built.environment), "GIT_INDEX_FILE="+filepath.Join(trials.indexDirectory, "index")),
	)
	runGit(test, indexed, nil, "read-tree", "--empty")
	var entries bytes.Buffer
	for _, file := range slices.Sorted(maps.Keys(files)) {
		blob, written := trials.blobs[files[file]]
		if !written {
			blob = runGit(test, trials.built.git(), []byte(files[file]), "hash-object", "-w", "--stdin")
			trials.blobs[files[file]] = blob
		}
		fmt.Fprintf(&entries, "100644 %s\t%s\x00", blob, file)
	}
	runGit(test, indexed, entries.Bytes(), "update-index", "-z", "--index-info")
	tree := runGit(test, indexed, nil, "write-tree")
	return runGit(test, indexed, nil, "commit-tree", "-m", "commit", tree)
}

// list lists a cut's candidate against its base.
func (trials trialRepository) list(test *testing.T, base map[string]string, candidate map[string]string) Listing {
	test.Helper()
	listing, listError := List(trials.built.git(), trials.commit(test, base), trials.commit(test, candidate))
	if listError != nil {
		test.Fatal(listError)
	}
	return listing
}
