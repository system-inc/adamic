package whole_run_paths

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// listCases are testdata/list-cases.json, which says what it is in its own first member.
type listCases struct {
	About   string `json:"about"`
	List    string `json:"list"`
	Changes []struct {
		Paths          []string `json:"paths"`
		RunsEverything bool     `json:"runsEverything"`
		Why            string   `json:"why"`
	} `json:"changes"`
	Refused []struct {
		Text string `json:"text"`
		Why  string `json:"why"`
	} `json:"refused"`
}

// A changed file runs every test by either of its names, and by the rules Loom reads the list by, which holds the same
// cases byte for byte; and a text off the form is no list. Mutants: a path an entry names alone left out by neverJudge;
// a folder's name matched by how it opens; an ending with nothing in it taken; a member said twice read by its last.
func TestTheListIsReadAsLoomReadsIt(test *testing.T) {
	test.Parallel()
	content, readError := os.ReadFile(filepath.Join("testdata", "list-cases.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var cases listCases
	if decodeError := json.Unmarshal(content, &cases); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(cases.Changes) == 0 || len(cases.Refused) == 0 {
		test.Fatal("testdata/list-cases.json holds no change or no refused text, so nothing is judged")
	}
	list, listError := Listed([]byte(cases.List))
	if listError != nil {
		test.Fatal(listError)
	}
	for _, change := range cases.Changes {
		if runs := slices.ContainsFunc(change.Paths, list.Holds); runs != change.RunsEverything {
			test.Errorf("%s, %q, runs every test: %t, want %t", change.Why, change.Paths, runs, change.RunsEverything)
		}
	}
	for _, refused := range cases.Refused {
		if read, refusal := Listed([]byte(refused.Text)); refusal == nil {
			test.Errorf("%s is read as the list %+v, want none:\n%s", refused.Why, read, refused.Text)
		}
	}
}
