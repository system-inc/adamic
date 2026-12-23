package native

import (
	"errors"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/platform"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: `PATH` is process-wide; these fake-tool controls run serially.
func TestBuildAppleMissingXcrun(test *testing.T) {
	test.Setenv("PATH", test.TempDir())
	buildAppleError := BuildApple(
		"int main(void) { return 0; }",
		filepath.Join(test.TempDir(), "program"),
		native_runtime.Options{},
	)
	var missing *platform.Missing
	if !errors.As(buildAppleError, &missing) || missing.Platform != "darwin" {
		test.Fatalf("BuildApple: expected PlatformMissing, got %v", buildAppleError)
	}
}

// Not parallel: `PATH` is process-wide; discovery runs but finds no SDK.
func TestBuildAppleMissingSdk(test *testing.T) {
	dir := test.TempDir()
	if writeError := child_guard.WriteProgram(
		filepath.Join(dir, "xcrun"),
		[]byte("#!/bin/sh\nexit 1\n"),
	); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("PATH", dir)
	buildAppleError := BuildApple("", filepath.Join(dir, "program"), native_runtime.Options{})
	var missing *platform.Missing
	if !errors.As(buildAppleError, &missing) {
		test.Fatalf("SDK discovery: expected PlatformMissing, got %v", buildAppleError)
	}
}

// Not parallel: `PATH` and the cache directory are process-wide; these controls run serially.
func TestSwiftCompilerFailureIsNotPlatformMissing(test *testing.T) {
	for _, phase := range []string{"version", "compile"} {
		// Not parallel: each phase sets `PATH` and XDG_CACHE_HOME through test.Setenv.
		test.Run(phase, func(test *testing.T) {
			dir := test.TempDir()
			script := "#!/bin/sh\necho swiftc-rejected >&2\nexit 1\n"
			if phase == "compile" {
				script = "#!/bin/sh\nif [ \"$2\" = --version ]; then echo fake-swift; exit 0; fi\necho swiftc-rejected >&2\nexit 1\n"
			}
			if writeError := child_guard.WriteProgram(filepath.Join(dir, "xcrun"), []byte(script)); writeError != nil {
				test.Fatal(writeError)
			}
			test.Setenv("PATH", dir)
			test.Setenv("XDG_CACHE_HOME", dir)
			_, swiftUiShimError := swiftUiShim()
			var missing *platform.Missing
			if swiftUiShimError == nil ||
				errors.As(swiftUiShimError, &missing) ||
				!strings.Contains(swiftUiShimError.Error(), "swiftc-rejected") {
				test.Fatalf("compiler failure: %v", swiftUiShimError)
			}
		})
	}
}

// Not parallel: `PATH` is process-wide; SDK discovery succeeds, but clang runs and rejects the build.
func TestClangFailureIsNotPlatformMissing(test *testing.T) {
	compiler, lookPathError := exec.LookPath("clang")
	if lookPathError != nil {
		test.Fatal(lookPathError)
	}
	archiver, lookPathError := exec.LookPath("ar")
	if lookPathError != nil {
		test.Fatal(lookPathError)
	}
	dir := test.TempDir()
	if symlinkError := os.Symlink(archiver, filepath.Join(dir, "ar")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	for name, script := range map[string]string{
		"xcrun": "#!/bin/sh\necho /fake/sdk\n",
		"clang": fmt.Sprintf(
			"#!/bin/sh\ncase \" $* \" in *\" -framework \"*) echo clang-rejected >&2; exit 1;; esac\nexec %q \"$@\"\n",
			compiler,
		),
	} {
		if writeError := child_guard.WriteProgram(filepath.Join(dir, name), []byte(script)); writeError != nil {
			test.Fatal(writeError)
		}
	}
	test.Setenv("PATH", dir)
	test.Setenv("ADAMIC_TOOLS", "")
	test.Setenv("ADAMIC_SANDBOX", "")
	buildAppleError := BuildApple(
		"int main(void) { return 0; }",
		filepath.Join(dir, "program"),
		native_runtime.Options{},
	)
	var missing *platform.Missing
	if buildAppleError == nil ||
		errors.As(buildAppleError, &missing) ||
		!strings.Contains(buildAppleError.Error(), "clang-rejected") {
		test.Fatalf("compiler failure: %v", buildAppleError)
	}
}

// Not parallel: `PATH` is process-wide; this also covers direct shim discovery.
func TestSwiftUiShimMissingXcrun(test *testing.T) {
	test.Setenv("PATH", test.TempDir())
	_, swiftUiShimError := swiftUiShim()
	var missing *platform.Missing
	if !errors.As(swiftUiShimError, &missing) {
		test.Fatalf("shim: expected PlatformMissing, got %v", swiftUiShimError)
	}
}
