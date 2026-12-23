package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// File has no value of its own yet: every use but a direct call of a member is NotYet.
func TestFileIsNeverAValue(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, use string }{
		{"a value", "const disk = File;\n"},
		{"passed", "function use(file: typeof File): void {}\nuse(File);\n"},
		{"destructured", "const { readText } = File;\n"},
		{"a member uncalled", "const read = File.readText;\n"},
		{"indexed", "File['readText']('a');\n"},
		{"an optional member", "File?.readText('a');\n"},
		{"an optional call", "File.readText?.('a');\n"},
		{"bound", "const read = File.readText.bind(File);\n"},
		{"called through call", "File.readText.call(File, 'a');\n"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := "import { File } from 'adamic:file-system/File';\n" + probe.use
			_, loweredError := lowerSourceAs(test, source, ".a")
			var notYet *NotYet
			if !errors.As(loweredError, &notYet) || notYet.What != "File used as a value" {
				test.Errorf("want NotYet File used as a value, got %v", loweredError)
			}
		})
	}
}

// The value rule asks only a program that names File's module, so it has to find that name however it's
// spelled and in whichever file writes it. Mutants: the module looked for in a file's text, so the escaped
// spelling is missed, and in the entry file alone, so the barrel is.
func TestFileIsNeverAValueByAnyImport(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, entry, barrel string }{
		{"escaped", "import { File } from 'adamic:file-system/F\\x69le';\nconst disk = File;\n", ""},
		{
			"barrel",
			"import { File } from './barrel.a';\nconst disk = File;\n",
			"export { File } from 'adamic:file-system/File';\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.a", probe.entry)
			if probe.barrel != "" {
				barrel := filepath.Join(filepath.Dir(path), "barrel.a")
				if writeError := os.WriteFile(barrel, []byte(probe.barrel), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			_, loweredError := Lower(context.Background(), loaded)
			var notYet *NotYet
			if !errors.As(loweredError, &notYet) || notYet.What != "File used as a value" {
				test.Errorf("want NotYet File used as a value, got %v", loweredError)
			}
		})
	}
}

// A program that imports File and calls a member lowers, under the import's own name or another.
func TestFileMembersLower(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"import { File } from 'adamic:file-system/File';\nconsole.log(File.readText('a').outcome);\n",
		"import { File as Disk } from 'adamic:file-system/File';\nconsole.log(Disk.readBytes('a').outcome);\n",
		"import { File } from 'adamic:file-system/File';\nconsole.log((File).write('a', 'b').outcome);\n",
	} {
		if _, loweredError := lowerSourceAs(test, source, ".a"); loweredError != nil {
			test.Errorf("%q: %v", source, loweredError)
		}
	}
}
