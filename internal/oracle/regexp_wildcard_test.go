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
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/wasitest"
)

// wildcardBackends runs program on every backend a wildcard constructor reaches: the release build, the sanitized
// build, the JavaScript backend, and wasm32-wasi when ADAMIC_ORACLE_WASI opts in, since the emitter links the runtime
// pattern compiler there too. adamic_regex_wildcard_new borrows its pattern and flags and hands back
// adamic_regex_compile_new's owned object, so a clean run must also let go of everything it made.
func wildcardBackends(t *testing.T, program *ir.Program, clean bool) map[string]run {
	t.Helper()
	sanitized, leaked, comparable := nativelyCheckingLeaks(t, program, clean)
	if leaked != "" {
		t.Errorf("leaks: %s", leaked)
	}
	backends := map[string]run{"native": releasedUncached(t, program), "js": onJavaScriptBackend(t, program)}
	if comparable {
		backends["sanitized"] = sanitized
	}
	if wasitest.Leg(t, "ADAMIC_ORACLE_WASI", "wildcard RegExp on wasm32-wasi") {
		backends["wasi"] = onWASI(t, native.C(program))
	}
	return backends
}

func wildcardFixture(t *testing.T, body string) string {
	t.Helper()
	const owner = `export function getRegexFromPattern(pattern: string, useCaseSensitiveFileNames: boolean): RegExp {
    return new RegExp(pattern, useCaseSensitiveFileNames ? "" : "i");
}
`
	return writeWildcardFixture(t, "utilities.ts", owner+body)
}

func writeWildcardFixture(t *testing.T, name, source string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "src", "compiler", name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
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
const match = getRegexFromPattern("(^(?:/work/A)$)$", false).exec("/work/a");
if (match !== null) {
    console.log(String(match.length));
    console.log(match[0] ?? "missing full match");
    console.log(match[1] ?? "missing capture");
    console.log(String(match.index));
}
`, strconv.Quote(wildcardDirectoryPattern(2000))))
	truth := onNode(t, path)
	if truth.exitCode != 0 || string(truth.stdout) != "true\n2\n/work/a\n/work/a\n0\n" {
		t.Fatalf("Node: %+v", truth)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range wildcardBackends(t, program, true) {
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
	for name, got := range wildcardBackends(t, program, true) {
		if diff := disagreement(truth, got); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
	}
}

func TestWildcardRegExpStop(t *testing.T) {
	for _, row := range []struct{ name, pattern string }{
		{"backreference", `(^(?:/work/a\1)$)$`}, {"decimal-escape", `a\1`}, {"named-group", `(?<name>a)`}, {"unicode-escape", `\u0061`},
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
			for name, got := range wildcardBackends(t, program, false) {
				if got.exitCode != 70 || string(got.stdout) != "before\n" || string(got.stderr) != "adamic: panic: "+ir.WildcardRegExpStop+"\n" {
					t.Errorf("%s: exit %d, stdout %q, stderr %q", name, got.exitCode, got.stdout, got.stderr)
				}
			}
		})
	}
}

func TestWildcardRegExpCommandLineProducer(t *testing.T) {
	owner, err := os.ReadFile("testdata/regexp_wildcard/commandLineParser.ts")
	if err != nil {
		t.Fatal(err)
	}
	path := writeWildcardFixture(t, "commandLineParser.ts", string(owner)+`
const directories = getWildcardDirectories({
    validatedIncludeSpecs: ["src", "IGNORED"],
    validatedExcludeSpecs: ["^(?:(?:/work/ignored))(?:$|/)"],
}, "/work", false);
console.log(Object.keys(directories).join(","));
`)
	truth := onNode(t, path)
	if truth.exitCode != 0 || string(truth.stdout) != "/work/src\n" {
		t.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range wildcardBackends(t, program, true) {
		if diff := disagreement(truth, got); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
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
