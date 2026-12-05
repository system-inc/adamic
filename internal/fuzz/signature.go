package fuzz

import "strings"

// Signature is how a program fails, as precisely as reducing it has to keep: the kind of failure and
// the text that names it.
//
//   - panic: native or the JavaScript backend panicked with a line containing Text, where Node
//     didn't.
//   - mismatch: the first output Node and an Adamic backend differ on, as the oracle compares them
//     (stdout line by line, then the exit code, then stderr), rendered as a line containing Text.
//   - refusal: the compiler's NotYet or Refused diagnostic contains Text, its location left out.
//   - crash: the compiler itself panicked, and its first panic line contains Text.
//
// An exact signature, the one derived from a program, matches only its whole line.
type Signature struct {
	Kind  string
	Text  string
	Exact bool
}

func (signature Signature) String() string {
	return signature.Kind + ":" + signature.Text
}

// matches says whether an observed line is this signature's.
func (signature Signature) matches(line string) bool {
	if line == "" {
		return false
	}
	if signature.Exact {
		return line == signature.Text
	}
	return strings.Contains(line, signature.Text)
}
