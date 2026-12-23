// Package cycle_programs lists the programs of the tree that go/compiler/lower compares its two cycle finders on. It
// asks git for the tracked files and hands out only those it keeps, so lower's key holds the programs, by the lines
// lower declares, and none of the tree's other names: a walk of the tree would list them all, and lower's tests would
// run for any file added or removed anywhere. The guard beside it walks the tree instead, and is red when a program
// there isn't listed, or is and no line of lower's holds it.
package cycle_programs

import (
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// fixtureFolders are the folders whose TypeScript files are programs too. Every .a file is one, wherever it lies.
var fixtureFolders = []string{
	"go/tests/oracle/testdata/",
	"go/compiler/lower/testdata/",
	"go/tests/typescript/fixtures/cycles/",
}

// tooLarge is a stress input whose scanning reference doesn't fit in a house box's memory. The four other large ones
// from the same generators are compared, so this exclusion is by name and for this one alone.
const tooLarge = "go/compiler/lower/testdata/loom-implied-target/followup/objects-4096.a"

// List is every program of the tree at root, each by its path from root, sorted.
func List(root string) ([]string, error) {
	entries, filesError := tracked.Files(root)
	if filesError != nil {
		return nil, filesError
	}
	var programs []string
	for _, entry := range entries {
		if !entry.Submodule() && isProgram(entry.Path) {
			programs = append(programs, entry.Path)
		}
	}
	slices.Sort(programs)
	return programs, nil
}

// isProgram says the file at name, a path from the tree's root, is one the cycle finders are compared on.
func isProgram(name string) bool {
	if name == tooLarge || strings.HasPrefix(name, "go/tests/oracle/testdata/bind_runtime/") {
		return false
	}
	switch path.Ext(name) {
	case ".a":
		return true
	case ".ts", ".tsx":
		return slices.ContainsFunc(fixtureFolders, func(folder string) bool { return strings.HasPrefix(name, folder) })
	}
	return false
}
