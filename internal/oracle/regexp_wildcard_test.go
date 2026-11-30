package oracle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

func wildcardFixture(t *testing.T, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "src", "compiler", "utilities.ts")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const owner = `export function getRegexFromPattern(pattern: string, useCaseSensitiveFileNames: boolean): RegExp {
    return new RegExp(pattern, useCaseSensitiveFileNames ? "" : "i");
}
`
	if err := os.WriteFile(file, []byte(owner+body), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func wildcardDirectoryPattern(depth int) string {
	const last = `(?:/(?!(?:node_modules|bower_components|jspm_packages)(?:/|$))(?:[^./][^/]*)?`
	return "^(?:(?:(?:(?:/work" + strings.Repeat("(?:/a", depth) + last + strings.Repeat(")?", depth+3) + "))$"
}

func TestWildcardRegExpAgreement(t *testing.T) {
	path := wildcardFixture(t, fmt.Sprintf(`
console.log(String(getRegexFromPattern(%s, false).test("/work")));
console.log(String(getRegexFromPattern("(^(?:/work/A)$)$", false).test("/work/A")));
`, strconv.Quote(wildcardDirectoryPattern(2000))))
	truth := onNode(t, path)
	if truth.exitCode != 0 || string(truth.stdout) != "true\ntrue\n" {
		t.Fatalf("Node: %+v", truth)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]run{"native": releasedUncached(t, program), "js": onJavaScriptBackend(t, program)} {
		if diff := disagreement(truth, got); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
	}
}

func TestWildcardRegExpProbePatterns(t *testing.T) {
	data, err := os.ReadFile("testdata/regexp_wildcard/patterns.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Pattern string
		Paths   []string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	for _, row := range cases {
		for _, input := range row.Paths {
			for _, sensitive := range []bool{true, false} {
				fmt.Fprintf(&body, "console.log(String(getRegexFromPattern(%s, %t).test(%s)));\n",
					strconv.Quote(row.Pattern), sensitive, strconv.Quote(input))
			}
		}
	}
	path := wildcardFixture(t, body.String())
	truth := onNode(t, path)
	if truth.exitCode != 0 {
		t.Fatalf("Node: exit %d, %s", truth.exitCode, truth.stderr)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]run{"native": releasedUncached(t, program), "js": onJavaScriptBackend(t, program)} {
		if diff := disagreement(truth, got); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
	}
}

func TestWildcardRegExpStop(t *testing.T) {
	for _, row := range []struct{ name, pattern string }{
		{"backreference", `a\1`}, {"named-group", `(?<name>a)`}, {"unicode-escape", `\u0061`},
		{"counted-quantifier", `a{2}`}, {"lookbehind", `(?<=a)b`},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := wildcardFixture(t, fmt.Sprintf("console.log(\"before\");\nconsole.log(String(getRegexFromPattern(%s, true).test(\"a\")));\n", strconv.Quote(row.pattern)))
			truth := onNode(t, path)
			if truth.exitCode != 0 || !strings.HasPrefix(string(truth.stdout), "before\n") {
				t.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, err := lowered(t, path)
			if err != nil {
				t.Fatal(err)
			}
			for name, got := range map[string]run{"native": releasedUncached(t, program), "js": onJavaScriptBackend(t, program)} {
				if got.exitCode != 70 || string(got.stdout) != "before\n" || string(got.stderr) != "adamic: panic: "+ir.WildcardRegExpStop+"\n" {
					t.Errorf("%s: exit %d, stdout %q, stderr %q", name, got.exitCode, got.stdout, got.stderr)
				}
			}
		})
	}
}

func TestWildcardRegExpNativeDeep(t *testing.T) {
	// V8 aborts with out of memory (exit 134) when matching this producer
	// output. Test only the native answer so this never launches that Node run.
	if os.Getenv("ADAMIC_WILDCARD_DEEP") == "" {
		t.Skip("set ADAMIC_WILDCARD_DEEP=1 to check native true at 4,000 components (V8 aborts with out of memory, exit 134)")
	}
	path := wildcardFixture(t, fmt.Sprintf("console.log(String(getRegexFromPattern(%s, false).test(\"/work\")));\n", strconv.Quote(wildcardDirectoryPattern(4000))))
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	got := releasedUncached(t, program)
	if got.exitCode != 0 || string(got.stdout) != "true\n" {
		t.Fatalf("native: exit %d, stdout %q, stderr %q; V8 aborts with out of memory (exit 134)", got.exitCode, got.stdout, got.stderr)
	}
	t.Log("native matched true at 4,000 components; V8 aborts with out of memory (exit 134)")
}
