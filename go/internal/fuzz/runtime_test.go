package fuzz

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestFuzzerSharesRuntimeLibrary(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	checkout, prepareBuiltError := PrepareBuilt(
		"../../..",
		build_cache.Adamic(test),
		filepath.Join(directory, "checkout"),
	)
	if prepareBuiltError != nil {
		test.Fatal(prepareBuiltError)
	}
	for _, name := range []string{"library", "program"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			if name == "library" {
				library, runtimeLibraryError := native_runtime.RuntimeLibrary(
					"",
					native_runtime.Options{Sanitize: true},
				)
				if runtimeLibraryError != nil {
					test.Fatal(runtimeLibraryError)
				}
				// Reads: go/compiler/native_runtime/c/*.c
				checkoutLibrary, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
					filepath.Join(checkout.Root, "go", "compiler", "native_runtime", "c"),
					"",
					native_runtime.Options{Sanitize: true},
				)
				if runtimeLibraryForSourceError != nil {
					test.Fatal(runtimeLibraryForSourceError)
				}
				if checkoutLibrary != library {
					test.Fatalf("fuzzer uses %q, Build uses %q", checkoutLibrary, library)
				}
				return
			}
			outcome := checkout.Try("console.log('shared runtime');\n", filepath.Join(directory, "program"))
			if outcome.Verdict != Agreed {
				test.Fatalf("%s: %s\n%s", outcome.Verdict, outcome.Key, outcome.Detail)
			}
			if string(outcome.Native.Stdout) != "shared runtime\n" || outcome.Native.ExitCode != 0 {
				test.Fatalf("native: %#v", outcome.Native)
			}
		})
	}
}
