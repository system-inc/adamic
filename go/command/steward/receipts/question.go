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
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	// QuestionUnder asks what everything below a path holds: a product declares a folder whole.
	QuestionUnder QuestionKind = "under"
)

var questionKinds = []QuestionKind{QuestionContent, QuestionNames, QuestionThere, QuestionUnder}

// A Question is one thing a run asked of the tree, its path from the tree's root, "." for the root.
type Question struct {
	Kind QuestionKind
	Path string
}

// Questions are what a run asked, each once.
type Questions map[Question]bool

// Text is questions as a receipt holds them: a line each, sorted, since tests that run side by side ask in another
// order each time. A path is quoted where it holds anything but plain text, so a line is always one question.
func (questions Questions) Text() string {
	lines := make([]string, 0, len(questions))
	for question := range questions {
		lines = append(lines, question.line())
	}
	slices.Sort(lines)
	return strings.Join(lines, "")
}

func (question Question) line() string {
	path := question.Path
	if quoted := strconv.Quote(path); quoted != `"`+path+`"` {
		path = quoted
	}
	return string(question.Kind) + " " + path + "\n"
}

// ParseQuestions are the questions text holds. Text that isn't exactly what they are written as is an error, so a
// receipt that was cut, or that another version wrote, never reads as one that asked less.
func ParseQuestions(text string) (Questions, error) {
	questions := Questions{}
	for _, line := range strings.SplitAfter(text, "\n") {
		if line == "" {
			continue
		}
		kind, path, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !slices.Contains(questionKinds, QuestionKind(kind)) || path == "" {
			return nil, fmt.Errorf("%q is no question", line)
		}
		if strings.HasPrefix(path, `"`) {
			unquoted, unquoteError := strconv.Unquote(path)
			if unquoteError != nil {
				return nil, fmt.Errorf("the path of %q: %w", line, unquoteError)
			}
			path = unquoted
		}
		questions[Question{QuestionKind(kind), path}] = true
	}
	if questions.Text() != text {
		return nil, fmt.Errorf("the questions aren't written as this version writes them, so they may be cut")
	}
	return questions, nil
}
