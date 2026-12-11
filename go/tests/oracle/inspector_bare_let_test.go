package oracle

import (
	"github.com/system-inc/adamic/go/compiler/native"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ruling: Adamic.md#modules.node-without-inspector.
func TestInspectorBareLetInitializationAgrees(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/inspector_bare_let.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	capturedUnionRuns(test, path, program, "undefined\nfalse\nReferenceError\nundefined\n")
}

func TestInspectorDoomedLetAgrees(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/inspector_doomed_let.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	capturedUnionRuns(test, path, program, "disabled\n")
	if os.Getenv("ADAMIC_ORACLE_WASI") == "1" {
		if why := disagreement(run{stdout: []byte("disabled\n")}, onWasi(test, native.C(program))); why != "" {
			test.Fatal(why)
		}
	}
}

func TestInspectorLetNonNullCheckPrecedesTrap(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/compiler/lower/testdata/inspector_doomed/non_null_let.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	message := ""
	for _, text := range program.Strings {
		if strings.Contains(text, "non-null") {
			message = text
		}
	}
	if message == "" {
		test.Fatal("missing non-null check")
	}
	want := run{stderr: []byte("adamic: panic: " + message + "\n"), exitCode: 70}
	sanitized, _ := nativelyUncached(test, program)
	for name, got := range map[string]run{
		"native":     releasedUncached(test, program),
		"sanitized":  sanitized,
		"javascript": onSliceJavaScript(test, program),
	} {
		if why := disagreement(want, got); why != "" {
			test.Errorf("%s: %s: stdout=%q stderr=%q exit=%d", name, why, got.stdout, got.stderr, got.exitCode)
		}
	}
	test.Log(message)
}

func TestInspectorLetCountsRecords(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"inspector_bare_let.a", "inspector_doomed_let.a"} {
		key := "go/tests/oracle/testdata/" + name
		_, measure := counted(test, key, false, nil, false, false)
		row := measure()
		if *updateCounts {
			measuredCounts.Store(key, row)
		} else {
			regenerateCountRecord(test, "runtime", key, row)
		}
		test.Log(row)
	}
}
