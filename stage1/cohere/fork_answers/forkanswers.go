// Package fork_answers keeps what cohere's Prettier fork answered for a stage 1 test's own inputs, recorded once beside
// the test, so the test compares against those answers and never runs the fork.
//
// cohere removed its embedded Prettier fork (cohere c075b4a19bd, #mjecaaw) and kept the fork's answers to its own
// fixtures as plain JSON. Stage 1's comparisons ask the fork about inputs of their own, which cohere's answers don't
// cover, so each records its own once, from the bundles cohere last held (cohere 5360753e), and then only reads them.
//
// Every answer is the fork's whole text, output or refusal, never a digest of it, so a red shows the case and the line
// that moved, ours beside the fork's (Kirk's ruling, #fje72wc). A recording is a directory of readable JSON files, one
// per group of cases, <group>.json, never cut into parts: each stamped with BundlesDigest, each entry naming its case
// beside the Key of its Question (the engine, the options the fork was given and the input) and the answer. A group
// stays under FileLimit; one that won't is cut to the cases that earn their place, never split.
//
// Open refuses a recording with a stray or compressed file, a file at or over FileLimit, a stamp but BundlesDigest, or
// a case answered twice, and only reads, so a shard asking part of a recording reads it too. Answer fails the test for
// a case the recording never answered and for one recorded for another input. The family's union test holds the whole
// recording to the whole set of cases (RequireExactly), so an input dropped or changed leaves no answer behind that
// compares against nothing. A Recorder writes a recording from answers the fork gives; the call site decides when to
// record (stage1/cohere/graphql/printer's ADAMIC_RECORD_FORK).
package fork_answers

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// BundlesDigest is the digest of the fork's bundles that answered every recording here, the eight bundles cohere
// 5360753e held for its Prettier fork, hashed as cohere's prettier.DigestBundles hashed them. cohere's own goldens
// carry the same digest, so both sets of answers name one fork. The bundles are gone from cohere, so a recording
// stamped otherwise came from other bundles and is refused.
const BundlesDigest = "61573b94b6f4507420b448b348c232f988c86f60dc9b23d089ce3b179b2afc98"

// FileLimit is the size every recording's file stays under, in bytes: the house push hook refuses a file over 1 MiB on
// a public repository, and adamic is public.
const FileLimit = 1024 * 1024

// engine names what answered, the first thing every key is hashed over.
const engine = "Prettier 3.9.6, cohere's fork, bundles " + BundlesDigest

// Question is what the fork was asked: the options it was given, as the call site spells them, and the input.
type Question struct {
	Options string
	Input   string
}

// Key is the key an answer to question is recorded under: the first 16 hex digits of a SHA-256 over the engine, the
// options and the input, each preceded by its length so no two can run together. It ties an answer to what was asked,
// so an answer is never read for another input; the answer itself is always kept whole.
func (question Question) Key() string {
	hash := sha256.New()
	for _, part := range []string{engine, question.Options, question.Input} {
		fmt.Fprintf(hash, "%d\x00%s\x00", len(part), part)
	}
	return hex.EncodeToString(hash.Sum(nil))[:16]
}

// Answer is one answer the fork gave: Output, the text it printed, or Error, the message it refused with. Pointers, so
// an empty output is an answer and not the absence of one.
type Answer struct {
	Output *string `json:"output,omitempty"`
	Error  *string `json:"error,omitempty"`
}

// Printed is the answer of a fork that printed text.
func Printed(text string) Answer {
	return Answer{Output: &text}
}

// Refusal is the answer of a fork that refused with message.
func Refusal(message string) Answer {
	return Answer{Error: &message}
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
	var forkLine, ourLine string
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

// entry is one line of a recording's file: the case it answers, the key of what that case asked, and the answer.
type entry struct {
	Case   string  `json:"case"`
	Key    string  `json:"key"`
	Output *string `json:"output,omitempty"`
	Error  *string `json:"error,omitempty"`
}

// answer is the answer the entry holds.
func (line entry) answer() Answer {
	return Answer{Output: line.Output, Error: line.Error}
}

// file is one group's file of a recording.
type file struct {
	Digest  string  `json:"digest"`
	Answers []entry `json:"answers"`
}
