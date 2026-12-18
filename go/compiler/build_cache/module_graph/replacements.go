package module_graph

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// A Reader reads one file for the module graph, by the path its caller handed in, slash-separated: its bytes, and
// whether it is there to be read. A file that isn't there is (nil, false, nil), never an error. Value's reader names
// paths relative to the tree's root and answers false for a file the tree doesn't track, so a checkout's leftovers
// read as absent; it may read a checkout's files, an unpacked source's, or git's index.
type Reader func(name string) (content []byte, there bool, readError error)

// ReplacedDirectories are the directories each place's go.mod and go.work replace modules with, each joined to its
// place, read through read alone, never the module graph, the network or a go command. A place without either file
// names none. A replacement's path joins its place as path.Join joins them, except an absolute one, which stays the
// absolute path it is, so the graph refuses it as outside the tree and never reads the same words inside it.
func ReplacedDirectories(read Reader, places ...string) ([]string, error) {
	var found []string
	for _, place := range places {
		for _, name := range []string{"go.mod", "go.work"} {
			file := path.Join(place, name)
			content, there, readError := read(file)
			if readError != nil {
				return nil, readError
			}
			if !there {
				continue
			}
			// go.work's replace lines are go.mod's grammar, read by the same parser, so finding them runs no go
			// (build_cache's TestGoWorkReplacementsAreGos holds it to go work edit -json).
			replaced, fileReplacementsError := FileReplacements(content)
			if fileReplacementsError != nil {
				return nil, fmt.Errorf("%s: %w", file, fileReplacementsError)
			}
			for _, each := range replaced {
				directory := path.Join(place, each)
				if path.IsAbs(each) {
					directory = path.Clean(each)
				}
				if !slices.Contains(found, directory) {
					found = append(found, directory)
				}
			}
		}
	}
	return found, nil
}

// FileReplacements is a go.mod's or go.work's local replacements as go reads them: each replace directive's new path,
// in file order, for every replacement that names no version (a directory, as go requires of one). It reads the file
// as golang.org/x/mod/modfile lexes it (Go's own cmd/go vendors it): tokens split at spaces, a // comment to the line's
// end outside a string, a string quoted with " (escapes) or ` (raw) on one line, ( ) [ ] { } and , each a token, and
// => a token like any other word; a directive is one line, or a verb's ( block of lines up to its ). Of two directives
// replacing one module (its path and version), the later stands where it is and the earlier goes, as go mod edit's
// clean-up keeps them (modfile's removeDups): lap 4's go.mod replaces shim/parser twice. It runs no go command: a Loom
// runner's stand-in go refuses go mod edit, and every unit keying a GoBuild product asked it (lap 4, 27 packages
// broken at fetch).
func FileReplacements(content []byte) ([]string, error) {
	type replacement struct{ old, directory string }
	var replacements []replacement
	directives, goModDirectivesError := goModDirectives(content)
	if goModDirectivesError != nil {
		return nil, goModDirectivesError
	}
	for _, directive := range directives {
		if directive.verb.text != "replace" || directive.verb.quoted {
			continue
		}
		arrow, arrowError := directive.arrow()
		if arrowError != nil {
			return nil, arrowError
		}
		var old []string
		for _, token := range directive.arguments[:arrow] {
			old = append(old, token.text)
		}
		directory := ""
		if len(directive.arguments) == arrow+2 {
			directory = directive.arguments[arrow+1].text
		}
		replacements = append(replacements, replacement{strings.Join(old, " "), directory})
	}
	var local []string
	for index, each := range replacements {
		later := slices.ContainsFunc(
			replacements[index+1:],
			func(other replacement) bool { return other.old == each.old },
		)
		if each.directory != "" && !later {
			local = append(local, each.directory)
		}
	}
	return local, nil
}
