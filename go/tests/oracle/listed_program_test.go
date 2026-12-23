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
	"github.com/system-inc/adamic/go/internal/apple_imports"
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
	return path.Clean(program) == program && (slices.Contains(listed, program) || liesInAFolder(listed, program))
}

// liesInAFolder says a folder of listed is above file, a clean path. A folder doesn't lie in itself.
func liesInAFolder(listed []string, file string) bool {
	return slices.ContainsFunc(listed, func(each string) bool { return strings.HasPrefix(file, each+"/") })
}

// loweredListed is program checked and lowered, as lowered does it, for a recipe whose product names listed. A file of
// the tree it loads that the product doesn't name fails the test: an edit to that file would leave the product's key
// still. So does an import another file could win from outside the folders the product names. Either import can only
// come with an edit to a file the product does name, so its recipe runs then.
func loweredListed(test *testing.T, listed []string, program string) (*ir.Program, error) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, listedProgram(test, listed, program)))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	files := filesLoaded(test, path)
	if unnamed := unnamedFiles(listed, program, files); len(unnamed) > 0 {
		test.Fatalf("%s loads %q, which its product doesn't name: list their folder", program, unnamed)
	}
	open, openImportsError := openImports(repository, listed, files)
	if openImportsError != nil {
		test.Fatal(openImportsError)
	}
	if len(open) > 0 {
		test.Fatalf("a new file its product doesn't name could win an import of %s: %q", program, open)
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

// unnamedFiles are those of files the product of program doesn't name. A program listed by its own path names itself
// and nothing else. One in a folder of listed names every file in such a folder, and those the compiler is built from.
func unnamedFiles(listed []string, program string, files []string) []string {
	folders := slices.Concat(compiler_inputs.Lowering(), listed)
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool {
		return file == program || !slices.Contains(listed, program) && liesInAFolder(folders, file)
	})
}

// openImports are the relative imports of files, paths from root, that point at nothing in a folder of listed or the
// compiler's, each with its file. The files that could win an import lie beside what it points at or beneath it, so
// `../x`, a listed folder itself, could be won by a new `x.a` beside the folder, which no product names.
func openImports(root string, listed []string, files []string) ([]string, error) {
	folders := slices.Concat(compiler_inputs.Lowering(), listed)
	graph := apple_imports.OnDisk(root)
	var open []string
	for _, file := range files {
		specifiers, specifiersError := graph.Specifiers(file)
		if specifiersError != nil {
			return nil, specifiersError
		}
		for _, specifier := range specifiers {
			isRelative := strings.HasPrefix(specifier+"/", "./") || strings.HasPrefix(specifier+"/", "../")
			if isRelative && !liesInAFolder(folders, path.Join(path.Dir(file), specifier)) {
				open = append(open, file+" imports "+specifier)
			}
		}
	}
	return open, nil
}

// A program in a listed folder may load what lies in one or in the compiler, and not another program of the list. One
// listed by its own path may load nothing but itself. Mutants: another program's own entry names it; a program listed
// by its own path loads from the folders too.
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
	for program, want := range map[string][]string{
		"testdata/watch/first.a": {"testdata/alone.a", "testdata/other.a", "testdata/deep/x.a"},
		"testdata/alone.a":       files[1:],
	} {
		if got := unnamedFiles(listed, program, files); !slices.Equal(got, want) {
			test.Errorf("the files %s's product doesn't name are %q, want %q", program, got, want)
		}
	}
}

// An import that points at a listed folder itself, or at a program listed by its own path, is open: a new file beside
// it could win. Mutant: a folder lies in itself.
func TestAnImportThatANewFileCouldWinIsOpen(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for file, text := range map[string]string{
		"testdata/watch/first.a": `import './second.a'; import '../watch/x.a'; import 'node:fs'; import '../watch';`,
		"testdata/watch/third.a": `export * from '.'; type Told = import('../other').Told; void import('./deep');`,
		"testdata/alone.a":       `import './alone.a';`,
	} {
		name := filepath.Join(root, filepath.FromSlash(file))
		if makeError := os.MkdirAll(filepath.Dir(name), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(name, []byte(text), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	files := []string{"testdata/watch/first.a", "testdata/watch/third.a", "testdata/alone.a"}
	got, openImportsError := openImports(root, []string{"testdata/watch", "testdata/alone.a"}, files)
	if openImportsError != nil {
		test.Fatal(openImportsError)
	}
	want := []string{
		"testdata/watch/first.a imports ../watch",
		"testdata/watch/third.a imports .",
		"testdata/watch/third.a imports ../other",
		"testdata/alone.a imports ./alone.a",
	}
	if !slices.Equal(got, want) {
		test.Errorf("the open imports are %q, want %q", got, want)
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
