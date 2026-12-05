package native

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// splitHelperSource calls each library string helper that lowering makes as an IR function of its own, at two call
// sites of one shape. Each call site makes its own IR function, and the emitter gives every one of them the same C name
// (the key is the helper's body), so the C holds one name for two IR functions (#88qe5d7).
const splitHelperSource = `const template = { raw: ['a', 'b', 'c'] };
function charAtFirst(text: string): string { return text.charAt(0); }
function charAtSecond(text: string): string { return text.charAt(1); }
function substringFirst(text: string): string { return text.substring(1); }
function substringSecond(text: string): string { return text.substring(2); }
function substrFirst(text: string): string { return text.substr(1, 2); }
function substrSecond(text: string): string { return text.substr(0, 1); }
function rawFirst(): string { return String.raw(template, 'x', 'y'); }
function rawSecond(): string { return String.raw(template, 'p', 'q'); }
function lastIndexFirst(text: string): number { return text.lastIndexOf('b', 2); }
function lastIndexSecond(text: string): number { return text.lastIndexOf('a', 1); }
console.log(charAtFirst('abcd') + charAtSecond('abcd'));
console.log(substringFirst('abcd') + '/' + substringSecond('abcd'));
console.log(substrFirst('abcd') + '/' + substrSecond('abcd'));
console.log(rawFirst() + '/' + rawSecond());
console.log(lastIndexFirst('abcab') + '/' + lastIndexSecond('abcab'));
`

// splitHelperEntry writes splitHelperSource where a test can load it.
func splitHelperEntry(test *testing.T) string {
	test.Helper()
	entry := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(entry, []byte(splitHelperSource), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return entry
}

var (
	// An emitted function's prototype is one line ending in a semicolon and its body's first line ends in a brace, both
	// static, the name the last identifier before the parameters.
	functionPrototype = regexp.MustCompile(`(?m)^static [^\n{]*?\b(adamic_function_\w+)\([^\n]*\);$`)
	functionBody      = regexp.MustCompile(`(?m)^static [^\n]*?\b(adamic_function_\w+)\([^\n]*\) \{$`)
)

// A split build reads every static prototype as a definition and refuses a name defined twice, so the C is held to one
// prototype and one body for each emitted function name, whatever number of IR functions share it: the library string
// helpers' charAt, substring, substr and raw, and the last-index helper, each called at two sites of one shape. The
// mutant restores one prototype per IR function: the name counts and splitC both go red.
func TestLibraryHelpersCalledTwiceAreOnePrototypeAndOneBodyPerName(test *testing.T) {
	test.Parallel()
	entry := splitHelperEntry(test)
	program := namedProgram(test, entry, nil)
	code := C(program)
	prototypes, bodies := map[string]int{}, map[string]int{}
	for _, match := range functionPrototype.FindAllStringSubmatch(code, -1) {
		prototypes[match[1]]++
	}
	for _, match := range functionBody.FindAllStringSubmatch(code, -1) {
		bodies[match[1]]++
	}
	for name, count := range prototypes {
		if count != 1 || bodies[name] != 1 {
			test.Errorf("%s has %d prototypes and %d bodies, want one of each", name, count, bodies[name])
		}
	}
	for name := range bodies {
		if prototypes[name] == 0 {
			test.Errorf("%s has a body and no prototype", name)
		}
	}
	// The program is what it says it is: each helper is two IR functions under one C name.
	for _, helper := range []string{"charAt", "substring", "substr", "raw"} {
		functions, names := 0, 0
		for _, function := range program.Functions {
			if function.Name == "library_string_"+helper {
				functions++
			}
		}
		for name := range prototypes {
			if strings.HasPrefix(name, "adamic_function_library_string_"+helper+"_") {
				names++
			}
		}
		if functions != 2 || names != 1 {
			test.Errorf(
				"library_string_%s is %d IR functions under %d C names, want 2 under 1",
				helper,
				functions,
				names,
			)
		}
	}
	if _, _, splitCError := splitC(code); splitCError != nil {
		test.Fatal(splitCError)
	}
}

// The same program built split, sanitized and leak-checked prints what Node prints.
func TestSplitBuildOfLibraryHelpersCalledTwicePrintsWhatNodePrints(test *testing.T) {
	test.Parallel()
	entry := splitHelperEntry(test)
	stableProgramMatchesNode(test, entry, C(namedProgram(test, entry, nil)))
}
