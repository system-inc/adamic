package native

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// hostShapeEntrances are the runtime's entrances by which a name or a key reaches a value viewed as
// unknown: an in test, the read it narrows and a run-time key read (Adamic's ruling on #ey7aysy at
// 23:03Z). Each must test the host predicate before a slot is consulted, every adamic_has_ or
// adamic_dynamic_ function a runtime header declares must be one of them, so a fourth reader of a
// value's slots by name fails here until it's guarded and listed, and the emitter must call each.
var hostShapeEntrances = []string{"adamic_has_property", "adamic_dynamic_property", "adamic_dynamic_property_keyed"}

var entranceDeclaration = regexp.MustCompile(`\b(adamic_(?:has|dynamic)_\w*)\s*\(`)

// entranceProblems holds union.c, the runtime's headers and the emitter to hostShapeEntrances.
func entranceProblems(union string, headers map[string]string, emitter string) []string {
	var problems []string
	tokens, cTokensError := cTokens(strings.ReplaceAll(union, "\\\n", "  "))
	if cTokensError != nil {
		return []string{"union.c: " + cTokensError.Error()}
	}
	guarded := map[string]bool{}
	depth, scope := 0, ""
	for index, current := range tokens {
		switch current.text {
		case "{":
			if depth == 0 {
				scope = braceScope(tokens, index)
			}
			depth++
		case "}":
			depth--
			if depth == 0 {
				scope = ""
			}
		case "host_stop", "host_object":
			if depth > 0 && index+1 < len(tokens) && tokens[index+1].text == "(" {
				guarded[scope] = true
			}
		}
	}
	for _, entrance := range hostShapeEntrances {
		if !guarded[entrance] {
			problems = append(problems, "union.c's "+
				entrance+
				" doesn't test host_stop or host_object, so a host object's slots answer through it")
		}
		if !strings.Contains(emitter, entrance+"(") {
			problems = append(
				problems,
				"the emitter no longer calls "+entrance+"; hostShapeEntrances names what it calls",
			)
		}
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		for _, match := range entranceDeclaration.FindAllStringSubmatch(headers[name], -1) {
			if !slices.Contains(hostShapeEntrances, match[1]) {
				problems = append(problems, fmt.Sprintf(
					"%s declares %s, a reader by name hostShapeEntrances doesn't hold: guard it with host_stop and list it",
					name,
					match[1],
				))
			}
		}
	}
	return problems
}

// entranceSources reads union.c, the runtime's headers and the emitter's expressions.
func entranceSources(test *testing.T) (string, map[string]string, string) {
	test.Helper()
	union, readError := os.ReadFile(filepath.Join("../native_runtime/c", "union.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	// Reads: go/compiler/native_runtime/c/*.h
	paths, globError := filepath.Glob(filepath.Join("../native_runtime/c", "*.h"))
	if globError != nil {
		test.Fatal(globError)
	}
	headers := map[string]string{}
	for _, path := range paths {
		text, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		headers[filepath.Base(path)] = string(text)
	}
	emitter, readError := os.ReadFile("emitter.go")
	if readError != nil {
		test.Fatal(readError)
	}
	return string(union), headers, string(emitter)
}
