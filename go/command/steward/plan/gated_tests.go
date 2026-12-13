package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// gatedTestsPath is the short reviewed list of Python tests a gate script reads that a change really does edit, each
// excused from the gate logic check (checkGateLogic) for one change's tree and nothing else.
const gatedTestsPath = "go/command/steward/policy/gated-tests.json"

// gatedShaPattern is a commit's or a blob's full name.
var gatedShaPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// gatedTest is one reviewed pair: the commit of the change it excuses, the test and its blob there, each user and its
// blob, who reviewed it and why it is excused. Every field is required.
type gatedTest struct {
	Head     string      `json:"head"`
	Test     string      `json:"test"`
	TestBlob string      `json:"testBlob"`
	Users    []gatedUser `json:"users"`
	GatedBy  string      `json:"gatedBy"`
	Why      string      `json:"why"`
}

// gatedUser is a file that names the gated test, and its blob at the change's candidate.
type gatedUser struct {
	Path string `json:"path"`
	Blob string `json:"blob"`
}

// gatedTestsIn is the reviewed list the gated-tests.json a tree's entries hold, none when they hold none. A list that
// isn't a file, or doesn't parse, is an error, since a list that doesn't say exactly what it excuses excuses nothing
// and the gate then has no list to judge by.
func gatedTestsIn(git renames.Git, entries []treeEntry) ([]gatedTest, error) {
	index := policyEntry(entries, gatedTestsPath)
	if index < 0 {
		return nil, nil
	}
	if !slices.Contains(regularFileModes, entries[index].mode) {
		return nil, fmt.Errorf(
			"the base records %s with the mode %s, not as a file, so the gate has no reviewed list to judge by; fix "+
				"it at the base",
			gatedTestsPath,
			entries[index].mode,
		)
	}
	contents, readError := gate.ReadBlobs(git, []string{entries[index].object})
	if readError != nil {
		return nil, readError
	}
	content, isRead := contents[entries[index].object]
	if !isRead {
		return nil, errors.New("git cat-file gave no contents for the base's " + gatedTestsPath)
	}
	gated, parseError := parseGatedTests(content)
	if parseError != nil {
		return nil, fmt.Errorf(
			"the base's %s doesn't parse, so the gate has no reviewed list to judge by: %w; fix it at the base, "+
				"since a change can't fix the list it is judged by",
			gatedTestsPath,
			parseError,
		)
	}
	return gated, nil
}

// parseGatedTests reads a reviewed list strictly, as the Queue door's gated.json was read: an unknown field, a
// trailing value, a commit or blob that isn't 40 lowercase hex digits, no users, a user named twice, an empty reviewer
// or reason, or two entries for one commit and test are each an error.
func parseGatedTests(content []byte) ([]gatedTest, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var entries []gatedTest
	if decodeError := decoder.Decode(&entries); decodeError != nil {
		return nil, decodeError
	}
	if entries == nil {
		return nil, errors.New("it isn't a JSON list")
	}
	if _, trailingError := decoder.Token(); !errors.Is(trailingError, io.EOF) {
		return nil, errors.New("it holds more than one JSON value")
	}
	seen := map[string]bool{}
	for index, entry := range entries {
		where := fmt.Sprintf("its entry %d", index+1)
		switch {
		case !gatedShaPattern.MatchString(entry.Head) || !gatedShaPattern.MatchString(entry.TestBlob):
			return nil, errors.New(where + ": head and testBlob are 40 lowercase hex digits")
		case entry.Test == "" || len(entry.Users) == 0:
			return nil, errors.New(where + ": a test and at least one user")
		case strings.TrimSpace(entry.GatedBy) == "" || strings.TrimSpace(entry.Why) == "":
			return nil, errors.New(where + ": who gated it and why")
		case seen[entry.Head+" "+entry.Test]:
			return nil, fmt.Errorf("%s: %s at %s is named twice", where, entry.Test, entry.Head)
		}
		seen[entry.Head+" "+entry.Test] = true
		var paths []string
		for _, user := range entry.Users {
			if user.Path == "" || !gatedShaPattern.MatchString(user.Blob) || slices.Contains(paths, user.Path) {
				return nil, errors.New(where + ": each user is a path once with a 40-hex blob")
			}
			paths = append(paths, user.Path)
		}
	}
	return entries, nil
}

// isGated says the named pair, test and its users at the candidate, is a reviewed entry exactly: its head a commit
// the change brings, the test and its blob, and the same users, each with its blob, no more and no fewer. Anything
// short of all of it is gate logic. brought is each commit the change brings, and blobs each path's blob at the
// candidate.
//
// The Queue door bound an entry to the submitted change's head. On GitHub's merge queue the candidate is a merge the
// queue makes, whose name no reviewer can know ahead, so an entry binds a commit of the pull request instead: it
// excuses the change that brings that commit, and once the commit has landed no later change brings it.
func isGated(
	entries []gatedTest,
	brought map[string]bool,
	blobs map[string]string,
	test string,
	users []string,
) bool {
	for _, entry := range entries {
		if !brought[entry.Head] || entry.Test != test || len(entry.Users) != len(users) ||
			blobs[test] != entry.TestBlob {
			continue
		}
		if !slices.ContainsFunc(entry.Users, func(user gatedUser) bool {
			return !slices.Contains(users, user.Path) || blobs[user.Path] != user.Blob
		}) {
			return true
		}
	}
	return false
}
