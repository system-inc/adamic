package receipts

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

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
