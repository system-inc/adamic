package plan

import (
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// gateReading is what the gate logic check reads of one change: the change, each blob of the base and the candidate
// by its path, and what it reads only when a test needs it, each read once.
type gateReading struct {
	judged         judged
	baseBlobs      map[string]string
	candidateBlobs map[string]string
	hold           *moveHold
	brought        map[string]bool
}

// usersOf is each file of the candidate, sorted, that reads test: git grep names every file of the candidate holding
// the test's basename, and each that can read it (isGateReader) is read whole and asked (readsTest).
func (reading *gateReading) usersOf(test string) ([]string, error) {
	name := path.Base(test)
	candidate := reading.judged.candidate
	output, grepError := reading.judged.git(nil, "grep", "-l", "-z", "-F", "-e", name, candidate, "--", ".")
	// git grep exits 1, saying nothing, when no file matches.
	var gitError *renames.GitError
	if grepError != nil &&
		(!errors.As(grepError, &gitError) || gitError.ExitCode != 1 || gitError.StandardError != "") {
		return nil, grepError
	}
	var named []string
	for each := range strings.SplitSeq(string(output), "\x00") {
		// git grep names a file of a commit as `<commit>:<path>`.
		user, isFile := strings.CutPrefix(each, candidate+":")
		if isFile && user != test && isGateReader(user) {
			named = append(named, user)
		}
	}
	if len(named) == 0 {
		return nil, nil
	}
	contents, readError := reading.read(reading.candidateBlobs, named)
	if readError != nil {
		return nil, readError
	}
	holders := map[string]bool{}
	for each := range reading.candidateBlobs {
		if path.Base(each) == name {
			holders[each] = true
		}
	}
	var users []string
	for _, user := range named {
		if readsTest(string(contents[user]), user, test, holders) {
			users = append(users, user)
		}
	}
	slices.Sort(users)
	return users, nil
}

// withoutPureMoves is users less each one that is a pure move, with a test that is one, whose base user read the
// base's test: the users left are the ones that are gate logic.
func (reading *gateReading) withoutPureMoves(test string, users []string) ([]string, error) {
	if reading.hold == nil {
		moves, movesError := renames.Moves(reading.judged.git, reading.judged.base, reading.judged.candidate)
		if movesError != nil {
			return nil, movesError
		}
		reading.hold = newMoveHold(pathsOf(reading.baseBlobs), pathsOf(reading.candidateBlobs), moves)
	}
	oldTest, found := reading.hold.oldPlace(test)
	if !found {
		return users, nil
	}
	pure, pureError := reading.isPureMove(oldTest, test)
	if pureError != nil || !pure {
		return users, pureError
	}
	holders := map[string]bool{}
	for each := range reading.baseBlobs {
		if path.Base(each) == path.Base(oldTest) {
			holders[each] = true
		}
	}
	var left []string
	for _, user := range users {
		oldUser, isMoved := reading.hold.oldPlace(user)
		if !isMoved {
			left = append(left, user)
			continue
		}
		userPure, userError := reading.isPureMove(oldUser, user)
		if userError != nil {
			return nil, userError
		}
		if !userPure {
			left = append(left, user)
			continue
		}
		before, readError := reading.read(reading.baseBlobs, []string{oldUser})
		if readError != nil {
			return nil, readError
		}
		if !readsTest(string(before[oldUser]), oldUser, oldTest, holders) {
			left = append(left, user)
		}
	}
	return left, nil
}

// isPureMove says the candidate's file at newPath is the base's at oldPath with its moved paths respelled, whole. A
// path the candidate doesn't hold, a deleted test's, is no move.
func (reading *gateReading) isPureMove(oldPath string, newPath string) (bool, error) {
	if _, held := reading.candidateBlobs[newPath]; !held {
		return false, nil
	}
	before, beforeError := reading.read(reading.baseBlobs, []string{oldPath})
	if beforeError != nil {
		return false, beforeError
	}
	after, afterError := reading.read(reading.candidateBlobs, []string{newPath})
	if afterError != nil {
		return false, afterError
	}
	return reading.hold.isPureMove(before[oldPath], after[newPath]), nil
}

// read is the content of each of files, by its path, from blobs, a tree's blob for each of its paths.
func (reading *gateReading) read(blobs map[string]string, files []string) (map[string][]byte, error) {
	var names []string
	for _, each := range files {
		names = append(names, blobs[each])
	}
	contents, readError := gate.ReadBlobs(reading.judged.git, names)
	if readError != nil {
		return nil, readError
	}
	read := make(map[string][]byte, len(files))
	for _, each := range files {
		content, isRead := contents[blobs[each]]
		if !isRead {
			return nil, errors.New("git cat-file gave no contents for " + each)
		}
		read[each] = content
	}
	return read, nil
}

// broughtCommits is each commit the candidate holds that the base doesn't, by its full name.
func (reading *gateReading) broughtCommits() (map[string]bool, error) {
	if reading.brought != nil {
		return reading.brought, nil
	}
	output, listError := reading.judged.git(
		nil,
		"rev-list",
		reading.judged.base+".."+reading.judged.candidate,
		"--",
	)
	if listError != nil {
		return nil, listError
	}
	reading.brought = map[string]bool{}
	for _, commit := range strings.Fields(string(output)) {
		reading.brought[commit] = true
	}
	return reading.brought, nil
}
