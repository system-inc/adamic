package javascript

import (
	"os/exec"
	"testing"
)

func TestWildcardRegExpGrammar(t *testing.T) {
	script := wildcardRegExpGrammar + `
const positive = ["^/work$", "^(?:(?:/work/a)|(?:/work/b))$", "(?:^(?:/work/a)$)$",
    "(^(?:/work/a)$)$", "/work/[^/]*", "^(?:(?:/work(?:/.+?)?))(?:$|/)"];
const negative = ["a\\1", "(?<name>a)", "\\u0061", "a{2}", "(?<=a)b", "(a)", "^a|b$"];
for (const pattern of positive) if (!adamicWildcardGrammar(pattern)) throw Error("rejected " + pattern);
for (const pattern of negative) if (adamicWildcardGrammar(pattern)) throw Error("admitted " + pattern);
`
	if output, err := exec.Command("node", "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}
