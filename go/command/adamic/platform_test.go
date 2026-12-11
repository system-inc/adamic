package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/platform"
)

// The test fails with the change removed, or with any ordinary compiler error
// mapped to 5. Text resembling the platform stop never reserves its exit code.
func TestPlatformMissingExitReserved(test *testing.T) {
	test.Parallel()
	missing := &platform.Missing{Platform: "darwin", Requirement: "Xcode SDK"}
	for _, typedError := range []error{
		missing,
		fmt.Errorf("load: %w", missing),
		errors.Join(errors.New("context"), missing),
	} {
		if got := compilerErrorExit(typedError); got != platform.MissingExitCode {
			test.Fatalf("typed platform error: exit %d", got)
		}
	}
	for _, ordinaryError := range []error{
		nil,
		errors.New("compile failed"),
		&lookalikeError{text: missing.Error()},
		fmt.Errorf("load: %w", &lookalikeError{text: missing.Error()}),
		errors.New("error TS2307"),
		errors.New("stage 0 can't lower"),
		&load.CheckError{},
		os.ErrNotExist,
		&os.PathError{Op: "open", Path: "source.ts", Err: os.ErrPermission},
		&exec.ExitError{},
		fmt.Errorf("wrapped: %w", os.ErrInvalid),
	} {
		if got := compilerErrorExit(ordinaryError); got == platform.MissingExitCode {
			test.Fatalf("ordinary error %T reserved exit 5", ordinaryError)
		}
		_, code := checkWithLoader([]string{"source.a"}, func([]string) (*load.Program, error) {
			return nil, ordinaryError
		})
		if code == platform.MissingExitCode {
			test.Fatalf("ordinary load error %T reserved exit 5", ordinaryError)
		}

	}
	if platform.MissingExitCode != 5 {
		test.Fatal("platform stop changed its reserved exit")
	}
}

func TestPlatformMissingCheckExit(test *testing.T) {
	test.Parallel()
	program, code := checkWithLoader([]string{"source.a"}, func([]string) (*load.Program, error) {
		return nil, fmt.Errorf("load: %w", &platform.Missing{Platform: "darwin", Requirement: "SDK"})
	})
	if program != nil || code != platform.MissingExitCode {
		test.Fatalf("check: program %v, exit %d", program, code)
	}
}

func TestPlatformMissingBuildExit(test *testing.T) {
	test.Parallel()
	code := buildWithNative("testdata/build_target.a", filepath.Join(
		test.TempDir(),
		"program",
	), nil, func(string, string, native_runtime.Options) error {
		return fmt.Errorf("native: %w", &platform.Missing{Platform: "darwin", Requirement: "xcrun"})
	})
	if code != platform.MissingExitCode {
		test.Fatalf("native build: exit %d", code)
	}
}

// Not parallel: Process environment is serial: use the real loader rather than an injected error.
func TestAppleImportExitsPlatformMissing(test *testing.T) {
	if runtime.GOOS == "darwin" {
		test.Skip("Linux missing-platform control")
	}
	test.Setenv(load.AppleBindingsVariable, "")
	source := filepath.Join(test.TempDir(), "apple.a")
	if writeError := os.WriteFile(source, []byte("import 'apple/foundation';\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	_, code := check([]string{source})
	if code != platform.MissingExitCode {
		test.Fatalf("Apple import: exit %d, want 5", code)
	}
}

// lookalikeError carries the platform stop's text and none of its type, so an error that only reads like
// platform.Missing, bare or wrapped, shows the exit is reserved by errors.As and never by the text.
type lookalikeError struct {
	text string
}

func (lookalike *lookalikeError) Error() string { return lookalike.text }
