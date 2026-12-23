package oracle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/internal/wasitest"
)

// wildcardBackends runs program on every backend a wildcard constructor reaches: the release and sanitized builds,
// the JavaScript backend, and wasm32-wasi when ADAMIC_ORACLE_WASI opts in, since the emitter links the runtime pattern
// compiler there too. adamic_regex_wildcard_new borrows its pattern and flags and hands back
// adamic_regex_compile_new's owned object, so a clean run must also let go of everything it made.
func wildcardBackends(test *testing.T, program *ir.Program, clean bool) map[string]run {
	test.Helper()
	backends := wildcardCompiledBackends(test, program, clean)
	backends["js"] = onJavaScriptBackend(test, program)
	return backends
}

// wildcardCompiledBackends is the backends whose pattern compiler is Adamic's own.
func wildcardCompiledBackends(test *testing.T, program *ir.Program, clean bool) map[string]run {
	test.Helper()
	backends := map[string]run{"native": releasedUncached(test, program)}
	sanitized, leaked, comparable := nativelyCheckingLeaks(test, program, clean)
	if leaked != "" {
		test.Errorf("leaks: %s", leaked)
	}
	if comparable {
		backends["sanitized"] = sanitized
	}
	if wasitest.Leg(test, "ADAMIC_ORACLE_WASI", "wildcard RegExp on wasm32-wasi") {
		backends["wasi"] = onWasi(test, native.C(program))
	}
	return backends
}

// wildcardDifference is a backend's disagreement with Node, with both runs' exit codes and output, so a leg that
// crashes or stops says how; "" when they agree.
func wildcardDifference(name string, truth, got run) string {
	difference := disagreement(truth, got)
	if difference == "" {
		return ""
	}
	clip := func(text []byte) []byte {
		if len(text) > 4096 {
			return append(text[:4096:4096], "..."...)
		}
		return text
	}
	return fmt.Sprintf(
		"%s: %s\nnode: exit %d, stdout %q, stderr %q\n%s: exit %d, stdout %q, stderr %q",
		name, difference, truth.exitCode, clip(truth.stdout), clip(truth.stderr),
		name, got.exitCode, clip(got.stdout), clip(got.stderr),
	)
}

func wildcardFixture(test *testing.T, body string) string {
	test.Helper()
	const owner = `export function getRegexFromPattern(pattern: string, useCaseSensitiveFileNames: boolean): RegExp {
    return new RegExp(pattern, useCaseSensitiveFileNames ? "" : "i");
}
`
	return writeWildcardFixture(test, "utilities.ts", owner+body)
}

func writeWildcardFixture(test *testing.T, name, source string) string {
	test.Helper()
	file := filepath.Join(test.TempDir(), "src", "compiler", name)
	if makeError := os.MkdirAll(filepath.Dir(file), 0o700); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(file, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return file
}

// wildcardSingleCall is a program that asks one directories pattern depth deep whether it matches /work.
func wildcardSingleCall(depth int) string {
	pattern := strconv.Quote(wildcardDirectoryPattern(depth))
	return fmt.Sprintf("console.log(String(getRegexFromPattern(%s, false).test(\"/work\")));\n", pattern)
}

func wildcardDirectoryPattern(depth int) string {
	const last = `(?:/(?!(?:node_modules|bower_components|jspm_packages)(?:/|$))(?:[^./][^/]*)?`
	return "^(?:(?:(?:(?:/work" + strings.Repeat("(?:/a", depth) + last + strings.Repeat(")?", depth+3) + "))$"
}

// A directories pattern nests one optional group for each path component between /work and the last. 40 is where
// wasm32 trapped while the pattern compiler recursed on the C stack, and 2,000 is deep where Node still answers.
func TestWildcardRegExpAgreement(test *testing.T) {
	test.Parallel()
	for _, depth := range []int{40, 2000} {
		test.Run(strconv.Itoa(depth), func(test *testing.T) {
			test.Parallel()
			path := wildcardFixture(test, fmt.Sprintf(`
console.log(String(getRegexFromPattern(%s, false).test("/work")));
const match = getRegexFromPattern("(^(?:/work/A)$)$", false).exec("/work/a");
if (match !== null) {
    console.log(String(match.length));
    console.log(match[0] ?? "missing full match");
    console.log(match[1] ?? "missing capture");
    console.log(String(match.index));
}
`, strconv.Quote(wildcardDirectoryPattern(depth))))
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != "true\n2\n/work/a\n/work/a\n0\n" {
				test.Fatalf("Node: %+v", truth)
			}
			program, lowerError := lowered(test, path)
			if lowerError != nil {
				test.Fatal(lowerError)
			}
			for name, got := range wildcardBackends(test, program, true) {
				if difference := wildcardDifference(name, truth, got); difference != "" {
					test.Error(difference)
				}
			}
		})
	}
}

func TestWildcardRegExpProbePatterns(test *testing.T) {
	test.Parallel()
	data, readError := os.ReadFile("testdata/regexp_wildcard/patterns.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var cases []struct {
		Pattern string
		Paths   []string
	}
	if decodeError := json.Unmarshal(data, &cases); decodeError != nil {
		test.Fatal(decodeError)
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
	path := wildcardFixture(test, body.String())
	truth := onNode(test, path)
	if truth.exitCode != 0 {
		test.Fatalf("Node: exit %d, %s", truth.exitCode, truth.stderr)
	}
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	for name, got := range wildcardBackends(test, program, true) {
		if difference := wildcardDifference(name, truth, got); difference != "" {
			test.Error(difference)
		}
	}
}

func TestWildcardRegExpStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, pattern string }{
		{"backreference", `(^(?:/work/a\1)$)$`},
		{"decimal-escape", `a\1`},
		{"named-group", `(?<name>a)`},
		{"unicode-escape", `\u0061`},
		{"counted-quantifier", `a{2}`},
		{"lookbehind", `(?<=a)b`},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path := wildcardFixture(test, fmt.Sprintf(
				"console.log(\"before\");\nconsole.log(String(getRegexFromPattern(%s, true).test(\"a\")));\n",
				strconv.Quote(row.pattern),
			))
			truth := onNode(test, path)
			if truth.exitCode != 0 || !strings.HasPrefix(string(truth.stdout), "before\n") {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, lowerError := lowered(test, path)
			if lowerError != nil {
				test.Fatal(lowerError)
			}
			for name, got := range wildcardBackends(test, program, false) {
				if got.exitCode != 70 || string(got.stdout) != "before\n" ||
					string(got.stderr) != "adamic: panic: "+ir.WildcardRegExpStop+"\n" {
					test.Errorf("%s: exit %d, stdout %q, stderr %q", name, got.exitCode, got.stdout, got.stderr)
				}
			}
		})
	}
}

func TestWildcardRegExpCommandLineProducer(test *testing.T) {
	test.Parallel()
	owner, readError := os.ReadFile("testdata/regexp_wildcard/commandLineParser.ts.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	path := writeWildcardFixture(test, "commandLineParser.ts", string(owner)+`
const directories = getWildcardDirectories({
    validatedIncludeSpecs: ["src", "IGNORED"],
    validatedExcludeSpecs: ["^(?:(?:/work/ignored))(?:$|/)"],
}, "/work", false);
console.log(Object.keys(directories).join(","));
`)
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != "/work/src\n" {
		test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	for name, got := range wildcardBackends(test, program, true) {
		if difference := wildcardDifference(name, truth, got); difference != "" {
			test.Error(difference)
		}
	}
}

func TestWildcardRegExpDeeperThanNode(test *testing.T) {
	test.Parallel()
	// The pattern compiler keeps its depth in heap frames (#vt5112a), so every compiled target matches far past where
	// Node does: V8 aborts with out of memory (exit 134) at 4,000 components, on Node and the JavaScript backend alike.
	// So the answer is pinned here rather than held to theirs.
	path := wildcardFixture(test, wildcardSingleCall(10_000))
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	for name, got := range wildcardCompiledBackends(test, program, true) {
		if got.exitCode != 0 || string(got.stdout) != "true\n" {
			test.Errorf("%s: exit %d, stdout %q, stderr %q", name, got.exitCode, got.stdout, got.stderr)
		}
	}
}

// Paths beyond ASCII, as Compiler asked before accepting the claim (#1vng84t). Without u, V8 reads a pattern by UTF-16
// code unit, so tsc's ? ([^./] first in a component, [^/] after) is one unit and a name outside the BMP needs two,
// while * takes any number. Under i without u, V8 folds by ES Canonicalize: simple uppercase only, never a multi-unit
// fold (ß and SS), never a non-ASCII unit to an ASCII one (ı and I, K and the Kelvin sign), so the final sigma and Σ
// and σ share their uppercase and match. Each pattern is what getSubPatternFromSpec writes for a spec under /work,
// every non-word unit escaped one UTF-16 unit at a time, and each row's answer is pinned as Node gives it, as well as
// held to Node on every target.
func TestWildcardRegExpNonAscii(test *testing.T) {
	test.Parallel()
	const guard = `(?!(?:node_modules|bower_components|jspm_packages)(?:/|$))`
	const star = `(?:[^./](?:[^./]|(?:\\.(?!min\\.js$))?)*)?`
	rows := []struct {
		name, pattern string
		sensitive     bool
		input         string
		want          bool
	}{
		// The patterns and inputs are JavaScript string literal text, so a surrogate is written as its escape.
		{"question-astral", `"^/work/src/` + guard + `[^./]\\.ts$"`, true, `"/work/src/😀.ts"`, false},
		{"question-bmp", `"^/work/src/` + guard + `[^./]\\.ts$"`, true, `"/work/src/é.ts"`, true},
		{"two-questions-astral", `"^/work/src/` + guard + `[^./][^/]\\.ts$"`, true, `"/work/src/😀.ts"`, true},
		{"star-astral", `"^/work/src/` + guard + star + `\\.ts$"`, true, `"/work/src/😀.ts"`, true},
		{"star-astral-inside", `"^/work/src/` + guard + star + `\\.ts$"`, false, `"/work/src/A😀b.ts"`, true},
		{"escaped-astral", `"^/work/\\\uD83D\\\uDE00\\.ts$"`, true, `"/work/😀.ts"`, true},
		{"e-acute-folds", `"^/work/\\é\\.ts$"`, false, `"/work/É.ts"`, true},
		{"e-acute-sensitive", `"^/work/\\é\\.ts$"`, true, `"/work/É.ts"`, false},
		{"sharp-s-not-ss", `"^/work/\\ß\\.ts$"`, false, `"/work/SS.ts"`, false},
		{"sharp-s-not-capital", `"^/work/\\ß\\.ts$"`, false, `"/work/ẞ.ts"`, false},
		{"sharp-s-itself", `"^/work/\\ß\\.ts$"`, false, `"/work/ß.ts"`, true},
		{"dotted-capital-not-i", `"^/work/\\İ\\.ts$"`, false, `"/work/i.ts"`, false},
		{"i-not-dotted-capital", `"^/work/i\\.ts$"`, false, `"/work/İ.ts"`, false},
		{"i-not-dotless", `"^/work/i\\.ts$"`, false, `"/work/ı.ts"`, false},
		{"capital-i-not-dotless", `"^/work/I\\.ts$"`, false, `"/work/ı.ts"`, false},
		{"i-folds-capital", `"^/work/i\\.ts$"`, false, `"/work/I.ts"`, true},
		{"final-sigma-capital", `"^/work/\\ς\\.ts$"`, false, `"/work/Σ.ts"`, true},
		{"final-sigma-small", `"^/work/\\ς\\.ts$"`, false, `"/work/σ.ts"`, true},
		{"k-not-kelvin", `"^/work/k\\.ts$"`, false, `"/work/K.ts"`, false},
		{"kelvin-not-k", `"^/work/\\K\\.ts$"`, false, `"/work/k.ts"`, false},
	}
	var body strings.Builder
	var want strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&body, "console.log(%q + \": \" + String(getRegexFromPattern(%s, %t).test(%s)));\n",
			row.name, row.pattern, row.sensitive, row.input)
		fmt.Fprintf(&want, "%s: %t\n", row.name, row.want)
	}
	path := wildcardFixture(test, body.String())
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != want.String() {
		test.Fatalf("Node: exit %d, stderr %q\ngot:\n%s\nwant:\n%s",
			truth.exitCode, truth.stderr, truth.stdout, want.String())
	}
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	for name, got := range wildcardBackends(test, program, true) {
		if difference := wildcardDifference(name, truth, got); difference != "" {
			test.Error(difference)
		}
	}
}
