package reads_comment

import "testing"

// Each form reads as its mode and glob, and Comment writes it back; every near miss declares nothing, as run.py's
// readsComments and the repo_walk lint read one.
func TestEachFormReadsAsItsModeAndNothingElseDeclares(test *testing.T) {
	test.Parallel()
	declared := []struct {
		text        string
		declaration Declaration
	}{
		{
			text:        "// Reads: go/tests/oracle/testdata/*.a",
			declaration: Declaration{Mode: Contents, Glob: "go/tests/oracle/testdata/*.a"},
		},
		{
			text:        "// Reads paths: go/compiler/native_runtime/*",
			declaration: Declaration{Mode: Paths, Glob: "go/compiler/native_runtime/*"},
		},
		{
			text:        "// Reads generated: go/command/steward/policy/generated.json",
			declaration: Declaration{Mode: Generated, Glob: "go/command/steward/policy/generated.json"},
		},
		{
			text:        "// Reads imports: go/tests/oracle/testdata/*.a",
			declaration: Declaration{Mode: Imports, Glob: "go/tests/oracle/testdata/*.a"},
		},
		{text: "// Reads: *", declaration: Declaration{Mode: Contents, Glob: "*"}},
	}
	for _, each := range declared {
		declaration, ok := Parse(each.text)
		if !ok || declaration != each.declaration {
			test.Errorf("Parse(%q) = %+v, %t, want %+v", each.text, declaration, ok, each.declaration)
		}
		if comment := each.declaration.Comment(); comment != each.text {
			test.Errorf("%+v's comment is %q, want %q", each.declaration, comment, each.text)
		}
	}
	for _, text := range []string{
		"// Reads:",
		"// Reads: ",
		"// Reads:go/internal/*.go",
		"// Reads:  go/internal/*.go",
		"// Reads: go/internal/*.go and more",
		"// Reads: go/internal/*.go ",
		"// Reads paths:",
		"// Reads paths: ",
		"// Reads path: go/internal/*",
		"// Reads imports: ",
		"// Reads import: go/internal/*.a",
		"// Reads generated:go/command/steward/policy/generated.json",
		"// Reads generated: a.json b.json",
		"// reads: go/internal/*.go",
		"//Reads: go/internal/*.go",
		"/* Reads: go/internal/*.go */",
		"// The test Reads: go/internal/*.go",
	} {
		if declaration, ok := Parse(text); ok {
			test.Errorf("Parse(%q) declares %+v, want nothing", text, declaration)
		}
	}
	if comment := (Declaration{Mode: "Elsewhere", Glob: "a"}).Comment(); comment != "" {
		test.Errorf("a mode that is none of the four wrote %q, want nothing", comment)
	}
}
