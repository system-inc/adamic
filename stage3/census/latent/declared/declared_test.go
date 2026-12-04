package declared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A package whose declarations are spread over files, a test file declaring names of its own, and a second method
// of one name on another receiver: each lookup names the one file, and a name declared twice, or only in a test
// file, is refused.
func TestDeclaredFindsTheFileThatDeclares(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	for name, source := range map[string]string{
		"lower.go":       "package lower\nfunc Lower() {}\n",
		"lowering.go":    "package lower\ntype lowering struct{}\ntype (\n\tother int\n)\n",
		"statements.go":  "package lower\nfunc (lowering *lowering) statement() {}\n",
		"walk.go":        "package lower\ntype walk struct{}\nfunc (walk *walk) statement() {}\n",
		"generic.go":     "package lower\ntype box[T any] struct{}\nfunc (b box[T]) open() {}\n",
		"twice.go":       "package lower\nfunc twice() {}\n",
		"twice_again.go": "package lower\nfunc init() { twice() }\nfunc (other) twice() {}\n",
		"lower_test.go": "package lower\nfunc Lower2() {}\n" +
			"type lowering2 struct{}\nfunc (lowering *lowering) statement2() {}\n",
	} {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, row := range []struct {
		name string
		find func() (string, error)
		want string
	}{
		{"Lower", func() (string, error) { return Function(directory, "Lower") }, "lower.go"},
		{"lowering", func() (string, error) { return Type(directory, "lowering") }, "lowering.go"},
		{"a grouped type", func() (string, error) { return Type(directory, "other") }, "lowering.go"},
		{
			"lowering.statement",
			func() (string, error) { return Method(directory, "lowering", "statement") },
			"statements.go",
		},
		{"walk.statement", func() (string, error) { return Method(directory, "walk", "statement") }, "walk.go"},
		{"a generic receiver", func() (string, error) { return Method(directory, "box", "open") }, "generic.go"},
		{
			"a plain function beside a method",
			func() (string, error) { return Function(directory, "twice") },
			"twice.go",
		},
	} {
		path, findError := row.find()
		if findError != nil || filepath.Base(path) != row.want {
			test.Errorf("%s: got %s, %v, want %s", row.name, path, findError, row.want)
		}
	}
	for _, row := range []struct {
		name string
		find func() (string, error)
		want string
	}{
		{"nowhere", func() (string, error) { return Function(directory, "Lower2") }, "0 files declare func Lower2"},
		{
			"a test file's",
			func() (string, error) { return Type(directory, "lowering2") },
			"0 files declare type lowering2",
		},
		{
			"a method nowhere",
			func() (string, error) { return Method(directory, "other", "missing") },
			"0 files declare func (other) missing",
		},
	} {
		if _, findError := row.find(); findError == nil || !strings.Contains(findError.Error(), row.want) {
			test.Errorf("%s: got %v, want an error naming %q", row.name, findError, row.want)
		}
	}
	if writeError := os.WriteFile(
		filepath.Join(directory, "lower_copy.go"),
		[]byte("package lower\nfunc Lower() {}\n"),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if _, findError := Function(directory, "Lower"); findError == nil ||
		!strings.Contains(findError.Error(), "2 files declare func Lower") {
		test.Errorf("a function two files declare: got %v, want it refused", findError)
	}
}
