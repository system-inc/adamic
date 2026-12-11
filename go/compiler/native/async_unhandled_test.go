package native_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

var asyncUnhandledCases = []struct{ name, stdout, message string }{
	{"unhandled", "", "rejected"},
	{"chained", "", "chained"},
	{"handled-later", "handled\n", ""},
	{"timer-checkpoint", "timer\n", "timer rejection"},
	{"first-only", "", "first"},
}

func asyncUnhandledBuild(test *testing.T, variant string, options native_runtime.Options) string {
	test.Helper()
	data, harnessError := os.ReadFile("testdata/unhandled_rejection/harness.c")
	if harnessError != nil {
		test.Fatal(harnessError)
	}
	code := string(data)
	binary := filepath.Join(test.TempDir(), "unhandled-rejection")
	var binaryError error
	if variant == "control" {
		binaryError = native.Build(code, binary, options)
	} else {
		directory := test.TempDir()
		// Reads: go/compiler/native_runtime/c/*
		entries, readError := os.ReadDir("../native_runtime/c")
		if readError != nil {
			test.Fatal(readError)
		}
		for _, entry := range entries {
			if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".c") && !strings.HasSuffix(entry.Name(), ".h")) {
				continue
			}
			contents, readError := os.ReadFile(filepath.Join("../native_runtime/c", entry.Name()))
			if readError != nil {
				test.Fatal(readError)
			}
			if entry.Name() == "async.c" {
				var before string
				var after string
				count := 1
				switch variant {
				case "skip-check":
					before, after, count = "\n    check_unhandled();",
						"\n    /* mutant: omit the rejection checkpoint */", 2
				case "no-retain":
					before, after = "*entry = (pending){adamic_retain(promise), NULL};",
						"*entry = (pending){promise, NULL};"
				case "no-handled":
					before, after = "    promise->handled = true;",
						"    /* mutant: leave an awaited promise unhandled */"
				default:
					test.Fatal("unknown variant", variant)
				}
				if strings.Count(string(contents), before) != count {
					test.Fatal("mutant seam changed", variant)
				}
				contents = []byte(strings.ReplaceAll(string(contents), before, after))
			}
			if writeError := os.WriteFile(filepath.Join(directory, entry.Name()), contents, 0o600); writeError != nil {
				test.Fatal(writeError)
			}
		}
		library, buildError := native_runtime.RuntimeLibraryForSource(directory, code, options)
		if buildError != nil {
			test.Fatal(buildError)
		}
		binaryError = native.BuildWithRuntime(code, binary, options, library)
	}
	if binaryError != nil {
		test.Fatal(binaryError)
	}
	return binary
}

func asyncUnhandledRun(test *testing.T, binary, mode string) leak_check.Run {
	test.Helper()
	got, expired := timerRunWithin(
		5*time.Second,
		[]string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
		binary,
		mode,
	)
	if expired {
		test.Fatal("rejection harness missed its deadline")
	}
	return got
}

// Stopping cases keep the runtime's exact uncaught exit. Only finishing cases
// balance their counted owners; a panic deliberately leaves by _exit.
func asyncUnhandledDifference(mode string, counted bool, got leak_check.Run) string {
	if bytes.Contains(got.Stderr, []byte("Sanitizer")) || bytes.Contains(got.Stderr, []byte("runtime error:")) {
		return "sanitizer report"
	}
	if counted {
		if report := leak_check.Unbalanced(got); report != "" {
			return report
		}
		got.Stderr = leak_check.CountsLine.ReplaceAll(got.Stderr, nil)
	}
	for _, each := range asyncUnhandledCases {
		if each.name != mode {
			continue
		}
		exit, stderr := 0, ""
		if each.message != "" {
			exit, stderr = 70, "adamic: panic: Error: "+each.message+"\n"
		}
		if got.ExitCode != exit || string(got.Stdout) != each.stdout || string(got.Stderr) != stderr {
			return "exit or output differs"
		}
		return ""
	}
	return "unknown mode"
}

// Lowering now refuses the original void views. These runtime cases keep the
// queue-only owner, an awaited inner and dropped outer, and the timer checkpoint.
func TestAsyncUnhandledRejections(test *testing.T) {
	test.Parallel()
	for _, variant := range []struct {
		name    string
		options native_runtime.Options
	}{
		{"sanitized", native_runtime.Options{Sanitize: true}},
		{"release", native_runtime.Options{Release: true}},
	} {
		binary := asyncUnhandledBuild(test, "control", variant.options)
		for _, each := range asyncUnhandledCases {
			if each.message == "" {
				continue
			}
			test.Run(each.name+"/"+variant.name, func(test *testing.T) {
				test.Parallel()
				got := asyncUnhandledRun(test, binary, each.name)
				if difference := asyncUnhandledDifference(each.name, false, got); difference != "" {
					test.Fatalf("%s: %+v", difference, got)
				}
			})
		}
	}
	test.Run("handled-later/sanitized", func(test *testing.T) {
		test.Parallel()
		binary := asyncUnhandledBuild(test, "control", native_runtime.Options{Sanitize: true, Count: true})
		got := asyncUnhandledRun(test, binary, "handled-later")
		if difference := asyncUnhandledDifference("handled-later", true, got); difference != "" {
			test.Fatalf("%s: %+v", difference, got)
		}
		test.Log(strings.TrimSpace(string(got.Stderr)))
	})
}

// The checkpoint mutant reds TestAsyncUnhandledRejections/unhandled/sanitized
// and /chained/sanitized. The retain mutant reds /unhandled/sanitized with a
// sanitizer use-after-free. The handled-bit mutant reds /handled-later/sanitized.
func TestAsyncUnhandledRejectionMutants(test *testing.T) {
	test.Parallel()
	for _, variant := range []string{"skip-check", "no-retain", "no-handled"} {
		test.Run(variant, func(test *testing.T) {
			test.Parallel()
			counted := variant == "no-handled"
			binary := asyncUnhandledBuild(test, variant, native_runtime.Options{Sanitize: true, Count: counted})
			modes := []string{"unhandled"}
			if variant == "skip-check" {
				modes = append(modes, "chained")
			}
			if counted {
				modes = []string{"handled-later"}
			}
			for _, mode := range modes {
				got := asyncUnhandledRun(test, binary, mode)
				if asyncUnhandledDifference(mode, counted, got) == "" {
					test.Fatalf("%s survived %s: %+v", variant, mode, got)
				}
				if variant == "no-retain" && !strings.Contains(string(got.Stderr), "heap-use-after-free") {
					test.Fatalf("retain mutant must use a freed promise: %+v", got)
				}
				if variant == "skip-check" && got.ExitCode != 0 {
					test.Fatalf("checkpoint mutant must return silently: %+v", got)
				}
				if variant == "no-handled" &&
					(got.ExitCode != 70 || !strings.Contains(string(got.Stderr), "adamic: panic: Error: handled\n")) {
					test.Fatalf("handled mutant must falsely report: %+v", got)
				}
				test.Logf("TestAsyncUnhandledRejections/%s/sanitized reds with %s", mode, variant)
			}
		})
	}
}
