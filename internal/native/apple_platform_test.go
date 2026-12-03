package native

import (
	"errors"
	"fmt"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/platform"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: PATH is process-wide; these fake-tool controls run serially.
func TestBuildAppleMissingXcrun(test *testing.T) {
	test.Setenv("PATH", test.TempDir())
	err := BuildApple(
		"int main(void) { return 0; }",
		filepath.Join(test.TempDir(), "program"),
		native_runtime.Options{},
	)
	var missing *platform.Missing
	if !errors.As(err, &missing) || missing.Platform != "darwin" {
		test.Fatalf("BuildApple: expected PlatformMissing, got %v", err)
	}
}

// Not parallel: PATH is process-wide; discovery runs but finds no SDK.
func TestBuildAppleMissingSDK(test *testing.T) {
	dir := test.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "xcrun"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		test.Fatal(err)
	}
	test.Setenv("PATH", dir)
	err := BuildApple("", filepath.Join(dir, "program"), native_runtime.Options{})
	var missing *platform.Missing
	if !errors.As(err, &missing) {
		test.Fatalf("SDK discovery: expected PlatformMissing, got %v", err)
	}
}

// Not parallel: PATH and the cache directory are process-wide; these controls run serially.
func TestSwiftCompilerFailureIsNotPlatformMissing(test *testing.T) {
	for _, phase := range []string{"version", "compile"} {
		test.Run(phase, func(test *testing.T) {
			dir := test.TempDir()
			script := "#!/bin/sh\necho swiftc-rejected >&2\nexit 1\n"
			if phase == "compile" {
				script = "#!/bin/sh\nif [ \"$2\" = --version ]; then echo fake-swift; exit 0; fi\necho swiftc-rejected >&2\nexit 1\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "xcrun"), []byte(script), 0700); err != nil {
				test.Fatal(err)
			}
			test.Setenv("PATH", dir)
			test.Setenv("XDG_CACHE_HOME", dir)
			_, err := swiftUIShim()
			var missing *platform.Missing
			if err == nil || errors.As(err, &missing) || !strings.Contains(err.Error(), "swiftc-rejected") {
				test.Fatalf("compiler failure: %v", err)
			}
		})
	}
}

// Not parallel: PATH is process-wide; SDK discovery succeeds, but clang runs and rejects the build.
func TestClangFailureIsNotPlatformMissing(test *testing.T) {
	compiler, err := exec.LookPath("clang")
	if err != nil {
		test.Fatal(err)
	}
	archiver, err := exec.LookPath("ar")
	if err != nil {
		test.Fatal(err)
	}
	dir := test.TempDir()
	if err := os.Symlink(archiver, filepath.Join(dir, "ar")); err != nil {
		test.Fatal(err)
	}
	for name, script := range map[string]string{
		"xcrun": "#!/bin/sh\necho /fake/sdk\n",
		"clang": fmt.Sprintf(
			"#!/bin/sh\ncase \" $* \" in *\" -framework \"*) echo clang-rejected >&2; exit 1;; esac\nexec %q \"$@\"\n",
			compiler,
		),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			test.Fatal(err)
		}
	}
	test.Setenv("PATH", dir)
	test.Setenv("ADAMIC_TOOLS", "")
	test.Setenv("ADAMIC_SANDBOX", "")
	err = BuildApple("int main(void) { return 0; }", filepath.Join(dir, "program"), native_runtime.Options{})
	var missing *platform.Missing
	if err == nil || errors.As(err, &missing) || !strings.Contains(err.Error(), "clang-rejected") {
		test.Fatalf("compiler failure: %v", err)
	}
}

// Not parallel: PATH is process-wide; this also covers direct shim discovery.
func TestSwiftUIShimMissingXcrun(test *testing.T) {
	test.Setenv("PATH", test.TempDir())
	_, err := swiftUIShim()
	var missing *platform.Missing
	if !errors.As(err, &missing) {
		test.Fatalf("shim: expected PlatformMissing, got %v", err)
	}
}
