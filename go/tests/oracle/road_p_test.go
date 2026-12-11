package oracle

import (
	"path/filepath"
	"testing"
)

// Road P (#p2n17c4, Adamic.md#classes.method-truthiness-read applied to the right of an &&): testdata/road_p tests a
// class's required method and an optional member, given and missing, on the right of an && tested for truthiness
// alone, in each position lower's TestRoadPRightOfAndLowers admits, with every flag pair, and main agrees
// with Node natively, sanitized and on the JavaScript backend, and leaks nothing, as .a and as .ts. Node's
// own output is pinned, so a fixture that stopped testing a position shows here before it shows as an
// agreement. Not in the oracle's fixtures list, so no counted row moves with it. Mutants:
// lower/road_p.mutants.md.
func TestRoadPAgreesWithNode(test *testing.T) {
	test.Parallel()
	const want = "abcd falsefg | ---- true-- | abcd falsefg\n" +
		"a--- falsefg | ---- true-- | a--- falsefg\n" +
		"---- true-g | ---- true-- | ---- true-g\n" +
		"---- true-g | ---- true-- | ---- true-g\n"
	for _, entry := range []string{"main.a", "main.ts"} {
		test.Run(entry, func(test *testing.T) {
			test.Parallel()
			relative := "go/tests/oracle/testdata/road_p/" + entry
			path, absolutePathError := filepath.Abs(filepath.Join(repository, relative))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if node := onNode(test, path); string(node.stdout) != want || node.exitCode != 0 {
				test.Fatalf("Node: exit %d, stdout %q, want exit 0 and %q", node.exitCode, node.stdout, want)
			}
			generatorAgrees(test, relative)
		})
	}
}
