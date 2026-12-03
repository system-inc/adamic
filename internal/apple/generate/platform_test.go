package generate

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/internal/platform"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: PATH is process-wide; no installed Apple tools are used by these controls.
func TestSDKDiscoveryPlatformMissing(test *testing.T) {
	dir := test.TempDir()
	test.Setenv("PATH", dir)
	for _, installed := range []bool{false, true} {
		if installed {
			if writeError := os.WriteFile(
				filepath.Join(dir, "xcrun"),
				[]byte("#!/bin/sh\nexit 1\n"),
				0o700,
			); writeError != nil {
				test.Fatal(writeError)
			}
		}
		_, sdkBuildError := SDKBuild("macosx")
		var missing *platform.Missing
		if !errors.As(sdkBuildError, &missing) {
			test.Fatalf("SDKBuild installed=%v: expected PlatformMissing, got %v", installed, sdkBuildError)
		}
		_, fromSdkError := FromSDK(context.Background(), "macosx", "macos", nil)
		if !errors.As(fromSdkError, &missing) {
			test.Fatalf("FromSDK installed=%v: expected PlatformMissing, got %v", installed, fromSdkError)
		}
	}
}

// Not parallel: PATH is process-wide; xcrun starts clang, whose rejection is not a missing SDK.
func TestSDKCheckCompilerFailureIsOrdinary(test *testing.T) {
	dir := test.TempDir()
	if writeError := os.WriteFile(
		filepath.Join(dir, "xcrun"),
		[]byte("#!/bin/sh\necho check-rejected >&2\nexit 1\n"),
		0o700,
	); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("PATH", dir)
	checkSdkError := CheckSDK(context.Background(), "macosx", dir)
	var missing *platform.Missing
	if checkSdkError == nil ||
		errors.As(checkSdkError, &missing) ||
		!strings.Contains(checkSdkError.Error(), "check-rejected") {
		test.Fatalf("check failure: %v", checkSdkError)
	}
}

// Not parallel: PATH is process-wide; discovery succeeds and the generator's clang fails.
func TestSDKGeneratorFailureIsOrdinary(test *testing.T) {
	dir := test.TempDir()
	headers, absolutePathError := filepath.Abs("testdata/SDK")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	frameworks := filepath.Join(dir, "System", "Library")
	if createDirectoryError := os.MkdirAll(frameworks, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if symlinkError := os.Symlink(headers, filepath.Join(frameworks, "Frameworks")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	script := "#!/bin/sh\ncase \"$3\" in\n--show-sdk-path) echo '" +
		dir +
		"';;\n--show-sdk-version) echo 15.0;;\n--find) echo '" +
		filepath.Join(dir, "clang") +
		"';;\n*) exit 2;;\nesac\n"
	if writeError := os.WriteFile(filepath.Join(dir, "xcrun"), []byte(script), 0o700); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(
		filepath.Join(dir, "clang"),
		[]byte("#!/bin/sh\necho generator-rejected >&2\nexit 1\n"),
		0o700,
	); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("PATH", dir)
	_, fromSdkError := FromSDK(context.Background(), "macosx", "macos", []string{"Foundation"})
	var missing *platform.Missing
	if fromSdkError == nil ||
		errors.As(fromSdkError, &missing) ||
		!strings.Contains(fromSdkError.Error(), "generator-rejected") {
		test.Fatalf("generator failure: %v", fromSdkError)
	}
}
