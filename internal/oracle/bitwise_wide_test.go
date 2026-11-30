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
func TestBitwiseWideValuesAgreeWithNode(t *testing.T) {
	t.Parallel()
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/bitwise_wide/wide.a"))
	if err != nil {
		t.Fatal(err)
	}
	node := onNode(t, path)
	// Node's own lines for the three values the mutants turn on, so the fixture can't drift off them unseen.
	for _, pinned := range []string{
		"4294967301: -6 5 5 5 4 40 0 0 32 0\n",
		"9200000000000000000: 1650982911 -1650982912 2643984384 0 -1650982911 -322961408 -206372864 330498048 1 1\n",
		"10000000000000000000: 1981284351 -1981284352 2313682944 0 -1981284351 1329594368 -247660544 289210368 1 1\n",
	} {
		if !strings.Contains(string(node.stdout), pinned) {
			t.Fatalf("Node doesn't print %q: %s", pinned, optionsBaseShown(node))
		}
	}
	if node.exitCode != 0 || len(node.stderr) != 0 {
		t.Fatalf("Node: %s", optionsBaseShown(node))
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatalf("bitwise operators over numbers must lower: %v", err)
	}
	sanitized, binary := natively(t, program)
	for backend, got := range map[string]run{"release": released(t, program), "sanitized": sanitized, "javascript": onJavaScriptBackend(t, program)} {
		if difference := disagreement(node, got); difference != "" {
			t.Fatalf("%s disagrees with Node (%s): Node %s; %s %s", backend, difference, optionsBaseShown(node), backend, optionsBaseShown(got))
		}
	}
	if report := leaks(t, program, binary); report != "" {
		t.Fatal(report)
	}
}
