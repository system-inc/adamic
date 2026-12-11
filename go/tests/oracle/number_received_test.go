package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
)

// fxspptb_oct8_nodehost_fs_numeric_error.a holds number.c's adamic_number_received, an ERR_OUT_OF_RANGE's Received as
// Node writes it, through readSync and closeSync (node_fs_file.c) and Buffer.allocUnsafe (node_buffer.c), #n6hgpm0.
// TestReviewProgramsAgreeWithNode runs it natively, on the JavaScript backend and in release; this runs it as a `WASI`
// command under node:wasi and logs each row it writes.
func TestNumberReceivedOnWasi(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	// Absolute, as reviewEach and runWASIFixtures hand their programs over: the cache keys a source by its path
	// relative to its own directory, which a relative path under ../../.. can't give.
	path, absolutePathError := filepath.Abs(
		filepath.Join(reviewRoot, "agree", "fxspptb_oct8_nodehost_fs_numeric_error.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	binary := filepath.Join(test.TempDir(), "program.wasm")
	if reason := buildWasi(test, native.C(program), binary); reason != "" {
		test.Fatalf("refused on wasm32-wasi: %s", reason)
	}
	expected := onNode(test, path)
	actual := execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
		binary,
	)
	if difference := disagreement(expected, actual); difference != "" {
		test.Fatalf(
			"%s\nnode: exit %d, stdout %q, stderr %q\nwasi: exit %d, stdout %q, stderr %q",
			difference,
			expected.exitCode,
			expected.stdout,
			expected.stderr,
			actual.exitCode,
			actual.stdout,
			actual.stderr,
		)
	}
	for _, row := range strings.Split(strings.TrimSuffix(string(actual.stdout), "\n"), "\n") {
		test.Log(row)
	}
}
