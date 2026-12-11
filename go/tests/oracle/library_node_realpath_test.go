package oracle

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Both source and backends observe exactly this filesystem, cwd and environment.
func realpathDirectory(test *testing.T) string {
	test.Helper()
	root := test.TempDir()
	if createDirectoryError := os.Mkdir(filepath.Join(root, "dir"), 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	for _, name := range []string{"file", "café-雪"} {
		if writeError := os.WriteFile(filepath.Join(root, "dir", name), []byte("data"), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	// The NUL mutant must resolve the truncated path, rather than fail `ENOENT`.
	if writeError := os.WriteFile(filepath.Join(root, "a"), []byte("data"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	for name, target := range map[string]string{
		"link":     "dir",
		"chain":    "link",
		"dangling": "absent-target",
		"loop-a":   "loop-b",
		"loop-b":   "loop-a",
	} {
		if symlinkError := os.Symlink(target, filepath.Join(root, name)); symlinkError != nil {
			test.Fatal(symlinkError)
		}
	}
	return root
}

func realpathRun(test *testing.T, cwd, name string, arguments ...string) run {
	test.Helper()
	timeoutContext, command := bounded(test, name, arguments...)
	command.Dir = cwd
	command.Env = []string{"ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1"}
	stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
	var exited *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exited) {
		test.Fatal(captureError)
	}
	return run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}
}

func realpathAgreement(test *testing.T, name string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join("testdata/host_realpath", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	cwd := realpathDirectory(test)
	loader, loaderPathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/node/node.mjs"))
	if loaderPathError != nil {
		test.Fatal(loaderPathError)
	}
	truth := realpathRun(test, cwd, "node", "--disable-warning=ExperimentalWarning", loader, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 {
		test.Fatalf("Node fixture: %+v", truth)
	}
	if name == "nul.a" {
		test.Logf("Node stdout: %s", truth.stdout)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	binary := filepath.Join(test.TempDir(), "native")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	script := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(script, []byte(javascript.JavaScript(program)), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	for backend, got := range map[string]run{
		"native":     realpathRun(test, cwd, binary),
		"javascript": realpathRun(test, cwd, "node", "--disable-warning=ExperimentalWarning", loader, script),
	} {
		if name == "nul.a" {
			test.Logf("%s stdout: %s", backend, got.stdout)
		}
		if difference := disagreement(truth, got); difference != "" {
			test.Fatalf(
				"%s: %s; Node stdout %q stderr %q exit %d; got stdout %q stderr %q exit %d",
				backend,
				difference,
				truth.stdout,
				truth.stderr,
				truth.exitCode,
				got.stdout,
				got.stderr,
				got.exitCode,
			)
		}
	}
	if name == "errors.a" && !bytes.Contains(truth.stdout, []byte("ENOTDIR: not a directory, realpath 'dir/file/'")) {
		test.Fatal("Node trailing-slash witness changed")
	}
}
func TestHostRealpathPathsMatchNode(test *testing.T) {
	test.Parallel()
	realpathAgreement(test, "paths.a")
}
func TestHostRealpathErrorsMatchNode(test *testing.T) {
	test.Parallel()
	realpathAgreement(test, "errors.a")
}
func TestHostRealpathClosureMatchesNode(test *testing.T) {
	test.Parallel()
	realpathAgreement(test, "closure.a")
}

func TestHostRealpathNulMatchesNode(test *testing.T) {
	test.Parallel()
	realpathAgreement(test, "nul.a")
}

func TestHostRealpathWalkErrorsMatchNode(test *testing.T) {
	test.Parallel()
	realpathAgreement(test, "walk-errors.a")
}

func TestHostRealpathWalkPathsMatchNode(test *testing.T) {
	test.Parallel()
	realpathAgreement(test, "walk-paths.a")
}
