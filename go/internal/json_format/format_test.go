package json_format

import (
	"strings"
	"testing"
)

// Formatted lays a value out as cohere formats a .json file: an array flat on its key's line while it and the comma
// after it fit in PrintWidth, one element a line past it, an array of objects always one a line, and the shapes
// whose layout Prettier decides by rules of its own refused. The two width rows sit on either side of the limit, the
// trailing comma being the column that tips one over. Mutants: the trailing comma left out of the width (the row at
// 121 columns stays flat); an array of objects laid out flat (its row reads on one line).
func TestFormattedIsCoheresLayout(test *testing.T) {
	test.Parallel()
	// The member line around the one string, so fitting's line is 120 columns with the comma and tipping's is 121.
	fitting := strings.Repeat("x", PrintWidth-len(`    "a": [""],`))
	tipping := fitting + "x"
	for _, row := range []struct {
		name  string
		value any
		want  string
	}{
		{"empty", map[string]any{}, "{}\n"},
		{"scalars", map[string]any{"a": 1, "b": "<&>", "c": true, "d": nil}, "{\n" +
			"    \"a\": 1,\n    \"b\": \"<&>\",\n    \"c\": true,\n    \"d\": null\n}\n"},
		{"a short array is flat", map[string]any{"a": []string{"x", "y"}, "b": []string{}}, "{\n" +
			"    \"a\": [\"x\", \"y\"],\n    \"b\": []\n}\n"},
		{"an array at 120 columns is flat", map[string]any{"a": []string{fitting}, "b": 1}, "{\n" +
			"    \"a\": [\"" + fitting + "\"],\n    \"b\": 1\n}\n"},
		{"an array at 121 columns breaks", map[string]any{"a": []string{tipping}, "b": 1}, "{\n" +
			"    \"a\": [\n        \"" + tipping + "\"\n    ],\n    \"b\": 1\n}\n"},
		{"the last member has no comma to fit", map[string]any{"a": []string{tipping}}, "{\n" +
			"    \"a\": [\"" + tipping + "\"]\n}\n"},
		{"an array of objects breaks", map[string]any{"a": []map[string]string{{"b": "c"}}}, "{\n" +
			"    \"a\": [\n        {\n            \"b\": \"c\"\n        }\n    ]\n}\n"},
	} {
		formatted, formatError := Formatted(row.value)
		if formatError != nil {
			test.Errorf("%s: %v", row.name, formatError)
			continue
		}
		if string(formatted) != row.want {
			test.Errorf("%s: formatted\n%s\nwant\n%s", row.name, formatted, row.want)
		}
	}
	for _, row := range []struct {
		name  string
		value any
	}{
		{"numbers", map[string]any{"a": []int{1, 2}}},
		{"arrays", map[string]any{"a": [][]string{{"b"}}}},
		{"an empty object", map[string]any{"a": []map[string]string{{}}}},
	} {
		if formatted, formatError := Formatted(row.value); formatError == nil {
			test.Errorf("an array of %s: formatted\n%s\nwant it refused", row.name, formatted)
		}
	}
}
