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
			text:        "// Reads: internal/oracle/testdata/*.a",
			declaration: Declaration{Mode: Contents, Glob: "internal/oracle/testdata/*.a"},
		},
		{
			text:        "// Reads paths: internal/native_runtime/*",
			declaration: Declaration{Mode: Paths, Glob: "internal/native_runtime/*"},
		},
		{
			text:        "// Reads generated: cloud/fast-gate/generated.json",
			declaration: Declaration{Mode: Generated, Glob: "cloud/fast-gate/generated.json"},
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
		"// Reads:internal/*.go",
		"// Reads:  internal/*.go",
		"// Reads: internal/*.go and more",
		"// Reads: internal/*.go ",
		"// Reads paths:",
		"// Reads paths: ",
		"// Reads path: internal/*",
		"// Reads generated:cloud/fast-gate/generated.json",
		"// Reads generated: a.json b.json",
		"// reads: internal/*.go",
		"//Reads: internal/*.go",
		"/* Reads: internal/*.go */",
		"// The test Reads: internal/*.go",
	} {
		if declaration, ok := Parse(text); ok {
			test.Errorf("Parse(%q) declares %+v, want nothing", text, declaration)
		}
	}
	if comment := (Declaration{Mode: "Elsewhere", Glob: "a"}).Comment(); comment != "" {
		test.Errorf("a mode that is none of the three wrote %q, want nothing", comment)
	}
}
