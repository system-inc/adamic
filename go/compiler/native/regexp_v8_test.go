package native

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf16"

	regex "github.com/system-inc/adamic/go/internal/regexp"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Every refusal is counted explicitly. The Go reference still runs the entire
// corpus, while production emits neither backend for these known V8 shapes.
func regexCompatibleCases(test *testing.T, cases []regexCase) []regexCase {
	test.Helper()
	programs := map[string]error{}
	var accepted []regexCase
	refused := 0
	for _, regexCase := range cases {
		flags := regexCase.Flags
		if !strings.Contains(flags, "d") {
			flags += "d"
		}
		key := regexCase.Pattern + flags + fmt.Sprint(regexCase.PatternUnits)
		compatibilityError, seen := programs[key]
		if !seen {
			var program *regex.Program
			if regexCase.PatternUnits != nil {
				program, compatibilityError = regex.CompileUtf16(regexCase.PatternUnits, flags)
			} else {
				program, compatibilityError = regex.Compile(regexCase.Pattern, flags)
			}
			if compatibilityError != nil {
				test.Fatal(compatibilityError)
			}
			compatibilityError = program.NativeCompatibility()
			programs[key] = compatibilityError
			if compatibilityError != nil {
				var divergence *regex.V8DivergenceError
				if !errors.As(compatibilityError, &divergence) {
					test.Fatal(compatibilityError)
				}
				test.Logf(
					"REFUSED pattern=%q units=%v flags=%q: %v",
					regexCase.Pattern,
					regexCase.PatternUnits,
					flags,
					compatibilityError,
				)
			}
		}
		if compatibilityError != nil {
			refused++
			continue
		}
		accepted = append(accepted, regexCase)
	}
	test.Logf("compatibility totals: %d cases, %d accepted, %d explicitly refused", len(cases), len(accepted), refused)
	return accepted
}

func runRegExpBytecodeV8NodeUnit(test *testing.T, shard int, wasmOnly bool) {
	test.Helper()
	if wasmOnly && os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1 to run wasm32 regex witnesses")
	}
	var cases []regexCase
	for _, pattern := range []string{
		`\B`,
		`\b`,
		`(?!\W)`,
		`(?=\W)`,
		`(?!.)`,
		`(?<!.)`,
		`(?:)`,
		`\B(a?)`,
		`\B.`,
		`(?!\W).`,
		`(?=\B)`,
	} {
		for _, flags := range []string{"g", "y", "gu", "yu", "giu", "yiu", "gv", "yv"} {
			for _, input := range []string{"a🌍b", "🌍", " 🌍 ", "ab", ""} {
				for index := uint64(0); index < 6; index++ {
					cases = append(
						cases,
						regexCase{Pattern: pattern, Flags: flags, Input: utf16.Encode([]rune(input)), LastIndex: index},
					)
				}
			}
		}
	}
	for _, row := range [][3]string{
		{`a{18446744073709551616}`, "", "aaa"}, {`a{0,18446744073709551616}`, "", "aaa"},
		{`[\q{AB}]`, "iv", "ab"}, {`[\q{ab}]`, "iv", "AB"}, {`[\q{Ss}]`, "iv", "sſ"},
		{`[a\q{a}]`, "iv", "A"}, {`[\q{12}]`, "iv", "12"},
		{`(?i:a)b`, "v", "AB"}, {`(?i:a)(?:[b])`, "v", "AB"},
		{`(?i:a)[0-9]`, "v", "A1"}, {`(?i:a)[b]`, "u", "aB"},
		{`(?i:^)[\w\W]`, "u", "K"}, {`(?-i:^)[\w\W]`, "iu", "ſ"},
		{`(?s:a).`, "", "a\n"}, {`(?-s:a).`, "s", "a\n"},
		{`(?m:)^a`, "", "\na"}, {`(?-m:)^a`, "m", "\na"},
		{`(?-i:^)[\q{AB}]`, "iv", "ab"}, {`(?i:a)\w`, "", "aK"},
		{`[[\q{ab|a|}]--[\q{}]]`, "v", "a"}, {`[\q{ab|}]`, "v", "a"},
	} {
		cases = append(cases, regexCase{Pattern: row[0], Flags: row[1], Input: utf16.Encode([]rune(row[2]))})
	}
	var selected []regexCase
	for index, regexCase := range cases {
		if index%4 == shard {
			selected = append(selected, regexCase)
		}
	}
	cases = selected
	data, encodeError := json.Marshal(cases)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	command := exec.CommandContext(
		test.Context(),
		"node",
		"-e",
		`if(!process.version.startsWith('v24.'))throw Error('Node 24 required');const cases=JSON.parse(require('fs').readFileSync(0,'utf8'));for(const c of cases){const r=new RegExp(c.pattern,c.flags+'d');r.lastIndex=c.lastIndex;const m=r.exec(String.fromCharCode(...c.input));c.expected={captures:m?Array.from(m.indices,x=>x??null):null,lastIndex:r.lastIndex,groups:m?.indices.groups??null};}process.stdout.write(JSON.stringify(cases));`,
	)
	command.Stdin = bytes.NewReader(data)
	output, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if captureError != nil || len(stderr) != 0 {
		test.Fatalf("Node: %v\n%s%s", captureError, output, stderr)
	}
	if decodeError := json.Unmarshal(output, &cases); decodeError != nil {
		test.Fatal(decodeError)
	}
	runRegexCasesForTarget(test, cases, wasmOnly)
}

func TestRegExpV8NativeShard0(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 0, false)
}

func TestRegExpV8NativeShard1(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 1, false)
}

func TestRegExpV8NativeShard2(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 2, false)
}

func TestRegExpV8NativeShard3(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 3, false)
}

func TestRegExpV8WasmShard0(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 0, true)
}

func TestRegExpV8WasmShard1(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 1, true)
}

func TestRegExpV8WasmShard2(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 2, true)
}

func TestRegExpV8WasmShard3(test *testing.T) {
	test.Parallel()
	runRegExpBytecodeV8NodeUnit(test, 3, true)
}
