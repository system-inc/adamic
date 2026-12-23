package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// A runtimeDepthRun is one run of a program runtimeDepthBuild built. It is a
// struct so the build floor can read the run: depthOutput names the program
// itself, and a program that is a function's parameter would have this package
// run again on every change (go/command/steward/unit_key/wide_packages).
type runtimeDepthRun struct {
	binaryPath string
	options    native_runtime.Options
	depth      int
}

// The program's output at a depth, or its failure with the head of its
// diagnostics, where a sanitizer names the frame that overflowed and wasm32
// its trap. A wasm32 module runs under node:wasi, as the constructor archive's
// wasm32 witnesses do.
func (run runtimeDepthRun) depthOutput(test *testing.T) ([]byte, error) {
	program := filepath.Join(filepath.Dir(run.binaryPath), runtimeDepthName)
	command := exec.CommandContext(test.Context(), program, strconv.Itoa(run.depth))
	if run.options.Target == "wasm32-wasi" {
		// Reads: go/tests/oracle/node/wasi.mjs
		command = exec.CommandContext(
			test.Context(),
			"node",
			"--disable-warning=ExperimentalWarning",
			"../../tests/oracle/node/wasi.mjs",
			program,
			strconv.Itoa(run.depth),
		)
	}
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if runError := child_guard.CaptureTo(test_deadline.Context(test), command, &stdout, &stderr); runError != nil {
		lines := strings.SplitN(stderr.String(), "\n", 16)
		if len(lines) > 15 {
			lines = lines[:15]
		}
		return nil, fmt.Errorf("%w\n%s", runError, strings.Join(lines, "\n"))
	}
	return stdout.Bytes(), nil
}
