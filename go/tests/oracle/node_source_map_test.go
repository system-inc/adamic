package oracle

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func TestOracleNodeTransformPreservesEnumTabThrowPosition(test *testing.T) {
	test.Parallel()
	fixture, absolutePathError := filepath.Abs("testdata/node_source_map/enum_tab_throw.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source, readError := os.ReadFile(fixture)
	if readError != nil {
		test.Fatal(readError)
	}
	// V8 points at the Error constructor, with a tab counting as one source column.
	offset := strings.Index(string(source), "new Error(")
	if offset < 0 {
		test.Fatal("fixture has no Error constructor")
	}
	prefix := string(source[:offset])
	line := strings.Count(prefix, "\n") + 1
	column := len(prefix) - strings.LastIndex(prefix, "\n")
	node, pathError := toolchain.Path("node")
	if pathError != nil {
		test.Fatal(pathError)
	}
	command := exec.CommandContext(
		test.Context(),
		node,
		"--disable-warning=ExperimentalWarning",
		"node/node.mjs",
		fixture,
	)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	output := append(stdout, stderr...)
	if captureError != nil {
		test.Fatalf("Node: %v: %s", captureError, output)
	}
	want := fmt.Sprintf("at sourceMapThrow (%s:%d:%d)", fixture, line, column)
	if got := strings.TrimSpace(string(output)); got != want {
		test.Fatalf("top frame = %q, want %q", got, want)
	}
}
