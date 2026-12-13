package plan

import (
	"path"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// A move of folders renames Python tests that gate scripts read, and a rename is a change to a test as the gate logic
// check reads the diff, so every such pair would be gate logic though nothing in it was edited. A pair is excused
// only when the change is a pure move of it, held to git:
//
//  1. the test's old place is in the base, and its content at the candidate is the base's with each moved path
//     respelled;
//  2. each user's is likewise;
//  3. the base's user read the base's test (readsTest at the base).
//
// Any one failing leaves the pair gate logic. A move that also edits a test or a script in substance is still red, and
// so is a rename that carries an edit, since content is compared, never a blob or a similarity.
//
// The moves are the change's own, derived from the base and candidate trees by renames.Moves, as the Renames step
// derives them, where the Queue door read them from the rows of Loom's planner for Adamic's one layout move. A path is
// respelled only where a move holds it and git agrees the move happened: the path is in the base and gone at the
// candidate, and its place is at the candidate and was in no base path. And only a whole path is respelled, one with
// a slash in it that a separator, a quote, whitespace or the text's ends bound, never a substring of a longer name.

// moveHold is what the base and the candidate hold, each file and each folder a file lies under, and the change's
// moves.
type moveHold struct {
	baseFiles      map[string]bool
	candidateFiles map[string]bool
	base           map[string]bool
	candidate      map[string]bool
	moves          []renames.Move
	// olds is each candidate path's base place by the moves held to git, built when first asked. A candidate path two
	// base paths move to has none, so it excuses nothing.
	olds map[string]string
}

// newMoveHold is the hold of the base's and the candidate's files, under moves.
func newMoveHold(baseFiles map[string]bool, candidateFiles map[string]bool, moves []renames.Move) *moveHold {
	return &moveHold{
		baseFiles:      baseFiles,
		candidateFiles: candidateFiles,
		base:           withFolders(baseFiles),
		candidate:      withFolders(candidateFiles),
		moves:          moves,
	}
}

// withFolders is each file of files, and every folder one lies under.
func withFolders(files map[string]bool) map[string]bool {
	all := make(map[string]bool, len(files))
	for each := range files {
		all[each] = true
		for folder := path.Dir(each); folder != "." && folder != "/"; folder = path.Dir(folder) {
			all[folder] = true
		}
	}
	return all
}

// moved is a base path's place at the candidate by the deepest move that holds it, held to git, and whether it has
// one.
func (hold *moveHold) moved(each string) (string, bool) {
	if !hold.base[each] || hold.candidate[each] {
		return "", false
	}
	held := renames.Move{}
	for _, move := range hold.moves {
		if (each == move.Old || move.Folder && strings.HasPrefix(each, move.Old+"/")) && len(move.Old) > len(held.Old) {
			held = move
		}
	}
	if held.Old == "" {
		return "", false
	}
	place := held.New + strings.TrimPrefix(each, held.Old)
	if !hold.candidate[place] || hold.base[place] {
		return "", false
	}
	return place, true
}

// oldPlace is the base place of a candidate file: itself when the base held it there, else the one base file a move
// takes to it, and whether there is one.
func (hold *moveHold) oldPlace(each string) (string, bool) {
	if hold.baseFiles[each] {
		return each, true
	}
	if hold.olds == nil {
		hold.olds = map[string]string{}
		for old := range hold.baseFiles {
			if place, found := hold.moved(old); found {
				if _, taken := hold.olds[place]; taken {
					hold.olds[place] = ""
				} else {
					hold.olds[place] = old
				}
			}
		}
	}
	old := hold.olds[each]
	return old, old != ""
}

// isPathByte is a byte a path is made of, a slash included; a mention's edges are the bytes that aren't.
func isPathByte(character byte) bool {
	return character == '/' || isNameByte(character)
}

// respell is text with each moved path in it written at the candidate's place. A mention starts at the start of a
// run of path bytes or just after a slash in one (a module path names a folder after the module's own), and the
// earliest start whose path moves is the one respelled; what follows a path is never part of a name, as the run is
// maximal.
func (hold *moveHold) respell(text string) string {
	var out strings.Builder
	taken := 0
	for at := 0; at < len(text); {
		if !isPathByte(text[at]) {
			at++
			continue
		}
		end := at
		for end < len(text) && isPathByte(text[end]) {
			end++
		}
		for start := at; start < end; start++ {
			if start != at && text[start-1] != '/' {
				continue
			}
			if text[start] == '/' || text[start] == '.' || text[start] == '-' {
				continue
			}
			mention := strings.TrimRight(text[start:end], "./-")
			if !strings.Contains(mention, "/") {
				continue
			}
			if place, found := hold.moved(mention); found {
				out.WriteString(text[taken:start])
				out.WriteString(place)
				taken = start + len(mention)
				break
			}
		}
		at = end
	}
	out.WriteString(text[taken:])
	return out.String()
}

// isPureMove says after, a file's content at the candidate, is before, its old place's content at the base, with its
// moved paths respelled, whole.
func (hold *moveHold) isPureMove(before []byte, after []byte) bool {
	return hold.respell(string(before)) == string(after)
}
