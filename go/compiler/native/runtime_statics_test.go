package native

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Reads: go/compiler/native_runtime/c/*
var runtimeStaticsDirectory = flag.String(
	"runtime-statics-directory",
	"../native_runtime/c",
	"runtime source directory for inventory review",
)

var listRuntimeStatics = flag.Bool("runtime-statics-list", false, "print the runtime storage inventory")

// Scan source rather than preprocessed C: inactive target and feature branches must
// be audited too. Comments, strings and directives cannot introduce declarations.
var cStorageTokens = regexp.MustCompile(
	`(?s)/\*.*?\*/|//[^\n]*|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[A-Za-z_][A-Za-z_0-9]*|[0-9]+|[^\s]`,
)

type runtimeStatic struct {
	file, name  string
	line        int
	declaration string
}
type storageToken struct {
	text string
	line int
}

func runtimeStorage(file, source string) []runtimeStatic {
	var tokens []storageToken
	previous, line := 0, 1
	for _, match := range cStorageTokens.FindAllStringIndex(source, -1) {
		text := source[match[0]:match[1]]
		if strings.HasPrefix(text, "//") || strings.HasPrefix(text, "/*") {
			continue
		}
		line += strings.Count(source[previous:match[0]], "\n")
		previous = match[0]
		tokens = append(tokens, storageToken{text, line})
	}
	// Remove complete preprocessor lines, including continuation lines.
	lines := strings.Split(source, "\n")
	directives := map[int]bool{}
	continued := false
	for index, line := range lines {
		if continued || strings.HasPrefix(strings.TrimSpace(line), "#") {
			directives[index+1] = true
			continued = strings.HasSuffix(strings.TrimSpace(line), "\\")
		}
	}
	filtered := tokens[:0]
	for _, token := range tokens {
		if !directives[token.line] {
			filtered = append(filtered, token)
		}
	}
	tokens = filtered
	var found []runtimeStatic
	depth, start := 0, 0
	for index := 0; index < len(tokens); index++ {
		text := tokens[index].text
		if depth == 0 && index == start && text == "typedef" {
			end, nested := index, 0
			for ; end < len(tokens); end++ {
				if tokens[end].text == "{" {
					nested++
				}
				if tokens[end].text == "}" {
					nested--
				}
				if tokens[end].text == ";" && nested == 0 {
					break
				}
			}
			if text == "typedef" {
				index = end
				start = index + 1
				continue
			}
		}
		if text == "static" || (depth == 0 && index == start) {
			end, parens, brackets, braces := index, 0, 0, 0
			initialized, function := false, false
			aggregate, aggregateEnd := false, -1
			for ; end < len(tokens); end++ {
				next := tokens[end].text
				if next == "(" && parens == 0 && braces == 0 && end > index && tokens[end-1].text != "_Atomic" {
					aggregate = false
				}
				if !initialized && parens == 0 && (next == "struct" || next == "enum" || next == "union") {
					aggregate = true
				}
				if next == "=" && parens == 0 && brackets == 0 && braces == 0 {
					initialized = true
				}
				if next == "{" && parens == 0 && brackets == 0 && braces == 0 && !initialized && !aggregate {
					function = true
					break
				}
				if next == ";" && parens == 0 && brackets == 0 && braces == 0 {
					break
				}
				switch next {
				case "(":
					parens++
				case ")":
					parens--
				case "[":
					brackets++
				case "]":
					brackets--
				case "{":
					braces++
				case "}":
					braces--
					if aggregate && braces == 0 && !initialized {
						aggregateEnd = end
					}
				}
			}
			if end < len(tokens) && !function {
				declaration := tokens[index:end]
				if aggregateEnd >= 0 {
					if aggregateEnd+1 == end {
						index = end
						start = index + 1
						continue
					}
					declaration = append(
						[]storageToken{{text: "int", line: tokens[index].line}},
						tokens[aggregateEnd+1:end]...,
					)
				}
				found = append(found, storageDeclarators(file, declaration)...)
				index = end
				start = index + 1
				continue
			}
		}
		switch text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				start = index + 1
			}
		case ";":
			start = index + 1
		}
	}
	return found
}

var cStorageIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)

// storageQualifierGroups are the keywords whose parenthesized group says how a declaration is stored,
// never that it declares a function, so the prototype test below must not read their parenthesis.
var storageQualifierGroups = map[string]bool{
	"_Alignas":      true,
	"alignas":       true,
	"__attribute__": true,
	"__declspec":    true,
}

// withoutStorageGroups is a declarator's tokens with each qualifier's group and each array bound's
// contents dropped, so `static _Alignas(adamic_object) unsigned char storage[sizeof(adamic_object)];`
// reads as `static unsigned char storage[];` (#w74fjtz). A parenthesis left after this is a function's
// parameter list or a function pointer's declarator, which the prototype test is about.
func withoutStorageGroups(head []storageToken) []storageToken {
	kept := []storageToken{}
	for index := 0; index < len(head); index++ {
		if storageQualifierGroups[head[index].text] && index+1 < len(head) && head[index+1].text == "(" {
			depth := 0
			for index++; index < len(head); index++ {
				if head[index].text == "(" {
					depth++
				} else if head[index].text == ")" {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			continue
		}
		kept = append(kept, head[index])
		if head[index].text != "[" {
			continue
		}
		// The bound's contents go; its closing bracket stays, so the name test still stops at "[".
		for depth := 1; index+1 < len(head); {
			index++
			if head[index].text == "[" {
				depth++
			} else if head[index].text == "]" {
				depth--
				if depth == 0 {
					kept = append(kept, head[index])
					break
				}
			}
		}
	}
	return kept
}

func storageDeclarators(file string, declaration []storageToken) []runtimeStatic {
	if len(declaration) == 0 {
		return nil
	}
	for _, token := range declaration {
		if token.text == "typedef" {
			return nil
		}
	}
	var parts [][]storageToken
	start, depth := 0, 0
	for index, token := range declaration {
		switch token.text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
		case ",":
			if depth == 0 {
				parts = append(parts, declaration[start:index])
				start = index + 1
			}
		}
	}
	parts = append(parts, declaration[start:])
	var result []runtimeStatic
	baseConst := false
	for partIndex, part := range parts {
		end := len(part)
		for index, token := range part {
			if token.text == "=" {
				end = index
				break
			}
		}
		head := withoutStorageGroups(part[:end])
		if len(head) == 0 {
			continue
		}
		// Ordinary function prototypes have no storage. Function pointers do.
		for index, token := range head {
			if token.text == "(" &&
				index > 0 &&
				head[index-1].text != "_Atomic" &&
				head[index-1].text != "__attribute__" {
				if index+1 >= len(head) || head[index+1].text != "*" {
					return nil
				}
				break
			}
		}
		functionPointer := false
		for index := 0; index+1 < len(head); index++ {
			if head[index].text == "(" && head[index+1].text == "*" {
				functionPointer = true
			}
		}
		if !functionPointer {
			for index, token := range head {
				if token.text == "(" &&
					index > 0 &&
					head[index-1].text != "_Atomic" &&
					head[index-1].text != "__attribute__" {
					return nil
				}
			}
		}
		nameIndex, lastStar := -1, -1
		for index, token := range head {
			if token.text == "*" {
				lastStar = index
			}
			if token.text == "[" || (functionPointer && token.text == ")") {
				break
			}
			if cStorageIdentifier.MatchString(token.text) &&
				token.text != "const" &&
				token.text != "volatile" &&
				token.text != "restrict" {
				nameIndex = index
			}
		}
		if nameIndex < 0 {
			continue
		}
		if partIndex == 0 {
			for _, token := range head[:nameIndex] {
				if token.text == "*" {
					break
				}
				if token.text == "const" {
					baseConst = true
				}
			}
		}
		immutable := baseConst
		if lastStar >= 0 {
			immutable = false
			for _, token := range head[lastStar+1 : nameIndex] {
				if token.text == "const" {
					immutable = true
				}
			}
		}
		if immutable {
			continue
		}
		var words []string
		for _, token := range declaration {
			words = append(words, token.text)
		}
		result = append(
			result,
			runtimeStatic{file, head[nameIndex].text, head[nameIndex].line, strings.Join(words, " ")},
		)
	}
	return result
}

func TestRuntimeStaticsAreListed(test *testing.T) {
	test.Parallel()
	files, globError := filepath.Glob(filepath.Join(*runtimeStaticsDirectory, "*"))
	if globError != nil {
		test.Fatal(globError)
	}
	table, readError := os.ReadFile("testdata/runtime-statics/storage.txt")
	if readError != nil && !*listRuntimeStatics {
		test.Fatal(readError)
	}
	for _, file := range files {
		if filepath.Ext(file) != ".c" && filepath.Ext(file) != ".h" {
			continue
		}
		if !*listRuntimeStatics && !strings.Contains(string(table), "`runtime-file:"+filepath.Base(file)+"`") {
			test.Errorf(
				"%s:1: unaudited runtime file; review its storage in testdata/runtime-statics/storage.txt",
				file,
			)
		}
		source, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		occurrences := map[string]int{}
		for _, variable := range runtimeStorage(filepath.Base(file), string(source)) {
			occurrences[variable.name]++
			key := fmt.Sprintf("%s:%s:%d", variable.file, variable.name, occurrences[variable.name])
			if *listRuntimeStatics {
				if _, printError := fmt.Printf(
					"%s\t%d\t%s\n",
					key,
					variable.line,
					variable.declaration,
				); printError != nil {
					test.Fatal(printError)
				}
				continue
			}
			if !strings.Contains(string(table), "`"+key+"`") {
				test.Errorf(
					"%s:%d: unlisted mutable storage %s; audit it in testdata/runtime-statics/storage.txt",
					file,
					variable.line,
					variable.name,
				)
			}
		}
	}
}

func TestRuntimeStaticsStorageScanner(test *testing.T) {
	test.Parallel()
	source := `// static int ignored;
#define HIDDEN static int hidden;
static const char message[] = "static int ignored;";
static const char *pointer;
static char *const fixed = 0;
int global;
static int first, second;
void work(void) { static int local; int automatic; }
static int function(void);
static int (*callback)(void);
typedef struct fields { int field; } fields;
void prototype(void (*argument)(void));
static int array[2] = {1, 2};
struct pair { int field; } record;
void more(void) { static struct { int field; } local_record; }
static int *const fixed_pointer = 0, scalar;
static struct pair *maker(void) { static int nested; return 0; }
static _Alignas(16) unsigned char aligned[64];
static unsigned char sized[sizeof(struct pair) + 4];
static __attribute__((aligned(8))) int attributed;
static int marked __attribute__((unused));
static _Alignas(8) int aligned_function(void);
static int bounded_function(int argument[sizeof(long)]);
static __attribute__((unused)) int attributed_function(void);`
	var names []string
	for _, variable := range runtimeStorage("probe.c", source) {
		names = append(names, variable.name)
	}
	// The last seven lines are #w74fjtz's: an alignment, a sizeof in a bound and an attribute on either
	// side of the name are storage, and the same spellings on a prototype aren't. Read every parenthesis
	// before the name as a parameter list again, and aligned, sized, attributed and marked drop out.
	if got := strings.Join(
		names,
		",",
	); got != "pointer,global,first,second,local,callback,array,record,"+
		"local_record,scalar,nested,aligned,sized,attributed,marked" {
		test.Fatalf("storage inventory = %s", got)
	}
}
