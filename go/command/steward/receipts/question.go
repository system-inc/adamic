// Package receipts writes down what a test's recording says it asked of the tree, and asks it again of another tree
// (#mkjset0). A pass that keeps one could be used again only where every answer is the same, beside its key and never
// in its place: a receipt excuses nothing the key owes. Nothing is decided by one yet. This is step 0: the format, the
// reader that makes one from a trace, the check, and a count of what gets one.
//
// A receipt is two halves (Receipt). The questions say what was asked, sorted and with no answers, so passes that asked
// the same can share them. The answers are one hash. Every answer comes from git's own listing of a tree (Table), so
// the check runs nothing a receipt says and reads no file.
//
// The answers come from the table and not from what the run saw. So a run that saw anything the table doesn't answer
// the same way at its own tree gets no receipt (Judge), and each refusal is said by its rule (Rule).
package receipts

import (
	"strconv"
)

// A QuestionKind is what a question asks of its path.
type QuestionKind string

const (
	// QuestionContent asks what a file or a link holds and git's mode for it: it was read, run or looked at. A look
	// tells a file's size, so it asks no less than a read does.
	QuestionContent QuestionKind = "content"
	// QuestionNames asks which names a folder holds, each with what it is: it was listed.
	QuestionNames QuestionKind = "names"
	// QuestionThere asks what is at a path, nothing among the answers: it was looked for, found or not, or a folder was
	// opened and never listed.
	QuestionThere QuestionKind = "there"
	// QuestionRepository asks what QuestionThere does of a folder, and whether it is a repository's: its .git was
	// looked for, found or not.
	QuestionRepository QuestionKind = "repository"
	// QuestionUnder asks what everything below a path holds: a product declares a folder whole.
	QuestionUnder QuestionKind = "under"
)

var questionKinds = []QuestionKind{QuestionContent, QuestionNames, QuestionRepository, QuestionThere, QuestionUnder}

// A Question is one thing a run asked of the tree, its path from the tree's root, "." for the root.
type Question struct {
	Kind QuestionKind
	Path string
}

// line is question as a receipt's text holds it.
func (question Question) line() string {
	path := question.Path
	if quoted := strconv.Quote(path); quoted != `"`+path+`"` {
		path = quoted
	}
	return string(question.Kind) + " " + path + "\n"
}
