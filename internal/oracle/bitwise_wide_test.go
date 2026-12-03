package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

// #jwm9r60: bitwise.c's to_uint32 takes a value inside int64's range through an exact int64 conversion, and any
// other through trunc and fmod. testdata/bitwise_wide/wide.a puts values with nonzero low 32 bits on both sides of
// that line, and every operator, a shift's count included, must print what Node prints, natively under the
// sanitizers, in the release build and on the JavaScript backend. Its three mutants are in
// testdata/bitwise_wide/wide.mutants.md, each red here in the release build or under the sanitizers.
func TestBitwiseWideValuesAgreeWithNode(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/bitwise_wide/wide.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	node := onNode(test, path)
	// Node's own lines for the three values the mutants turn on, so the fixture can't drift off them unseen.
	for _, pinned := range []string{
		"4294967301: -6 5 5 5 4 40 0 0 32 0\n",
		"9200000000000000000: 1650982911 -1650982912 2643984384 0 -1650982911 -322961408 -206372864 330498048 1 1\n",
		"10000000000000000000: 1981284351 -1981284352 2313682944 0 -1981284351 1329594368 -247660544 289210368 1 1\n",
	} {
		if !strings.Contains(string(node.stdout), pinned) {
			test.Fatalf("Node doesn't print %q: %s", pinned, optionsBaseShown(node))
		}
	}
	if node.exitCode != 0 || len(node.stderr) != 0 {
		test.Fatalf("Node: %s", optionsBaseShown(node))
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("bitwise operators over numbers must lower: %v", loweredError)
	}
	sanitized, binary := natively(test, program)
	for backend, got := range map[string]run{
		"release":    released(test, program),
		"sanitized":  sanitized,
		"javascript": onJavaScriptBackend(test, program),
	} {
		if difference := disagreement(node, got); difference != "" {
			test.Fatalf(
				"%s disagrees with Node (%s): Node %s; %s %s",
				backend,
				difference,
				optionsBaseShown(node),
				backend,
				optionsBaseShown(got),
			)
		}
	}
	if report := leaks(test, program, binary); report != "" {
		test.Fatal(report)
	}
}
