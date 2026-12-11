package native

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// BuildSharedProbe compiles a test's host-side injector without linking the
// Adamic runtime. Its TLS and heap are the target process's, never a second
// runtime in an LD_PRELOAD object. Compiler work uses the normal jobserver.
func BuildSharedProbe(source, output string) error {
	directory, temporaryError := os.MkdirTemp("", "adamic-shared-probe-")
	if temporaryError != nil {
		return temporaryError
	}
	// Ignored: the probe is written to output, outside this directory, so one left behind costs temporary disk only.
	defer os.RemoveAll(directory)
	if writeError := os.WriteFile(filepath.Join(directory, "probe.c"), []byte(source), 0o600); writeError != nil {
		return writeError
	}
	server, jobserverError := native_runtime.DefaultJobserver()
	if jobserverError != nil {
		return jobserverError
	}
	flags := append(native_runtime.Flags(native_runtime.Options{}), "-fPIC", "-shared", "probe.c", "-ldl", "-o", output)
	command := native_runtime.ClangIn(directory, native_runtime.CompilerName(native_runtime.Options{}), flags...)
	var result []byte
	if holdError := server.Hold(
		func() error {
			var compileError error
			result, compileError = command.CombinedOutput()
			return compileError
		},
	); holdError != nil {
		return fmt.Errorf("native: shared probe: %w\n%s", holdError, result)
	}
	return nil
}
