package whole_run_paths

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// sharedCases are testdata/never-judge.json, the table loom's contract/never-judge.json holds byte for byte: a list,
// the paths it covers with the entry that does and those it doesn't with none, and what neverJudge may not say, each
// beside the table's wholeRunPaths but where a row has its own.
type sharedCases struct {
	WholeRunPaths json.RawMessage `json:"wholeRunPaths"`
	NeverJudge    json.RawMessage `json:"neverJudge"`
	Paths         []struct {
		Name  string  `json:"name"`
		Path  string  `json:"path"`
		Entry *string `json:"entry"`
	} `json:"paths"`
	Refused []struct {
		Name          string          `json:"name"`
		WholeRunPaths json.RawMessage `json:"wholeRunPaths"`
		NeverJudge    json.RawMessage `json:"neverJudge"`
	} `json:"refused"`
}

// listText is ListPath's text with the two members as they are written.
func listText(paths json.RawMessage, never json.RawMessage) []byte {
	return fmt.Appendf(nil, "{ \"wholeRunPaths\": %s, \"neverJudge\": %s }\n", paths, never)
}

// A changed file runs every test by the rules Loom reads the list by, held by the one table both read, and a text off
// the form is no list, those a table of JSON can't hold among them. A change renames a file under both its names, and
// each is a path of its own to both readers. Mutants: a path an entry names alone left out by neverJudge; a folder's
// name matched by how it opens; an ending with nothing in it taken; a member said twice read by its last; a listed
// folder neverJudge leaves nothing of taken.
func TestTheListIsReadAsLoomReadsIt(test *testing.T) {
	test.Parallel()
	content, readError := os.ReadFile(filepath.Join("testdata", "never-judge.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var cases sharedCases
	if decodeError := json.Unmarshal(content, &cases); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(cases.Paths) == 0 || len(cases.Refused) == 0 {
		test.Fatal("the shared table holds no path or nothing refused, so nothing is judged")
	}
	list, listError := Listed(listText(cases.WholeRunPaths, cases.NeverJudge))
	if listError != nil {
		test.Fatal(listError)
	}
	for _, row := range cases.Paths {
		if holds := list.Holds(row.Path); holds != (row.Entry != nil) {
			test.Errorf("%s, %s, is held: %t, want %t", row.Name, row.Path, holds, row.Entry != nil)
		}
	}
	for _, row := range cases.Refused {
		paths := row.WholeRunPaths
		if paths == nil {
			paths = cases.WholeRunPaths
		}
		if read, refusal := Listed(listText(paths, row.NeverJudge)); refusal == nil {
			test.Errorf("%s is read as the list %+v, want none", row.Name, read)
		}
	}
	for name, text := range map[string]string{
		"a kind said twice":        `{ "wholeRunPaths": ["a/"], "neverJudge": { "files": [], "files": ["a/b.go"] } }`,
		"neverJudge said twice":    `{ "wholeRunPaths": ["a/"], "neverJudge": {}, "neverJudge": { "files": ["b"] } }`,
		"wholeRunPaths said twice": `{ "wholeRunPaths": ["a/"], "wholeRunPaths": ["b/"] }`,
		"no wholeRunPaths":         `{ "neverJudge": {} }`,
		"an empty wholeRunPaths":   `{ "wholeRunPaths": [] }`,
		"a kind in another case":   `{ "wholeRunPaths": ["a/"], "neverJudge": { "Files": ["a/b.go"] } }`,
		"a kind that is null":      `{ "wholeRunPaths": ["a/"], "neverJudge": { "files": null } }`,
		"more after the object":    `{ "wholeRunPaths": ["a/"] } }`,
		"a list and no object":     `["a/"]`,
	} {
		if read, refusal := Listed([]byte(text)); refusal == nil {
			test.Errorf("%s is read as the list %+v, want none:\n%s", name, read, text)
		}
	}
}
