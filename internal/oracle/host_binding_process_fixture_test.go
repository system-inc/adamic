package oracle

import (
	"context"
	"encoding/gob"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/native"
)

func hostBindingProcessOracleLower(test testing.TB) string {
	test.Helper()
	return build_cache.GoTest(test, "", "host-binding-process-oracle-lower.test", "./internal/lower", nil)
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
	timeoutContext, cancel := context.WithTimeout(test.Context(), 900*time.Second)
	defer cancel()
	command := exec.CommandContext(
		timeoutContext,
		lowerBinary,
		"-test.run=^TestHostBindingProcessOracleIr$",
		"-test.count=1",
		"-test.timeout=900s",
	)
	command.Dir = filepath.Join(repository, "internal", "lower")
	command.Env = append(os.Environ(), "ADAMIC_PROCESS_ORACLE_TYPE="+of, "ADAMIC_PROCESS_ORACLE_IR="+output)
	if log, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("typed-row builder: %v\n%s", combinedOutputError, log)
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
		filepath.Join(repository, "internal/oracle/testdata/host_bindings/process_browser_"+of+"/main.ts"),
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
