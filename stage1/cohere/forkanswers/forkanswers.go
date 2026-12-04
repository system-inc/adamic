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
// one part is written as pieces in consecutive entries, each but the last marked as continuing. A call site that only
// compares an output for equality may keep it as its Fingerprint instead (a Recorder's Policy).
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
	"regexp"
	"unicode/utf8"
)

// BundlesDigest is the digest of the fork's bundles that answered every recording here, the eight bundles cohere
// 5360753e held for its Prettier fork, hashed as cohere's prettier.DigestBundles hashed them. cohere's own goldens
// carry the same digest, so both sets of answers name one fork. The bundles are gone from cohere, so a recording
// stamped otherwise came from other bundles and is refused.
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

// Answer is one answer the fork gave: Output, the text it printed, Error, the message it refused with, or Fingerprint,
// the Fingerprint of the text it printed, kept in its place where a test only compares that text for equality. A
// recorded answer can never be recorded again, since the fork's bundles are gone from cohere, so a mismatch against a
// fingerprint is a regression in our own code, found by our own history rather than by reading the fork's text (cohere
// c075b4a19bd's rule for its recordings). Pointers, so an empty output is an answer and not the absence of one.
type Answer struct {
	Output      *string `json:"output,omitempty"`
	Error       *string `json:"error,omitempty"`
	Fingerprint *string `json:"fingerprint,omitempty"`
}

// fingerprintPattern is the shape of a Fingerprint.
var fingerprintPattern = regexp.MustCompile(`^[0-9a-f]{64}:(0|[1-9][0-9]*)$`)

// Fingerprint is what an answer keeps of text in its place: the text's SHA-256 in hex, a colon, and its length in
// bytes, so a failure says at a glance how far apart two texts are.
func Fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return fmt.Sprintf("%s:%d", hex.EncodeToString(sum[:]), len(text))
}

// Printed is the answer of a fork that printed text.
func Printed(text string) Answer {
	return Answer{Output: &text}
}

// Refusal is the answer of a fork that refused with message.
func Refusal(message string) Answer {
	return Answer{Error: &message}
}

// Fingerprinted is the answer of a fork that printed text, kept as the text's Fingerprint.
func Fingerprinted(text string) Answer {
	fingerprint := Fingerprint(text)
	return Answer{Fingerprint: &fingerprint}
}

// IsRefusal says the fork refused rather than printed.
func (answer Answer) IsRefusal() bool {
	return answer.Error != nil
}

// Matches says the fork printed exactly text: byte for byte against an output, and by SHA-256 and length against a
// fingerprint. A refusal matches no text.
func (answer Answer) Matches(text string) bool {
	switch {
	case answer.Output != nil:
		return *answer.Output == text
	case answer.Fingerprint != nil:
		return *answer.Fingerprint == Fingerprint(text)
	}
	return false
}

// String is the answer as a failure names it: a refusal and its message, an output and its text, or a fingerprint.
// Against a fingerprint, the caller prints its own side in full beside it.
func (answer Answer) String() string {
	switch {
	case answer.Error != nil:
		return fmt.Sprintf("a refusal, %q", *answer.Error)
	case answer.Output != nil:
		return fmt.Sprintf("an output, %q", *answer.Output)
	case answer.Fingerprint != nil:
		return "an output kept as its fingerprint, " + *answer.Fingerprint
	}
	return "no answer"
}

// validate refuses an answer that is not exactly one of an output, an error and a fingerprint, an error with no
// message, a fingerprint of another shape, and text that isn't UTF-8, which JSON would write as something else.
func (answer Answer) validate() error {
	held := 0
	for _, holds := range []bool{answer.Output != nil, answer.Error != nil, answer.Fingerprint != nil} {
		if holds {
			held++
		}
	}
	switch {
	case held > 1:
		return errors.New("holds more than one of an output, an error and a fingerprint")
	case held == 0:
		return errors.New("holds none of an output, an error and a fingerprint")
	case answer.Error != nil && *answer.Error == "":
		return errors.New("holds an error with no message, and a refusal keeps the fork's words")
	case answer.Fingerprint != nil && !fingerprintPattern.MatchString(*answer.Fingerprint):
		return fmt.Errorf("holds a fingerprint %q, which is no SHA-256 in hex, a colon and a length", *answer.Fingerprint)
	case answer.Output != nil && !utf8.ValidString(*answer.Output):
		return errors.New("holds an output that isn't UTF-8, which JSON can't keep byte for byte")
	case answer.Error != nil && !utf8.ValidString(*answer.Error):
		return errors.New("holds an error that isn't UTF-8, which JSON can't keep byte for byte")
	}
	return nil
}

// kind is the name of what the answer holds, as its entries spell it.
func (answer Answer) kind() string {
	switch {
	case answer.Error != nil:
		return "error"
	case answer.Fingerprint != nil:
		return "fingerprint"
	}
	return "output"
}

// text is the answer's one text: an output's, an error's or a fingerprint's.
func (answer Answer) text() string {
	switch {
	case answer.Error != nil:
		return *answer.Error
	case answer.Fingerprint != nil:
		return *answer.Fingerprint
	}
	return *answer.Output
}

// entry is one line of a part's answers: an answer, or a piece of an output or an error that Continues into the next
// entry. A fingerprint is short, and never continues.
type entry struct {
	Key         string  `json:"key"`
	Output      *string `json:"output,omitempty"`
	Error       *string `json:"error,omitempty"`
	Fingerprint *string `json:"fingerprint,omitempty"`
	Continues   bool    `json:"continues,omitempty"`
}

// answer is the answer the entry holds, or the piece of one.
func (piece entry) answer() Answer {
	return Answer{Output: piece.Output, Error: piece.Error, Fingerprint: piece.Fingerprint}
}

// part is one file of a recording.
type part struct {
	Digest  string  `json:"digest"`
	Part    int     `json:"part"`
	Parts   int     `json:"parts"`
	Answers []entry `json:"answers"`
}
