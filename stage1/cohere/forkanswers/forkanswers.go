// Package forkanswers keeps what cohere's Prettier fork answered for a stage 1 test's own inputs, recorded once beside
// the test, so the test compares against those answers and never runs the fork.
//
// cohere removed its embedded Prettier fork (cohere c075b4a19bd, #mjecaaw) and kept the fork's answers to its own
// fixtures as plain JSON. Stage 1's comparisons ask the fork about inputs of their own, which cohere's answers don't
// cover, so each records its own once, from the bundles cohere last held (cohere 5360753e), and then only reads them.
//
// A recording is a directory of parts, part_1.json up to part_<n>.json: plain JSON, each under PartLimit bytes, each
// stamped with BundlesDigest and saying which part it is of how many. Its answers are a list in key order, one a line,
// each under the Key of its Question: the engine, the options the fork was given and the input. An answer too long for
// one part is written as pieces in consecutive entries, each but the last marked as continuing.
//
// Open refuses a recording with a part missing, a stray file, a compressed file, a part at or over PartLimit, a
// stamp but BundlesDigest, or an answer given twice. Answer fails the test for a question the recording never
// answered, and a test that ends clean fails for each answer nothing asked for, so an input dropped or changed leaves
// no answer behind that compares against nothing. A Recorder writes a recording from answers the fork gives; the call
// site decides when to record (stage1/cohere/graphql/printer's ADAMIC_RECORD_FORK).
package forkanswers

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"unicode/utf8"
)

// BundlesDigest is the digest of the fork's bundles that answered every recording here, the eight bundles cohere
// 5360753e held for its Prettier fork, hashed as cohere's prettier.DigestBundles hashed them. cohere's own goldens
// carry the same digest, so both sets of answers name one fork. The bundles are gone from cohere, so a recording stamped
// otherwise came from other bundles and is refused.
const BundlesDigest = "61573b94b6f4507420b448b348c232f988c86f60dc9b23d089ce3b179b2afc98"

// PartLimit is the size every part stays under, in bytes: 50 KB, the size cohere's and adamic's landing gates allow a
// fixture on a public repository.
const PartLimit = 50 * 1024

// engine names what answered, the first thing every key is hashed over.
const engine = "Prettier 3.9.6, cohere's fork, bundles " + BundlesDigest

// Question is what the fork was asked: the options it was given, as the call site spells them, and the input.
type Question struct {
	Options string
	Input   string
}

// Key is the key an answer to question is recorded under: the first 16 hex digits of a SHA-256 over the engine, the
// options and the input, each preceded by its length so no two can run together.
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

// Is says the fork printed exactly text, byte for byte.
func (answer Answer) Is(text string) bool {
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

// text is the answer's one text, an output's or an error's.
func (answer Answer) text() string {
	if answer.Error != nil {
		return *answer.Error
	}
	return *answer.Output
}

// entry is one line of a part's answers: an answer, or a piece of one that Continues into the next entry.
type entry struct {
	Key       string  `json:"key"`
	Output    *string `json:"output,omitempty"`
	Error     *string `json:"error,omitempty"`
	Continues bool    `json:"continues,omitempty"`
}

// part is one file of a recording.
type part struct {
	Digest  string  `json:"digest"`
	Part    int     `json:"part"`
	Parts   int     `json:"parts"`
	Answers []entry `json:"answers"`
}
