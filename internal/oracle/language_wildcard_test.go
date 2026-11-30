package oracle

import (
	"fmt"
	"strings"
	"testing"
)

// Language's attack on #1vng84t family 59: admitted wildcard texts whose meaning on V8 turns on UTF-16 code units
// or on non-unicode case folding (Canonicalize).
func TestLanguageWildcardCodeUnitsAndFolding(t *testing.T) {
	rows := []struct{ pattern, input string }{
		{`"^(?:a[^/]b)$"`, `"a\u{1F600}b"`},
		{`"^(?:a[^/]b)$"`, `"aéb"`},
		{`"^(?:a[^/][^/]b)$"`, `"a\u{1F600}b"`},
		{`"^(?:\\ſ)$"`, `"s"`},
		{`"^(?:\\ſ)$"`, `"S"`},
		{`"^(?:\\ſ)$"`, `"ſ"`},
		{`"^(?:\\K)$"`, `"k"`},
		{`"^(?:\\K)$"`, `"K"`},
		{`"^(?:\\é)$"`, `"É"`},
		{`"^(?:\\ß)$"`, `"ẞ"`},
		{`"^(?:\\ς)$"`, `"σ"`},
		{`"^(?:\\ς)$"`, `"Σ"`},
		{`"^(?:\\ı)$"`, `"i"`},
		{`"^(?:\\ı)$"`, `"I"`},
		{`"^(?:\\İ)$"`, `"i"`},
		{`"^(?:\\\ud83d)$"`, `"\ud83d"`},
		{`"^(?:\\\ud83d[^/])$"`, `"\u{1F600}"`},
	}
	var body strings.Builder
	for _, row := range rows {
		for _, sensitive := range []string{"true", "false"} {
			fmt.Fprintf(&body, "console.log(String(getRegexFromPattern(%s, %s).test(%s)));\n", row.pattern, sensitive, row.input)
		}
	}
	path := wildcardFixture(t, body.String())
	truth := onNode(t, path)
	if truth.exitCode != 0 {
		t.Fatalf("Node: exit %d, %s", truth.exitCode, truth.stderr)
	}
	t.Logf("node stdout: %q", truth.stdout)
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range wildcardBackends(t, program, true, 0) {
		if diff := wildcardDifference(name, truth, got); diff != "" {
			t.Error(diff)
		}
	}
}
