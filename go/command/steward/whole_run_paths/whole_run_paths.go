// Package whole_run_paths reads steward/Verify.jsonc's wholeRunPaths, what decides which tests a merge may skip
// (#qm55c1n). A merge that changes any of it runs every test, since the steward doing the skipping would be the changed
// one, and Loom reads the list from landed main (#ctemke5). Every test's key holds what the list names by its git
// objects (#99zg2q7), so a pass made by another steward is never found. A person writes the list, and this package's
// test keeps it whole: each package go links into steward, the sandbox script the tests run under and what that names,
// and the files that say which modules go builds with.
//
// A listed folder also holds files that judge nothing: its tests, their data, notes. neverJudge names those, and
// neither Loom's list nor any key holds them, so a merge that only adds a test may reuse passes (#wnrmmj6). Each stays
// in the key of every package that reads it. executors.txt is one of them, since a key holds its own package's lines of
// it from both the base and the change (whole_suite's policyOf). This package's test also holds that what judges a pass
// compiles, embeds and names none of them, but for what a person has read and said why.
package whole_run_paths

import (
	"errors"
	"fmt"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// ListPath is the file that holds the list, from the repository's root. It counts as listed itself, whatever it says,
// so a change to the list runs every test and moves every key.
const ListPath = "steward/Verify.jsonc"

// linkMode is the mode git gives a symbolic link.
const linkMode = "120000"

// Objects are the files and submodules list holds at commit (Holds), each to its mode, its type and its git object, so
// a byte, a name or a mode of any of them moves one, and nothing below a listed folder that judges nothing does. An
// entry that ends in a slash is a folder, and any other is a file or a submodule. One that names nothing there, or
// something of the other kind, is an error, and so is a folder neverJudge leaves nothing of: an edit to what it meant
// would move no key. A symbolic link anywhere below a listed folder is an error too, since one that leads to a file
// neverJudge leaves out would have go compile what no key holds.
func Objects(git renames.Git, commit string, list List) (map[string]string, error) {
	arguments := []string{"ls-tree", "-r", "-z", "--full-tree", commit, "--", ListPath}
	for _, entry := range list.Paths {
		arguments = append(arguments, strings.TrimSuffix(entry, "/"))
	}
	output, listError := git(nil, arguments...)
	if listError != nil {
		return nil, fmt.Errorf("what %s lists can't be read at %s: %w", ListPath, commit, listError)
	}
	objects := map[string]string{}
	for row := range strings.SplitSeq(strings.TrimSuffix(string(output), "\x00"), "\x00") {
		// `<mode> <type> <object>\t<path>`
		held, place, found := strings.Cut(row, "\t")
		if !found || len(strings.Fields(held)) != 3 {
			return nil, fmt.Errorf("git lists %q at %s, which names no object", row, commit)
		}
		if strings.HasPrefix(held, linkMode+" ") {
			return nil, fmt.Errorf("%s lists %q, a link at %s: its object says where it leads and not what is there, "+
				"so an edit to that would move no key", ListPath, place, commit)
		}
		if list.Holds(place) {
			objects[place] = held
		}
	}
	if objects[ListPath] == "" {
		return nil, errors.New(ListPath + " isn't held at " + commit)
	}
	for _, entry := range list.Paths {
		_, named := objects[entry]
		for place := range objects {
			named = named || strings.HasSuffix(entry, "/") && strings.HasPrefix(place, entry)
		}
		if !named {
			return nil, fmt.Errorf("%s's entry %q names nothing that judges at %s: a folder ends in a slash, and a "+
				"file or a submodule doesn't", ListPath, entry, commit)
		}
	}
	return objects, nil
}
