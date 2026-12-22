package apple_imports

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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
