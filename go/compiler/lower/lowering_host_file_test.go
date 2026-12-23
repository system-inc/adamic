package lower

import (
	"errors"
	"testing"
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
