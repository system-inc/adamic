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

// The runtime pattern compiler recurses once per nested group, so how deep a directories pattern each target holds is
// its stack's (Runtime's ruling on #vt5112a, Nov 30): a target agrees with Node in the gate only as deep as it holds.
// Depth here is wildcardDirectoryPattern's, the path components between /work and the last, each one optional group.
// Measured at 590a9aab: the sanitized build holds 1,500 and not 2,000 (J-7w4bmm4), and the release build every depth
// to 4,000. Measured at 777ecdfe, with wasm32's 128 KiB stack linked below its data (#e0mcpzy): wasm32 holds
// TestWildcardRegExpAgreement's program to 39 and traps at 40 (J-marqdj6). The line moves with the frames under the
// call, since a program that calls getRegexFromPattern once, where clang inlines it, holds 40 and traps at 41, so the
// gate runs wasm32 a step inside its line.
const (
	wildcardWASIDepth      = 38
	wildcardSanitizedDepth = 1500
)

// wildcardBackends runs program on every backend a wildcard constructor reaches whose stack holds a pattern depth
// deep: the release build always; the sanitized build and the JavaScript backend to wildcardSanitizedDepth; and
// wasm32-wasi to wildcardWASIDepth, when ADAMIC_ORACLE_WASI opts in, since the emitter links the runtime pattern compiler
// there too. adamic_regex_wildcard_new borrows its pattern and flags and hands back adamic_regex_compile_new's owned
// object, so a clean run must also let go of everything it made.
func wildcardBackends(test *testing.T, program *ir.Program, clean bool, depth int) map[string]run {
	test.Helper()
	backends := map[string]run{"native": releasedUncached(test, program)}
	if depth > wildcardSanitizedDepth {
		return backends
	}
	sanitized, leaked, comparable := nativelyCheckingLeaks(test, program, clean)
	if leaked != "" {
		test.Errorf("leaks: %s", leaked)
	}
	if comparable {
		backends["sanitized"] = sanitized
	}
	backends["js"] = onJavaScriptBackend(test, program)
	if depth <= wildcardWASIDepth && wasitest.Leg(test, "ADAMIC_ORACLE_WASI", "wildcard RegExp on wasm32-wasi") {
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
	return fmt.Sprintf("%s: %s\nnode: exit %d, stdout %q, stderr %q\n%s: exit %d, stdout %q, stderr %q", name, difference,
		truth.exitCode, clip(truth.stdout), clip(truth.stderr), name, got.exitCode, clip(got.stdout), clip(got.stderr))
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
	if makeError := os.MkdirAll(filepath.Dir(file), 0700); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(file, []byte(source), 0600); writeError != nil {
		test.Fatal(writeError)
	}
	return file
}

func wildcardDirectoryPattern(depth int) string {
	const last = `(?:/(?!(?:node_modules|bower_components|jspm_packages)(?:/|$))(?:[^./][^/]*)?`
	return "^(?:(?:(?:(?:/work" + strings.Repeat("(?:/a", depth) + last + strings.Repeat(")?", depth+3) + "))$"
}

// Each row is held on every target as deep as it holds (wildcardBackends): a step inside what wasm32 holds, the deepest
// the sanitized build holds, and 2,000, the deepest Node itself answers in the gate, on the release build alone.
func TestWildcardRegExpAgreement(test *testing.T) {
	test.Parallel()
	for _, depth := range []int{wildcardWASIDepth, wildcardSanitizedDepth, 2000} {
		test.Run(strconv.Itoa(depth), func(test *testing.T) {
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
			for name, got := range wildcardBackends(test, program, true, depth) {
				if difference := wildcardDifference(name, truth, got); difference != "" {
					test.Error(difference)
				}
			}
		})
	}
}

// Past its stack, wasm32 traps, loudly: a nonzero exit and a trap message, never Node's true and never a hang (Runtime's
// ruling on #vt5112a, Nov 30). Node answers true here, so this pins a ruled divergence, a resource limit of one target
// that announces itself. It holds because wasm32's stack sits below its data (-Wl,--stack-first, #e0mcpzy): with the
// stack above the data, as at 590a9aab, an overflow wrote into the statics and this depth hung until the deadline.
func TestWildcardRegExpWASIStackTrap(test *testing.T) {
	test.Parallel()
	wasitest.Require(test, "ADAMIC_ORACLE_WASI")
	const depth = 100
	path := wildcardFixture(test, fmt.Sprintf("console.log(String(getRegexFromPattern(%s, false).test(\"/work\")));\n", strconv.Quote(wildcardDirectoryPattern(depth))))
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	got := onWasi(test, native.C(program))
	if got.exitCode <= 0 || len(got.stdout) != 0 || !strings.Contains(string(got.stderr), "RuntimeError: ") {
		test.Fatalf("wasm32 at depth %d: exit %d, stdout %q, stderr %q; want a trap: a positive exit, no output, and a RuntimeError", depth, got.exitCode, got.stdout, got.stderr)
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
	for name, got := range wildcardBackends(test, program, true, 0) {
		if difference := wildcardDifference(name, truth, got); difference != "" {
			test.Error(difference)
		}
	}
}

func TestWildcardRegExpStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, pattern string }{
		{"backreference", `(^(?:/work/a\1)$)$`}, {"decimal-escape", `a\1`}, {"named-group", `(?<name>a)`}, {"unicode-escape", `\u0061`},
		{"counted-quantifier", `a{2}`}, {"lookbehind", `(?<=a)b`},
	} {
		test.Run(row.name, func(test *testing.T) {
			path := wildcardFixture(test, fmt.Sprintf("console.log(\"before\");\nconsole.log(String(getRegexFromPattern(%s, true).test(\"a\")));\n", strconv.Quote(row.pattern)))
			truth := onNode(test, path)
			if truth.exitCode != 0 || !strings.HasPrefix(string(truth.stdout), "before\n") {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, lowerError := lowered(test, path)
			if lowerError != nil {
				test.Fatal(lowerError)
			}
			for name, got := range wildcardBackends(test, program, false, 0) {
				if got.exitCode != 70 || string(got.stdout) != "before\n" || string(got.stderr) != "adamic: panic: "+ir.WildcardRegExpStop+"\n" {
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
	for name, got := range wildcardBackends(test, program, true, 0) {
		if difference := wildcardDifference(name, truth, got); difference != "" {
			test.Error(difference)
		}
	}
}

func TestWildcardRegExpNativeDeep(test *testing.T) {
	test.Parallel()
	// V8 aborts with out of memory (exit 134) when matching this producer output. Test only the release build's answer,
	// so this never launches that Node run; the sanitized build and wasm32 overflow their stacks well before it
	// (wildcardBackends).
	if os.Getenv("ADAMIC_WILDCARD_DEEP") == "" {
		test.Skip("set ADAMIC_WILDCARD_DEEP=1 to check native true at 4,000 components (V8 aborts with out of memory, exit 134)")
	}
	path := wildcardFixture(test, fmt.Sprintf("console.log(String(getRegexFromPattern(%s, false).test(\"/work\")));\n", strconv.Quote(wildcardDirectoryPattern(4000))))
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	got := releasedUncached(test, program)
	if got.exitCode != 0 || string(got.stdout) != "true\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; V8 aborts with out of memory (exit 134)", got.exitCode, got.stdout, got.stderr)
	}
	test.Log("native matched true at 4,000 components; V8 aborts with out of memory (exit 134)")
}

// Paths beyond ASCII, as Compiler asked before accepting the claim (#1vng84t). Without u, V8 reads a pattern by UTF-16
// code unit, so tsc's ? ([^./] first in a component, [^/] after) is one unit and a name outside the BMP needs two, while
// * takes any number. Under i without u, V8 folds by ES Canonicalize: simple uppercase only, never a multi-unit
// fold (ß and SS), never a non-ASCII unit to an ASCII one (ı and I, K and the Kelvin sign), so the final sigma and Σ
// and σ share their uppercase and match. Each pattern is what getSubPatternFromSpec writes for a spec under /work, every
// non-word unit escaped one UTF-16 unit at a time, and each row's answer is pinned as Node gives it, as well as held to
// Node on every target.
func TestWildcardRegExpNonASCII(test *testing.T) {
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
	var body, want strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&body, "console.log(%q + \": \" + String(getRegexFromPattern(%s, %t).test(%s)));\n", row.name, row.pattern, row.sensitive, row.input)
		fmt.Fprintf(&want, "%s: %t\n", row.name, row.want)
	}
	path := wildcardFixture(test, body.String())
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != want.String() {
		test.Fatalf("Node: exit %d, stderr %q\ngot:\n%s\nwant:\n%s", truth.exitCode, truth.stderr, truth.stdout, want.String())
	}
	program, lowerError := lowered(test, path)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	for name, got := range wildcardBackends(test, program, true, 0) {
		if difference := wildcardDifference(name, truth, got); difference != "" {
			test.Error(difference)
		}
	}
}
