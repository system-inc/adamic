// Package listed_program checks a program against the files its product names. A product's key names the files it's
// built from, and the build floor reads that list from the recipe's source, so a recipe asked for one of several
// programs names them all: a path made of a fixture's name is one the floor can't read, and the package would run in
// every merge. An edit to one program then builds the products of the others again too.
package listed_program

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/apple_imports"
)

// Checked is the absolute path of program, for a recipe whose product names listed beside the compiler's own files.
// Program and listed, files and folders, are paths from the repository's root, root. It fails the test when an edit
// could change the program and leave the product's key still: listed doesn't hold the program, or the program loads a
// file the product doesn't name, or a new file could win one of its imports from outside the folders the product
// names. A program that doesn't load fails it too. An import of either kind can only come with an edit to a file the
// product does name, so its recipe runs then.
func Checked(test *testing.T, root string, listed []string, program string) string {
	test.Helper()
	absoluteRoot, absolutePathError := filepath.Abs(root)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if checkError := check(absoluteRoot, listed, program); checkError != nil {
		test.Fatal(checkError)
	}
	return filepath.Join(absoluteRoot, filepath.FromSlash(program))
}

// check says why Checked refuses program, root an absolute path.
func check(root string, listed []string, program string) error {
	if !listsProgram(listed, program) {
		return fmt.Errorf("no file or folder its product names holds %s, so add it to the recipe's list", program)
	}
	files, loadError := filesLoaded(root, program)
	if loadError != nil {
		return loadError
	}
	if unnamed := unnamedFiles(listed, program, files); len(unnamed) > 0 {
		return fmt.Errorf("%s loads %q, which its product doesn't name: list their folder", program, unnamed)
	}
	open, openImportsError := openImports(root, listed, files)
	if openImportsError != nil {
		return openImportsError
	}
	if len(open) > 0 {
		return fmt.Errorf("a new file its product doesn't name could win an import of %s: %q", program, open)
	}
	return nil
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

// filesLoaded are the files of the tree at root that program loads, itself and every module it imports, one it only
// takes types from among them, by their paths from root.
func filesLoaded(root, program string) ([]string, error) {
	loaded, loadError := load.Load([]string{filepath.Join(root, filepath.FromSlash(program))})
	if loadError != nil {
		return nil, fmt.Errorf("%s doesn't load: %w", program, loadError)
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
	return files, nil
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
