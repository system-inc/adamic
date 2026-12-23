package whole_suite

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A pass is reused only where its commit landed on main, and the history a merge is laid stops at the merge's base, so
// it can't say which commits did. Loom's runner lays a list of main's landings beside it: the history's repository is
// `<repository>.git`, and the list `<repository>.main-landings` in the same directory, root's own, which the job can
// only read. The runner reads main's tip from GitHub and walks first parents from it, so a merge waiting ahead of this
// one, which hasn't landed, is never on it. Its form is agreed with the runner byte for byte, and two lists the
// runner's own code wrote are read by this one's test:
//
//	main-landings/1 <repository>
//	tip <40 hex>
//	oldest <40 hex>
//	landing <40 hex>
//	...
//	end <how many landings>
//
// The first landing is the tip and the last the oldest. The end line tells a whole list from one cut short.
//
// The list says that a commit landed, and not that this merge stands on it: a pass is found by its key, which is made
// from what the tree holds.

// historySuffix ends the history's repository's name, and landingsSuffix the list's, after the same name.
const (
	historySuffix  = ".git"
	landingsSuffix = ".main-landings"
)

// landingsMost is the most landings a list holds, the newest, and landingsBytesMost is past the size of any such list.
const (
	landingsMost      = 10000
	landingsBytesMost = 1 << 20
)

// mainLandings are the commits that landed on main, as the runner's list has them: from the tip it read back to the
// oldest it lists.
type mainLandings struct {
	tip    string
	oldest string
	landed map[string]bool
}

// readMainLandings reads the list laid beside history, the history's repository, as history's own name says it is
// called. Anything but a plain file of the exact form for that very repository is an error saying what it is, so a link
// is one, and so are a list cut short, one of another repository and none at all.
func readMainLandings(history string) (mainLandings, error) {
	repository, isNamed := strings.CutSuffix(filepath.Base(history), historySuffix)
	if !isNamed || repository == "" {
		return mainLandings{}, fmt.Errorf("the history %s isn't named <repository>%s, so no list beside it can be "+
			"told to be its own", history, historySuffix)
	}
	path := filepath.Join(filepath.Dir(history), repository+landingsSuffix)
	information, statError := os.Lstat(path)
	switch {
	case errors.Is(statError, fs.ErrNotExist):
		return mainLandings{}, fmt.Errorf("no list of main's landings is laid at %s", path)
	case statError != nil:
		return mainLandings{}, fmt.Errorf("the list of main's landings can't be read: %w", statError)
	case !information.Mode().IsRegular():
		return mainLandings{}, fmt.Errorf("%s is no list of main's landings: it isn't a plain file", path)
	case information.Size() > landingsBytesMost:
		return mainLandings{}, fmt.Errorf("%s is no list of main's landings: it holds %d bytes, past the most of %d",
			path, information.Size(), landingsBytesMost)
	}
	content, readError := os.ReadFile(path)
	if readError != nil {
		return mainLandings{}, fmt.Errorf("the list of main's landings can't be read: %w", readError)
	}
	landings, formError := landingsOf(string(content), repository)
	if formError != nil {
		return mainLandings{}, fmt.Errorf("%s is no list of main's landings: %w", path, formError)
	}
	return landings, nil
}

// landingsOf reads content as repository's list, strictly: every line of the form is there, in its place and as the
// runner writes it, and nothing else is.
func landingsOf(content string, repository string) (mainLandings, error) {
	body, isEnded := strings.CutSuffix(content, "\n")
	if !isEnded {
		return mainLandings{}, errors.New("its last line isn't ended, so it was cut short")
	}
	lines := strings.Split(body, "\n")
	if want := "main-landings/1 " + repository; lines[0] != want {
		return mainLandings{}, fmt.Errorf("it opens with %.80q, not %q", lines[0], want)
	}
	// The first line, the tip, the oldest and the end stand around the landings.
	const around = 4
	if len(lines) <= around {
		return mainLandings{}, fmt.Errorf("it holds %d lines, too few to name a landing", len(lines))
	}
	listed := lines[around-1 : len(lines)-1]
	if last, want := lines[len(lines)-1], "end "+strconv.Itoa(len(listed)); last != want {
		return mainLandings{}, fmt.Errorf("its last line is %.80q, not %q, so it was cut short", last, want)
	}
	if len(listed) > landingsMost {
		return mainLandings{}, fmt.Errorf("it holds %d landings, past the most of %d", len(listed), landingsMost)
	}
	landings := mainLandings{landed: make(map[string]bool, len(listed))}
	for index, line := range listed {
		commit, isLanding := strings.CutPrefix(line, "landing ")
		if !isLanding || !fullCommit.MatchString(commit) {
			return mainLandings{}, fmt.Errorf("its landing %d is the line %.80q", index+1, line)
		}
		if landings.landed[commit] {
			return mainLandings{}, fmt.Errorf("it holds the landing %s twice", commit)
		}
		landings.landed[commit] = true
		if index == 0 {
			landings.tip = commit
		}
		landings.oldest = commit
	}
	if want := "tip " + landings.tip; lines[1] != want {
		return mainLandings{}, fmt.Errorf("its second line is %.80q, not %q, its first landing", lines[1], want)
	}
	if want := "oldest " + landings.oldest; lines[2] != want {
		return mainLandings{}, fmt.Errorf("its third line is %.80q, not %q, its last landing", lines[2], want)
	}
	return landings, nil
}
