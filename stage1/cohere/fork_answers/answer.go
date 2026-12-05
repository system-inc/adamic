package fork_answers

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Answer is one answer the fork gave: Output, the text it printed, or Error, the message it refused with. Pointers, so
// an empty output is an answer and not the absence of one.
type Answer struct {
	Output *string `json:"output,omitempty"`
	Error  *string `json:"error,omitempty"`
}

// Printed is the answer of a fork that printed text.
func Printed(text string) Answer {
	output := text
	return Answer{Output: &output}
}

// Refusal is the answer of a fork that refused with message.
func Refusal(message string) Answer {
	refusal := message
	return Answer{Error: &refusal}
}

// IsRefusal says the fork refused rather than printed.
func (answer Answer) IsRefusal() bool {
	return answer.Error != nil
}

// Matches says the fork printed exactly text, byte for byte. A refusal matches no text.
func (answer Answer) Matches(text string) bool {
	return answer.Output != nil && *answer.Output == text
}

// String is the answer as a failure names it: a refusal and its message, or an output and its text.
func (answer Answer) String() string {
	switch {
	case answer.Error != nil:
		return fmt.Sprintf("a refusal, %q", *answer.Error)
	case answer.Output != nil:
		return fmt.Sprintf("an output, %q", *answer.Output)
	}
	return "no answer"
}

// Against is a failure's account of ours beside the fork's answer: the first line where the two texts part, with
// each side's line, and then both texts whole, so a reader sees the line that moved and everything around it.
func (answer Answer) Against(ours string) string {
	switch {
	case answer.Error != nil:
		return fmt.Sprintf("the fork refused, %q, and ours printed %q", *answer.Error, ours)
	case answer.Output == nil:
		return fmt.Sprintf("the fork's answer is missing, and ours printed %q", ours)
	case *answer.Output == ours:
		return "the fork's text and ours are the same"
	}
	forkLines, ourLines := strings.Split(*answer.Output, "\n"), strings.Split(ours, "\n")
	line := 0
	for line < len(forkLines) && line < len(ourLines) && forkLines[line] == ourLines[line] {
		line++
	}
	var forkLine string
	var ourLine string
	if line < len(forkLines) {
		forkLine = forkLines[line]
	}
	if line < len(ourLines) {
		ourLine = ourLines[line]
	}
	return fmt.Sprintf(
		"the fork's text and ours part at line %d, the fork's %q and ours %q; the fork's whole %q; ours whole %q",
		line+1,
		forkLine,
		ourLine,
		*answer.Output,
		ours,
	)
}

// validate refuses an answer that is not exactly one of an output and an error, an error with no message, and text
// that isn't UTF-8, which JSON would write as something else.
func (answer Answer) validate() error {
	switch {
	case answer.Output != nil && answer.Error != nil:
		return errors.New("holds both an output and an error")
	case answer.Output == nil && answer.Error == nil:
		return errors.New("holds neither an output nor an error")
	case answer.Error != nil && *answer.Error == "":
		return errors.New("holds an error with no message, and a refusal keeps the fork's words")
	case answer.Output != nil && !utf8.ValidString(*answer.Output):
		return errors.New("holds an output that isn't UTF-8, which JSON can't keep byte for byte")
	case answer.Error != nil && !utf8.ValidString(*answer.Error):
		return errors.New("holds an error that isn't UTF-8, which JSON can't keep byte for byte")
	}
	return nil
}

// same says two answers are one: both refusals with one message, or both outputs with one text.
func (answer Answer) same(other Answer) bool {
	switch {
	case answer.Error != nil && other.Error != nil:
		return *answer.Error == *other.Error
	case answer.Output != nil && other.Output != nil:
		return *answer.Output == *other.Output
	}
	return false
}
