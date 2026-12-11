package lower

import (
	"embed"
	"strings"
	"testing"
)

//go:embed testdata/ruling12a/*.ts
var ruling12APrograms embed.FS

func ruling12ASource(test *testing.T, name string) string {
	test.Helper()
	content, readFileError := ruling12APrograms.ReadFile("testdata/ruling12a/" + name + ".ts")
	if readFileError != nil {
		test.Fatal(readFileError)
	}
	return string(content)
}

func TestClosedNeverRemainderAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, stdout string }{
		{"a1", "a\n#b\n"},
		{"a3", "a\n#b\n1\n"},
		{"a4", "a\n#b\nlast\n"},
		{"a6", "a\n#b\n"},
		{"narrower-constant", "a\nfallback\n"},
		{"a-chain", "a\n#b\nother\n"},
		{"a-property", "a\n#b\n"},
		{"a-loop", "a\n#b\n"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, ruling12ASource(test, testCase.name), ".ts")
			if code, stdout, stderr := brandedNative(
				test,
				program,
			); code != 0 || stdout != testCase.stdout || stderr != "" {
				test.Fatalf(
					"native: exit %d, stdout %q, stderr %q; want exit 0 and %q",
					code,
					stdout,
					stderr,
					testCase.stdout,
				)
			}
			if testCase.name == "a6" {
				for _, site := range program.PredicateChecks.Sites {
					if site.Function == "isPrivateIdentifier" {
						for _, direction := range site.Directions {
							if direction.Direction == "false" && direction.Status == "unobservable" {
								return
							}
						}
					}
				}
				test.Fatal("the second predicate's false side must be unobservable")
			}
		})
	}
}

func TestClosedNeverRemainderWrongFalseStops(test *testing.T) {
	test.Parallel()
	overloadCheckStops(
		test,
		ruling12ASource(test, "a2"),
		"",
		"unreachable read of name at ",
		":10:24, never after the check isPrivateIdentifier(name) at ",
	)
}

func TestClosedNeverRemainderRefusesAccessorTag(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, ruling12ASource(test, "a5"), ".ts")
	if lowerSourceAsError == nil ||
		!strings.Contains(lowerSourceAsError.Error(), "checked predicate membership over an open tag domain") {
		test.Fatalf("want the open tag domain refusal, got %v", lowerSourceAsError)
	}
}

// Ruling 12 A, Language's reading adopted at 20:44:38Z on #bbssdcy:
// fallback(name) is the false branch's first read of name and its stop.
// Node returns normally here, so this is a held stop.
func TestClosedNeverRemainderNarrowerPredicateStops(test *testing.T) {
	test.Parallel()
	source := ruling12ASource(test, "narrower")
	node := runAgreementNode(test, writeAgreementSource(test, "main.ts", source))
	if node.code != 0 || string(node.stdout) != "a\nfallback\n" || len(node.stderr) != 0 {
		test.Fatalf(
			"Node: exit %d, stdout %q, stderr %q; want exit 0, a then fallback and empty stderr",
			node.code,
			node.stdout,
			node.stderr,
		)
	}
	overloadCheckStops(
		test,
		source,
		"a\n",
		"unreachable read of name at ",
		":10:21, never after the check isPrivateIdentifier(name) at ",
		":9:31",
	)
}
