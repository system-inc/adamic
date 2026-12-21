package build_cache

import (
	"fmt"
	"strconv"
	"strings"
)

// exactPaths reads a path as Loom's BPF tracer spells it (adamic-loom's ebpftrace.Unquote and UnquoteDescriptor, its
// format.go), the exact inverse of how it writes one: an octal escape in one to three digits, as it and strace write
// the fewest, where strconv reads exactly three. Settle reads paths its own way (settlePaths), and steward's
// audit-reads reads them this way, so a path the audit can't read is its doubt rather than a path that names no file.
var exactPaths = pathDecoding{
	quoted:     func(text string) (string, error) { return unquoteExact(text, `"`) },
	descriptor: func(text string) (string, error) { return unquoteExact(text, `"<>`) },
}

// letterEscapes are the letter escapes a tracer writes, each to the byte it stands for.
var letterEscapes = map[byte]byte{
	'"':  '"',
	'\\': '\\',
	'n':  '\n',
	't':  '\t',
	'r':  '\r',
	'f':  '\f',
	'v':  '\v',
	'a':  '\a',
	'b':  '\b',
}

// unquoteExact is text, a path a tracer spelled with extra's characters escaped too, in its bytes: each letter escape
// its byte, each octal escape of one to three digits its byte, strace's hex escape (\x and two digits) its byte, and
// every other byte itself. A byte a tracer never writes bare (one outside printable ASCII, or one of extra's), a
// backslash ending the text, an escape that is none of these, and an octal one past a byte are each its error. It is
// ebpftrace's unescape, ported whole.
func unquoteExact(text, extra string) (string, error) {
	decoded := make([]byte, 0, len(text))
	for index := 0; index < len(text); index++ {
		character := text[index]
		if character != '\\' {
			if character < ' ' || character > '~' || strings.IndexByte(extra, character) >= 0 {
				return "", fmt.Errorf("%q holds the byte %#o bare, which a tracer always escapes", text, character)
			}
			decoded = append(decoded, character)
			continue
		}
		index++
		if index == len(text) {
			return "", fmt.Errorf("%q ends in a backslash", text)
		}
		if letter, found := letterEscapes[text[index]]; found {
			decoded = append(decoded, letter)
			continue
		}
		if text[index] == 'x' {
			if index+3 > len(text) {
				return "", fmt.Errorf("%q holds a hex escape that isn't two digits at %d", text, index-1)
			}
			value, parseError := strconv.ParseUint(text[index+1:index+3], 16, 8)
			if parseError != nil {
				return "", fmt.Errorf("%q holds a hex escape that isn't two digits at %d", text, index-1)
			}
			decoded = append(decoded, byte(value))
			index += 2
			continue
		}
		value, digits := 0, 0
		for digits < 3 && index+digits < len(text) && text[index+digits] >= '0' && text[index+digits] <= '7' {
			value = value*8 + int(text[index+digits]-'0')
			digits++
		}
		if digits == 0 || value > 0o377 {
			return "", fmt.Errorf("%q holds an escape that's neither a letter nor a byte in octal at %d", text, index-1)
		}
		decoded = append(decoded, byte(value))
		index += digits - 1
	}
	return string(decoded), nil
}
