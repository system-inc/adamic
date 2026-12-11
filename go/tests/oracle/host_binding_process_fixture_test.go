package oracle

import (
	"encoding/gob"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func hostBindingProcessOracleLower(test testing.TB) string {
	test.Helper()
	return build_cache.GoTest(test, "", "host-binding-process-oracle-lower.test", "./go/compiler/lower", nil)
}

func TestProduct_HostBindingProcessOracleLower(test *testing.T) {
	test.Parallel()
	hostBindingProcessOracleLower(test)
}

// Typed declarations are synthetic host rows, admitted only by lower's isolated test builder. Keep
// their native observations uncached: the private test table is not a production compiler input.
func hostBindingTypedProcessAgrees(test *testing.T, of string) {
	test.Helper()
	output := filepath.Join(test.TempDir(), "program.gob")
	lowerBinary := hostBindingProcessOracleLower(test)
	command := exec.CommandContext(
		test.Context(),
		lowerBinary,
		append(
			[]string{"-test.run=^TestHostBindingProcessOracleIr$", "-test.count=1"},
			test_deadline.ChildTimeout(test)...,
		)...,
	)
	command.Dir = filepath.Join(repository, "go", "compiler", "lower")
	command.Env = append(os.Environ(), "ADAMIC_PROCESS_ORACLE_TYPE="+of, "ADAMIC_PROCESS_ORACLE_IR="+output)
	if stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		command,
	); captureError != nil {
		test.Fatalf("typed-row builder: %v\n%s%s", captureError, stdout, stderr)
	}
	file, openError := os.Open(output)
	if openError != nil {
		test.Fatal(openError)
	}
	// Ignored: the gob is opened only to read, and is decoded whole, or refused, before this returns.
	defer file.Close()
	ir.RegisterGob()
	var program ir.Program
	if decodeError := gob.NewDecoder(file).Decode(&program); decodeError != nil {
		test.Fatal(decodeError)
	}
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/host_bindings/process_browser_"+of+"/main.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	want := onNode(test, path)
	sanitized, binary := nativelyUncached(test, &program)
	for _, candidate := range []struct {
		name string
		got  run
	}{
		{"native", releasedUncached(test, &program)},
		{"sanitized", sanitized},
		{"javascript", onJavaScriptBackend(test, &program)},
	} {
		if difference := disagreement(want, candidate.got); difference != "" {
			test.Errorf("%s: %s, Node %+v, got %+v", candidate.name, difference, want, candidate.got)
		}
	}
	if report := leaksUncached(test, &program, binary); report != "" {
		test.Errorf("leaked: %s", report)
	}
	if os.Getenv("ADAMIC_ORACLE_WASI") == "1" {
		if got := onWasi(test, native.C(&program)); disagreement(want, got) != "" {
			test.Fatalf("Node %+v WASI %+v", want, got)
		}
	}
}
