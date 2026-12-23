// Package whole_run_paths reads steward/Verify.jsonc's wholeRunPaths, what decides which tests a merge may skip
// (#qm55c1n). A merge that changes any of it runs every test, since the steward doing the skipping would be the changed
// one, and Loom reads the list from landed main (#ctemke5). Every test's key holds each entry by its git object
// (#99zg2q7), so a pass made by another steward is never found. A person writes the list, and this package's test keeps
// it whole: each package go links into steward, the sandbox script the tests run under and what that names, and the
// files that say which modules go builds with.
//
// A file every key holds from both the base and the change needs no place on the list, since an edit to it moves the
// keys it bears on by itself: go/command/steward/policy's executors.txt, compiler-dependencies.json and
// product-order.json (whole_suite's policyOf). They are on it all the same, under go/command/steward/: an entry is one
// file or a whole folder, so it can't leave some of a folder out, and running every test for them is only slower.
package whole_run_paths

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// ListPath is the file that holds the list, from the repository's root.
const ListPath = "steward/Verify.jsonc"

// lastComma is a comma after an array's or an object's last member, which cohere writes and json can't read.
var lastComma = regexp.MustCompile(`,(\s*[\]}])`)

// Listed are the entries of content's wholeRunPaths, content being ListPath's. The file is laid out as cohere writes
// it: a comma may follow the last member, and a comment has its line to itself. Anything else json can't read is an
// error, and so is a list that names nothing, since a run would then hold itself to no steward at all.
func Listed(content []byte) ([]string, error) {
	var lines []string
	for line := range strings.SplitSeq(string(content), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			lines = append(lines, line)
		}
	}
	plain := lastComma.ReplaceAllString(strings.Join(lines, "\n"), "$1")
	var list struct {
		WholeRunPaths []string `json:"wholeRunPaths"`
	}
	if decodeError := json.Unmarshal([]byte(plain), &list); decodeError != nil {
		return nil, fmt.Errorf("%s: %w", ListPath, decodeError)
	}
	if len(list.WholeRunPaths) == 0 {
		return nil, errors.New(ListPath + " names no path in wholeRunPaths")
	}
	return list.WholeRunPaths, nil
}

// Objects are entries at commit, each to its mode, its type and its git object, `040000 tree <id>` for a folder, whose
// object moves with any byte, name or mode below it, and a submodule's the commit it is pinned at. An entry that ends
// in a slash is a folder, and any other is a file or a submodule, as Loom reads them. One that names nothing there, or
// something of the other kind, is an error: left out, an edit to what it meant would move no key.
func Objects(git renames.Git, commit string, entries []string) (map[string]string, error) {
	objects := map[string]string{}
	for _, entry := range entries {
		place := strings.TrimSuffix(entry, "/")
		output, listError := git(nil, "ls-tree", "-z", "--full-tree", commit, "--", place)
		if listError != nil {
			return nil, fmt.Errorf("%s's %q can't be read at %s: %w", ListPath, entry, commit, listError)
		}
		// `<mode> <type> <object>\t<path>`
		held, named, found := strings.Cut(strings.TrimSuffix(string(output), "\x00"), "\t")
		words := strings.Fields(held)
		if !found || named != place || len(words) != 3 || (words[1] == "tree") != strings.HasSuffix(entry, "/") {
			return nil, fmt.Errorf("%s's entry %q names nothing at %s: a folder ends in a slash, and a file or a "+
				"submodule doesn't (git says %q)", ListPath, entry, commit, output)
		}
		objects[entry] = held
	}
	return objects, nil
}
