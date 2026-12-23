package oracle

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// A product's key names the files it's built from, and the build floor reads that list from the recipe's source, so a
// recipe asked for one of several programs names them all: a path made of a fixture's name is one the floor can't read,
// and the package would run in every merge. An edit to one program then builds the products of the others again too.

// listedProgram is program, a path from the repository's root, for a recipe whose product names listed, files and
// folders by such paths. One that listed doesn't hold fails the test: its product would be found again after an edit
// to it.
func listedProgram(test *testing.T, listed []string, program string) string {
	test.Helper()
	if !listsProgram(listed, program) {
		test.Fatalf("no file or folder its product names holds %s, so add it to the recipe's list", program)
	}
	return program
}

// listsProgram says listed names program itself or a folder it lies in, both as paths are written with nothing to
// clean, so a program that leaves its folder by a `..` lies in none.
func listsProgram(listed []string, program string) bool {
	return path.Clean(program) == program && slices.ContainsFunc(listed, func(each string) bool {
		return program == each || strings.HasPrefix(program, each+"/")
	})
}

// A program is listed by its own path or by a folder above it, and by neither a folder whose name it only opens with
// nor one it leaves again. Mutants: a folder matched by how its name opens; a path taken as it is written.
func TestAProgramIsListedByItsPathOrAFolderAboveIt(test *testing.T) {
	test.Parallel()
	listed := []string{"testdata/watch", "testdata/alone.a"}
	for program, want := range map[string]bool{
		"testdata/watch/create.a":        true,
		"testdata/watch/deep/create.a":   true,
		"testdata/alone.a":               true,
		"testdata/other.a":               false,
		"testdata/watch_file/create.a":   false,
		"testdata/watch.a":               false,
		"testdata/alone.a.d.a.ts":        false,
		"testdata/watch/../other.a":      false,
		"testdata/watch/../watch/deep.a": false,
	} {
		if got := listsProgram(listed, program); got != want {
			test.Errorf("%s is listed: %t, want %t", program, got, want)
		}
	}
}
