package lower

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

const parameterPropertyValueSource = "class C {constructor(public value:number){}} const c=new C(7); console.log(`${c.value}`);"

func TestParameterPropertyValueMatchesNode(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNode(test, parameterPropertyValueSource)
	directory := test.TempDir()
	run := func(name, executable string, arguments ...string) []byte {
		test.Helper()
		stdout, stderr, captureError := child_guard.Capture(
			test_deadline.Context(test),
			exec.CommandContext(test.Context(), executable, arguments...),
		)
		if captureError != nil || len(stderr) != 0 {
			test.Fatalf("%s: error %v, stdout %q, stderr %q", name, captureError, stdout, stderr)
		}
		return stdout
	}
	want := []byte("7\n")
	binary := filepath.Join(directory, "native")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	if got := run("native backend with ASan/UBSan", binary); !bytes.Equal(got, want) {
		test.Errorf("native backend stdout = %q, source Node = %q", got, want)
	}
}
