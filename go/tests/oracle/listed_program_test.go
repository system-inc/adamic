package oracle

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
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

// loweredListed is program checked and lowered, as lowered does it, for a recipe whose product names listed. A file of
// the tree it loads that the product doesn't name fails the test: an edit to that file would leave the product's key
// still. An import of one can only come with an edit to a file the product does name, so its recipe runs then.
func loweredListed(test *testing.T, listed []string, program string) (*ir.Program, error) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, listedProgram(test, listed, program)))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if unnamed := unnamedFiles(listed, program, filesLoaded(test, path)); len(unnamed) > 0 {
		test.Fatalf("%s loads %q, which its product doesn't name: name the folder it lies in", program, unnamed)
	}
	return lowered(test, path)
}

// filesLoaded are the files of the tree the program at the absolute path at loads, itself and every module it imports,
// one it only takes types from among them, by their paths from the repository's root.
func filesLoaded(test *testing.T, at string) []string {
	test.Helper()
	loaded, loadError := load.Load([]string{at})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	var files []string
	for _, file := range loaded.SourceFiles() {
		name := filepath.ToSlash(file.FileName().AsString())
		// The checker knows x.a as x.a.ts, a name no file has.
		if _, statError := os.Lstat(name); statError != nil {
			name = strings.TrimSuffix(name, ".ts")
		}
		if relative, isInside := strings.CutPrefix(name, filepath.ToSlash(root)+"/"); isInside {
			files = append(files, relative)
		}
	}
	return files
}

// unnamedFiles are those of files the product of program doesn't name: program itself, a file in a folder of listed and
// one the compiler is built from are named. Another program of listed isn't: a new file could win the import that led
// to it, and nothing would name that one.
func unnamedFiles(listed []string, program string, files []string) []string {
	folders := slices.Concat(compiler_inputs.Lowering(), listed)
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool {
		return file == program || !slices.Contains(folders, file) && listsProgram(folders, file)
	})
}

// A file a program loads is named by a folder of its product's list, by being the program or by being the compiler's,
// and not by being another program of the list. Mutant: another program's own entry names it.
func TestAFileAProgramLoadsIsNamedByItsFolder(test *testing.T) {
	test.Parallel()
	listed := []string{"testdata/watch", "testdata/alone.a", "testdata/other.a"}
	files := []string{
		"testdata/alone.a",
		"testdata/other.a",
		"testdata/watch/create.a",
		"testdata/deep/x.a",
		"go/compiler/load/load.go",
	}
	want := []string{"testdata/other.a", "testdata/deep/x.a"}
	if got := unnamedFiles(listed, "testdata/alone.a", files); !slices.Equal(got, want) {
		test.Errorf("the files no product names are %q, want %q", got, want)
	}
}

// What a program imports counts among the files it loads, though Load was given the program alone. Mutant: only the
// files Load was given are read, and an import from outside the list passes.
func TestWhatAProgramImportsIsAmongTheFilesItLoads(test *testing.T) {
	test.Parallel()
	folder := "go/tests/oracle/testdata/async_review/refused/modules/"
	path, absolutePathError := filepath.Abs(filepath.Join(repository, folder+"main.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	files := filesLoaded(test, path)
	slices.Sort(files)
	if want := []string{folder + "main.a", folder + "sibling.a", folder + "suspended.a"}; !slices.Equal(files, want) {
		test.Errorf("main.a loads %q, want %q", files, want)
	}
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
