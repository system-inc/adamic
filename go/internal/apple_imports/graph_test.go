package apple_imports

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A program's files are itself and what its relative imports lead to, through a folder above it, an export, a cycle and
// a file two others import, and nothing a comment, a string or a package's name spells. Mutants: the walk stopped at
// the program's own imports, and deep.a is missing; an export's specifier unread, and shared.a's reader is missing.
func TestAProgramsFilesAreWhatItsImportsLeadTo(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for name, source := range map[string]string{
		"programs/main.a": "import { a } from './near.a';\nexport { b } from '../host/far.a';\nimport 'node:fs';\n" +
			"// import './comment.a'\nconst text = \"import './text.a'\";\n",
		"programs/near.a":    "import { a as main } from './main.a';\nimport { shared } from './shared.a';\nexport const a = 1;\n",
		"host/far.a":         "import { shared } from '../programs/shared.a';\nimport './deep.a';\nexport const b = 2;\n",
		"host/deep.a":        "export const deep = 3;\n",
		"programs/shared.a":  "export const shared = 4;\n",
		"programs/comment.a": "",
		"programs/text.a":    "",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if createDirectoryError := os.MkdirAll(filepath.Dir(file), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(file, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	files, programFilesError := ProgramFiles(root, filepath.Join(root, "programs", "main.a"))
	if programFilesError != nil {
		test.Fatal(programFilesError)
	}
	want := []string{"host/deep.a", "host/far.a", "programs/main.a", "programs/near.a", "programs/shared.a"}
	if !slices.Equal(files, want) {
		test.Errorf("the program's files are %q, want %q", files, want)
	}
	if files, missingError := ProgramFiles(root, filepath.Join(root, "programs", "gone.a")); missingError == nil {
		test.Errorf("a program that isn't there has files %q, want an error", files)
	}
}

// A product that declares a program's files is keyed anew when a file is added that an import now loads in place of
// another: near.d.a.ts, then near.a.ts, over near.a. The files are read from the tree each time a key is made, so no
// recipe names the files that could come. Mutant: near.a looked for first, and the added file keeps the key.
func TestAFileThatWinsAnImportLaterMovesTheKey(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	write := func(name, source string) {
		test.Helper()
		if writeError := os.WriteFile(filepath.Join(root, name), []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	key := func() string {
		test.Helper()
		files, programFilesError := ProgramFiles(root, filepath.Join(root, "main.a"))
		if programFilesError != nil {
			test.Fatal(programFilesError)
		}
		held, keyError := build_cache.Key(root, build_cache.Inputs{Name: "stand-in", Files: files})
		if keyError != nil {
			test.Fatal(keyError)
		}
		return held
	}
	write("main.a", "import { near } from './near.a';\n")
	write("near.a", "export const near = 1;\n")
	before := key()
	for _, added := range []string{"near.a.ts", "near.d.a.ts"} {
		write(added, "export const near = 1;\n")
		after := key()
		if after == before {
			test.Errorf("%s added, which the import now loads, kept the key", added)
		}
		before = after
	}
}
