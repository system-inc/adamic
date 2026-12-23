package listed_program

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tree writes files, texts by their paths, to a folder of the test's own.
func tree(test *testing.T, files map[string]string) string {
	test.Helper()
	root := test.TempDir()
	for file, text := range files {
		name := filepath.Join(root, filepath.FromSlash(file))
		if makeError := os.MkdirAll(filepath.Dir(name), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(name, []byte(text), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return root
}

// A program is refused for each way an edit could change it and leave its product's key still, and for not loading.
// One that imports a file beside it in a listed folder is allowed. Mutants: a file the product doesn't name is let by;
// an import a new file could win is; a program that doesn't load is.
func TestAProgramIsRefusedForWhatItsProductLeavesOut(test *testing.T) {
	test.Parallel()
	root := tree(test, map[string]string{
		"watch/alone.a":   "console.log('alone');\n",
		"watch/beside.a":  "import './index.ts';\n",
		"watch/index.ts":  "export {};\n",
		"watch/outside.a": "import '../other.a';\n",
		"watch/folder.a":  "import '../watch';\n",
		"watch/broken.a":  "const count: number = 'text'; console.log(count);\n",
		"listed.a":        "console.log('listed');\n",
		"into_folder.a":   "import './watch/index.ts';\n",
		"other.a":         "export {};\n",
	})
	listed := []string{"watch", "listed.a", "into_folder.a"}
	for program, want := range map[string]string{
		"watch/alone.a":   "",
		"watch/beside.a":  "",
		"listed.a":        "",
		"other.a":         "holds other.a",
		"watch/outside.a": `loads ["other.a"]`,
		"into_folder.a":   `loads ["watch/index.ts"]`,
		"watch/folder.a":  "watch/folder.a imports ../watch",
		"watch/broken.a":  "watch/broken.a doesn't load",
	} {
		checkError := check(root, listed, program)
		if want == "" && checkError != nil {
			test.Errorf("%s is refused: %v", program, checkError)
		}
		if want != "" && (checkError == nil || !strings.Contains(checkError.Error(), want)) {
			test.Errorf("%s is refused with %v, want %s", program, checkError, want)
		}
	}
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
	root := tree(test, map[string]string{
		"testdata/watch/first.a": `import './second.a'; import '../watch/x.a'; import 'node:fs'; import '../watch';`,
		"testdata/watch/third.a": `export * from '.'; type Told = import('../other').Told; void import('./deep');`,
		"testdata/alone.a":       `import './alone.a';`,
	})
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
// files Load was given are read.
func TestWhatAProgramImportsIsAmongTheFilesItLoads(test *testing.T) {
	test.Parallel()
	root := tree(test, map[string]string{
		"main.a":     "import './sibling.a';\nimport type { Told } from './types.a';\nconsole.log(1 satisfies Told);\n",
		"sibling.a":  "import './deep/far.a';\n",
		"deep/far.a": "export {};\n",
		"types.a":    "export type Told = number;\n",
	})
	files, loadError := filesLoaded(root, "main.a")
	if loadError != nil {
		test.Fatal(loadError)
	}
	slices.Sort(files)
	if want := []string{"deep/far.a", "main.a", "sibling.a", "types.a"}; !slices.Equal(files, want) {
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
