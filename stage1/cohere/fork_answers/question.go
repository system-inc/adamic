package fork_answers

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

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
