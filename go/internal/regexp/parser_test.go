package regexp

import (
	"errors"
	"testing"
)

func TestParse(test *testing.T) {
	test.Parallel()
	tests := []struct {
		pattern, flags string
		valid          bool
	}{
		{"[^[\\q{ab|a}]&&[a]]", "v", true},
		{"[^[\\q{ab|a}]--[\\q{ab}]]", "v", false},
		{"[🌍-🌎]", "", false},
		{"[🌍-🌎]", "u", true},
		{"[a-🌍]", "", true},
		{"[[]", "", true},
		{"[^\\q{}]", "v", false},
		{"(?:a|b)+?", "gi", true},
		{"(?<word>\\p{Letter}+)\\k<word>", "u", true},
		{"(?<=a)b(?<!c)", "", true},
		{"[a-z&&[^aeiou]]", "v", false},
		{"[[a-z]&&[^aeiou]]", "v", true},
		{"[ab&&c]", "v", false},
		{"[a&&b-z]", "v", false},
		{"[\\q{ab|cd}]", "v", true},
		{"(a)\\1", "u", true},
		{"a{3,2}", "", false},
		{"(?<x>a)(?<x>b)", "", false},
		{"a{2,2}", "", true},
		{"\\0\\cA\\p{sc=Latn}", "u", true},
		{"\\01", "u", false},
		{"]", "u", false},
		{"}", "u", false},
		{"\\p{not_a_property}", "u", false},
		{"\\8", "u", false},
		{"\\8", "", true},
		{"(?=a)+", "u", false},
		{"[z-a]", "", false},
	}
	for _, testCase := range tests {
		_, parseError := Parse(testCase.pattern, testCase.flags)
		if (parseError == nil) != testCase.valid {
			test.Errorf(
				"Parse(%q,%q) error=%v, want valid=%v",
				testCase.pattern,
				testCase.flags,
				parseError,
				testCase.valid,
			)
		}
	}
}

// An invalid UTF-8 byte inside a class is the same SyntaxError, at the byte's offset, as one outside a class, and
// never a panic.
func TestParseInvalidUtf8InClass(test *testing.T) {
	test.Parallel()
	for _, flags := range []string{"", "u", "v"} {
		for _, testCase := range []struct {
			pattern string
			offset  int
		}{
			{"a\xffb", 1},
			{"[a\xffb]", 2},
		} {
			_, parseError := Parse(testCase.pattern, flags)
			var syntax *SyntaxError
			if !errors.As(parseError, &syntax) ||
				syntax.Message != "invalid UTF-8" ||
				syntax.Offset != testCase.offset {
				test.Errorf(
					"Parse(%q, %q) error=%v, want SyntaxError invalid UTF-8 at offset %d",
					testCase.pattern,
					flags,
					parseError,
					testCase.offset,
				)
			}
		}
	}
}
