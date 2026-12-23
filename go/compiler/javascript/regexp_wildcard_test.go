package javascript

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Both backends' recognizers are generated from one grammar, and the C header and this package's JavaScript must be
// exactly what generate.py writes from it, so neither can be edited alone and the backends can't come to disagree.
func TestWildcardRegExpGeneratedFromGrammar(test *testing.T) {
	test.Parallel()
	deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// python3 runs the generator, which holds the two recognizers to the grammar they are written from. It looks for
	// the modules it imports in the script's own folder first, so it lists that folder.
	// Reads paths: go/compiler/javascript/regexp_wildcard/*
	// Reads: go/compiler/javascript/regexp_wildcard/*.py
	// Reads: go/compiler/javascript/regexp_wildcard/grammar.txt
	// Reads: go/compiler/native_runtime/c/regexp_compile_wildcard.h
	// Reads: go/compiler/javascript/regexp_wildcard_generated.go
	command := exec.CommandContext(deadline, "python3", "-I", "regexp_wildcard/generate.py", "--check")
	if output, runError := command.CombinedOutput(); runError != nil {
		test.Fatalf("wildcard recognizer generator: %v\n%s", runError, output)
	}
}

func TestWildcardRegExpGrammar(test *testing.T) {
	test.Parallel()
	script := wildcardRegExpRuntime() + `
function panic(message) { throw new Error(message); }
const positive = ["^/work$", "^(?:(?:/work/a)|(?:/work/b))$", "(?:^(?:/work/a)$)$",
    "(^(?:/work/a)$)$", "/work/[^/]*", "^(?:(?:/work(?:/.+?)?))(?:$|/)",
    "^(?:(?:(?:/work(?:/src[^/]*)?)?))$", "^(?:/work/[^./][^/]\\.ts)$",
    "^(?:/work/(?!(?:node_modules|bower_components|jspm_packages)(?:/|$))(?:[^./]|(?:\\.(?!min\\.js$))?)*)$",
    "^(?:/work(?:/(?!(?:node_modules|bower_components|jspm_packages)(?:/|$))[^/.][^/]*)*?/(?:[^./](?:[^./]|(?:\\.(?!min\\.js$))?)*)?)$",
    "^(?:/work/(?:(?:[^./][^/]*)?)?)$", "^(?:/work/a\\+b\\(c\\)\\.ts)$"];
const negative = ["(^(?:/work/a\\1)$)$", "a\\1", "(?<name>a)", "\\u0061", "a{2}", "(?<=a)b", "(a)", "^a|b$"];
for (const pattern of positive) if (!adamicWildcardGrammar(pattern)) throw Error("rejected " + pattern);
for (const pattern of negative) if (adamicWildcardGrammar(pattern)) throw Error("admitted " + pattern);
for (const flag of ["g", "u", "y"]) {
    try {
        adamicWildcardRegExp("^/work$", flag);
    } catch (error) {
        if (error.message === "a regular expression outside the wildcard grammar isn't compiled yet") continue;
        throw error;
    }
    throw Error("admitted flag " + flag);
}
`
	program := filepath.Join(test.TempDir(), "wildcard.js")
	if writeError := os.WriteFile(program, []byte(script), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if output, runError := exec.Command("node", program).CombinedOutput(); runError != nil {
		test.Fatalf("%v: %s", runError, output)
	}
}
