package javascript

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Both backends' recognizers are generated from one grammar, and the C header and this package's JavaScript must be
// exactly what generate.py writes from it, so neither can be edited alone and the backends can't come to disagree.
func TestWildcardRegExpGeneratedFromGrammar(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs("../regexp/wildcard/generate.py")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "python3", "-I", script, "--check").CombinedOutput(); err != nil {
		t.Fatalf("wildcard recognizer generator: %v\n%s", err, output)
	}
}

func TestWildcardRegExpGrammar(t *testing.T) {
	t.Parallel()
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
	if output, err := exec.Command("node", "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}
