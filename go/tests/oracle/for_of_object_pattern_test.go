package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// nestedPattern keeps the declaration road's stop for a nested pattern.
const nestedPattern = `// A nested pattern keeps the declaration road's stop (#rm22wzv).
const rows = [{ inner: { value: 1 } }];
for (const { inner: { value } } of rows) {
    console.log(String(value));
}
`

// restPattern keeps the declaration road's stop for a rest element.
const restPattern = `// A rest element keeps the declaration road's stop (#rm22wzv).
const rows = [{ a: 1, b: 2 }];
for (const { a, ...others } of rows) {
    console.log(String(a) + String(others.b));
}
`

// setPattern is an object pattern over a Set, no plain array road, so it keeps its stop by name.
const setPattern = `// An object pattern over a Set is no plain array road, so it keeps its stop by name (#rm22wzv).
const seen = new Set<{ a: number }>([{ a: 1 }]);
for (const { a } of seen) {
    console.log(String(a));
}
`

// A for...of whose variable is an object pattern, over a plain array, holds each element once per step and
// destructures it by the declaration road (#rm22wzv): getters.ts reads each getter once per step in the pattern's
// order, and defaults_rename.ts takes a default and a rename, each beside Node on sanitized native, release native
// and the JavaScript backend. A nested pattern and a rest element keep the declaration road's stops, and an object
// pattern over a Set, no plain array, keeps "a for...of destructuring an object". Mutant: destructureFrom reading a
// pattern's bindings in reverse, so each step runs b's getter before a's, reds getters.ts against Node, with C that
// compiles. A mutant of the loop's own code, the prefix dropped or moved or run twice, fails to compile on native.
func TestForOfObjectPatternReadsAsADeclaration(test *testing.T) {
	test.Parallel()
	directory, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/for_of_object_pattern"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, name := range []string{"getters.ts", "defaults_rename.ts"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(directory, name)
			truth := onNode(test, path)
			if truth.exitCode != 0 {
				test.Fatalf("Node: %+v", truth)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			sanitized, binary := nativelyUncached(test, program)
			for _, got := range []run{sanitized, releasedUncached(test, program), onJavaScriptBackend(test, program)} {
				if difference := disagreement(truth, got); difference != "" {
					test.Fatalf("%s: %+v", difference, got)
				}
			}
			if report := leaks(test, program, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
	// The stops are written to the test's own directory, not testdata, since nothing is meant to lift them: each is the
	// declaration road's own stop or the plain array road's edge.
	for _, stop := range []struct{ name, program, what string }{
		{"nested.ts", nestedPattern, "a nested destructuring pattern"},
		{"rest.ts", restPattern, "a rest element in destructuring"},
		{"set.ts", setPattern, "a for...of destructuring an object"},
	} {
		test.Run(stop.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), stop.name)
			if writeError := os.WriteFile(path, []byte(stop.program), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			_, loweredError := lowered(test, path)
			var gap *lower.NotYet
			if !errors.As(loweredError, &gap) || !strings.Contains(gap.What, stop.what) {
				test.Fatalf("%s: got %v, want a NotYet saying %q", stop.name, loweredError, stop.what)
			}
			test.Logf("%s stops: %s", stop.name, gap.What)
		})
	}
}
