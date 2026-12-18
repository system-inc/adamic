package module_graph

import (
	"slices"
	"testing"
)

// A replacement naming an absolute directory is that directory, never a path inside the tree that spells the same: the
// graph then refuses it as outside the tree, and a tree whose go.mod points at /srv/dependency is never read as
// holding srv/dependency. A relative one joins its place. Mutant: ReplacedDirectories joins an absolute replacement to
// its place as it joins a relative one.
func TestAnAbsoluteReplacementStaysAbsolute(test *testing.T) {
	test.Parallel()
	files := map[string]string{
		"go.mod": "module example.com/main\n\ngo 1.27\n\nreplace (\n\texample.com/absolute => /srv/absolute\n" +
			"\texample.com/relative => ../relative\n)\n",
	}
	read := func(name string) ([]byte, bool, error) {
		content, there := files[name]
		return []byte(content), there, nil
	}
	found, foundError := ReplacedDirectories(read, ".")
	if foundError != nil {
		test.Fatal(foundError)
	}
	want := []string{"/srv/absolute", "../relative"}
	if !slices.Equal(found, want) {
		test.Fatalf("the replaced directories are %q, want %q", found, want)
	}
}
