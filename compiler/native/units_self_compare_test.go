package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/compiler/load"
	"github.com/system-inc/adamic/compiler/lower"
	"github.com/system-inc/adamic/compiler/native_runtime"
	"github.com/system-inc/adamic/testing/child_guard"
	"github.com/system-inc/adamic/testing/test_deadline"
)

func TestSplitSelfCompareAgreesWithNode(test *testing.T) {
	test.Parallel()
	teardownContext := test_deadline.Context(test)
	fixture, readError := os.ReadFile("../../stage3/fixtures/self-compare/sweep.a")
	if readError != nil {
		test.Fatal(readError)
	}
	// Cross the splitter's sixteen-function group boundary, as large products do.
	for index := 0; index < 16; index++ {
		fixture = append(fixture, []byte(fmt.Sprintf(
			"\nfunction splitCompare%d(value: number) { console.log(String(value === value)); }\nsplitCompare%d(Number.parseFloat(\"not a number\"));\n",
			index,
			index,
		))...)
	}
	path := filepath.Join(test.TempDir(), "sweep.a")
	if writeError := os.WriteFile(path, fixture, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// Node executes the source fixture with its TypeScript syntax stripped.
	want, nodeStderr, captureError := child_guard.Capture(teardownContext, exec.CommandContext(
		test.Context(),
		"node",
		"--input-type=module",
		"--eval",
		`import {readFileSync} from 'node:fs'; import {stripTypeScriptTypes} from 'node:module'; eval(stripTypeScriptTypes(readFileSync(process.argv[1], 'utf8')));`,
		path,
	))
	if captureError != nil {
		test.Fatalf("Node: %v\n%s", captureError, nodeStderr)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	lowered, lowerError := lower.Lower(teardownContext, program)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	binary := filepath.Join(test.TempDir(), "program")
	// Build uses -Werror, including C's inline definition diagnostic.
	if buildError := Build(C(lowered), binary, native_runtime.Options{Split: true, Jobs: 2}); buildError != nil {
		test.Fatal(buildError)
	}
	got, stderr, captureError := child_guard.Capture(teardownContext, exec.CommandContext(test.Context(), binary))
	if captureError != nil || !bytes.Equal(got, want) || len(stderr) != 0 {
		test.Fatalf("native: %v\ngot %q\nNode %q\n%s", captureError, got, want, stderr)
	}
}
