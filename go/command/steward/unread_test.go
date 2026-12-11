package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/catalog"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/workers"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// decodedUnread is the set unread printed, decoded as Loom's planner decodes it (planner/phases.go, phaseUnreadOf):
// one object, its unread field and no other, and nothing after it.
func decodedUnread(test *testing.T, printed string) []string {
	test.Helper()
	var listed struct {
		Unread []string `json:"unread"`
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(printed)))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&listed); decodeError != nil || decoder.More() || listed.Unread == nil {
		test.Fatalf("unread printed %q, which Loom's planner reads as no {\"unread\": [...]} object: %v", printed,
			decodeError)
	}
	return listed.Unread
}

// While a verify step is keyed on the whole tree, as every step that declares no inputs is, every file is read, and
// unread prints run.py's empty set byte for byte, without listing a package. An argument is refused with nothing
// printed.
func TestUnreadCommandPrintsNoneWhileAStepReadsTheWholeTree(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":           "module example.invalid/standin\n\ngo 1.27\n",
		"docs/guide.md":    "no step names it\n",
		"library/shape.go": "package shape\n",
	})
	tools := realProjectCommandTools
	tools.listPackages = func(string, []string) ([]string, []string, error) {
		test.Error("unread listed packages, though a step reads the whole tree")
		return nil, nil, nil
	}
	ran := runCommand(repository.Root, map[string]string{}, tools, unreadCommand)
	if !ran.isProjectCommand || ran.exitCode != 0 {
		test.Fatalf("unread: project command %t, exit %d, want true and 0\n%s", ran.isProjectCommand, ran.exitCode,
			ran.standardError)
	}
	if ran.standardOutput != "{\"unread\": []}\n" {
		test.Errorf("unread printed %q, want run.py's {\"unread\": []} and a newline", ran.standardOutput)
	}
	if unread := decodedUnread(test, ran.standardOutput); len(unread) != 0 {
		test.Errorf("Loom's planner reads %v unread, want none", unread)
	}
	ran = runCommand(repository.Root, map[string]string{}, tools, unreadCommand, "--tree", ".")
	if ran.exitCode != 2 || ran.standardOutput != "" {
		test.Errorf("unread with an argument exited %d and printed %q, want 2 and nothing", ran.exitCode,
			ran.standardOutput)
	}
}

// Once no step reads the whole tree, a tracked plain file is unread only when no step reads it: not a path a step
// names, nor in the directory of a package a step declares, nor a file one embeds, nor a module file, nor a file
// whose change alone gives a conditional step work (the catalog's checker for anything under
// go/command/steward/catalog/bugs, Workers for a path its executor rule names and for executors.txt itself). A file
// that isn't plain, executable or a link, is never unread. Mutants: a step's declared path left unread (scripts/run.sh
// is listed); the package's directory ignored (library/shape.go is listed); the conditional steps never asked
// (go/command/steward/catalog/bugs/notes.md is listed).
func TestUnreadListsOnlyTheFilesNoStepReads(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":                    "module example.invalid/standin\n\ngo 1.27\n",
		"go.sum":                    "",
		"README.md":                 "no step names it\n",
		"docs/guide.md":             "no step names it\n",
		"scripts/run.sh":            "echo run\n",
		"library/shape.go":          "package shape\n",
		"library/notes.md":          "in the package's directory\n",
		"library/embedded/data.txt": "embedded by the package\n",
		"library/testdata/case.txt": "below the package's directory, and no file it embeds\n",
		"go/command/steward/catalog/bugs/check.sh": "echo check\n",
		"go/command/steward/catalog/bugs/notes.md": "the catalog's checker runs for it\n",
		reads_lines.ExecutorsPath:                  "workers         go/tests/workers/*\n",
		"go/tests/workers/compute/verify.mjs":      "console.log('verify')\n",
		"tools/executable.sh":                      "echo executable\n",
	})
	if chmodError := os.Chmod(filepath.Join(repository.Root, "tools", "executable.sh"), 0o755); chmodError != nil {
		test.Fatal(chmodError)
	}
	if linkError := os.Symlink("README.md", filepath.Join(repository.Root, "link.md")); linkError != nil {
		test.Fatal(linkError)
	}
	repository.Commit(nil)
	units := map[string]stepUnit{
		"Scripts":               {inputs: gate.Inputs{Packages: []string{}, Paths: []string{"scripts/*"}}},
		"Packages":              {inputs: gate.Inputs{Packages: []string{"./...", "./library"}, Paths: []string{}}},
		catalog.CheckScriptName: stepUnits[catalog.CheckScriptName],
		workers.WorkersName: {
			inputs: gate.Inputs{Packages: []string{}, Paths: []string{}},
			asked:  workers.WorkersAsked,
		},
	}
	var listedPatterns [][]string
	listPackages := func(root string, patterns []string) ([]string, []string, error) {
		if root != repository.Root {
			test.Errorf("packages listed in %s, want %s", root, repository.Root)
		}
		listedPatterns = append(listedPatterns, patterns)
		return []string{"library"}, []string{"library/embedded/data.txt"}, nil
	}
	unread, unreadError := unreadFiles(
		repository.Root,
		[]string{"Scripts", "Packages", catalog.CheckScriptName, workers.WorkersName},
		units,
		listPackages,
	)
	if unreadError != nil {
		test.Fatal(unreadError)
	}
	if want := []string{"README.md", "docs/guide.md", "library/testdata/case.txt"}; !slices.Equal(unread, want) {
		test.Errorf("unread\n%v\nwant\n%v", unread, want)
	}
	if len(listedPatterns) != 1 || !slices.Equal(listedPatterns[0], []string{"./...", "./library"}) {
		test.Errorf("packages listed for %v, want once for ./... and ./library", listedPatterns)
	}
	var printed bytes.Buffer
	if writeError := writeUnread(&printed, unread); writeError != nil {
		test.Fatal(writeError)
	}
	if want := "{\"unread\": [\"README.md\", \"docs/guide.md\", \"library/testdata/case.txt\"]}\n"; printed.String() !=
		want {
		test.Errorf("unread wrote %q, want run.py's json.dumps %q", printed.String(), want)
	}
	if decoded := decodedUnread(test, printed.String()); !slices.Equal(decoded, unread) {
		test.Errorf("Loom's planner reads %v, want %v", decoded, unread)
	}
}

// go list's JSON is read as each package's directory inside the checkout and the files it and its tests embed, by
// path from the root, and a package outside the checkout (the standard library's) is no file of the tree. Mutant: a
// test's embeds left out (library/golden.txt is missing).
func TestUnreadReadsGoListsDirectoriesAndEmbeds(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for _, directory := range []string{"library", "command/tool"} {
		if makeError := os.MkdirAll(filepath.Join(root, filepath.FromSlash(directory)), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
	}
	outside := test.TempDir()
	listing := map[string]any{"Dir": filepath.Join(root, "library"), "EmbedFiles": []string{"shape.json"},
		"TestEmbedFiles": []string{"golden.txt"}}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	for _, listed := range []map[string]any{
		listing,
		{"Dir": filepath.Join(root, "command", "tool"), "XTestEmbedFiles": []string{"testdata/case.txt"}},
		{"Dir": outside, "EmbedFiles": []string{"zoneinfo.zip"}},
	} {
		if encodeError := encoder.Encode(listed); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	directories, embedded, readError := readPackageListing(root, encoded.Bytes())
	if readError != nil {
		test.Fatal(readError)
	}
	if want := []string{"library", "command/tool"}; !slices.Equal(directories, want) {
		test.Errorf("directories %v, want %v", directories, want)
	}
	if want := []string{
		"library/shape.json",
		"library/golden.txt",
		"command/tool/testdata/case.txt",
	}; !slices.Equal(embedded, want) {
		test.Errorf("embedded %v, want %v", embedded, want)
	}
}
