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
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// ListPath is the file that holds the list, from the repository's root. It counts as listed itself, whatever it says,
// so a change to the list runs every test and moves every key.
const ListPath = "steward/Verify.jsonc"

// List is what decides which tests a merge may skip: Paths, wholeRunPaths' entries, each a folder and all below it when
// it ends in a slash and that one file or submodule when it doesn't, and what is never of it under those folders.
type List struct {
	Paths      []string
	NeverJudge NeverJudge
}

// NeverJudge names the files under a listed folder that judge nothing, in three kinds: Files by their whole paths from
// the root, Endings by how a file's own name ends, and Folders by the name of any folder a file lies in, as one whole
// part of its path.
type NeverJudge struct {
	Files   []string
	Endings []string
	Folders []string
}

// Names says place, a file's path from the root, is one of never's.
func (never NeverJudge) Names(place string) bool {
	folder, name := path.Split(place)
	return slices.Contains(never.Files, place) ||
		slices.ContainsFunc(never.Endings, func(ending string) bool { return strings.HasSuffix(name, ending) }) ||
		slices.ContainsFunc(strings.Split(folder, "/"), func(part string) bool {
			return part != "" && slices.Contains(never.Folders, part)
		})
}

// Holds says a change to place, a file or a submodule from the root, runs every test, as Loom reads the list: ListPath
// itself, a path an entry names alone, whatever neverJudge says, and a file below a listed folder that neverJudge
// doesn't name.
func (list List) Holds(place string) bool {
	if place == ListPath || slices.Contains(list.Paths, place) {
		return true
	}
	return !list.NeverJudge.Names(place) && slices.ContainsFunc(list.Paths, func(entry string) bool {
		return strings.HasSuffix(entry, "/") && strings.HasPrefix(place, entry)
	})
}

// Objects are the files and submodules list holds at commit (Holds), each to its mode, its type and its git object, so
// a byte, a name or a mode of any of them moves one, and nothing below a listed folder that judges nothing does. An
// entry that ends in a slash is a folder, and any other is a file or a submodule. One that names nothing there, or
// something of the other kind, is an error, and so is a folder neverJudge leaves nothing of: an edit to what it meant
// would move no key.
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
