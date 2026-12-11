//go:build darwin

package apple

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/internal/apple/generate"
)

// The leaf table and the declarations left out for deprecation are generated beside the bindings
// from this Mac's SDK, and that's what the compiler reads (go/internal/apple/generate, leaves.go). These
// are the same two, checked in, so a new SDK that adds a reference path, or a declaration deprecated
// or put back, changes a reviewed file instead of changing what the cycle finder believes silently.
// ADAMIC_UPDATE_LEAVES=1 writes them from the SDK.
func TestLeafTableIsTheSdks(test *testing.T) {
	test.Parallel()
	output, fromSdkError := generate.FromSdk(
		context.Background(),
		"macosx",
		"macos",
		[]string{"AppKit", "CoreGraphics", "Foundation"},
	)
	if fromSdkError != nil {
		test.Fatal(fromSdkError)
	}
	deprecated := []string{}
	for _, file := range output.Files {
		for _, line := range strings.Split(string(file.Content), "\n") {
			if strings.HasPrefix(line, "// Skipped ") && strings.HasSuffix(line, ": deprecated on macos.") {
				deprecated = append(
					deprecated,
					strings.TrimPrefix(line, "// Skipped ")+" ("+strings.TrimSuffix(file.Path, ".d.ts")+")",
				)
			}
		}
	}
	sort.Strings(deprecated)
	generated := map[string][]byte{
		"leaves-macos.txt": output.Leaves,
		"deprecated-macos.txt": []byte(
			"# Declarations the bindings leave out because they're deprecated on macOS: Apple's \"don't use\"\n" +
				"# (go/internal/apple/README.md). Generated with the leaf table; " +
				"TestLeafTableIsTheSdks holds it to the SDK.\n" +
				strings.Join(deprecated, "\n") +
				"\n",
		),
	}
	for name, content := range generated {
		if os.Getenv("ADAMIC_UPDATE_LEAVES") != "" {
			if writeError := os.WriteFile(name, content, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			continue
		}
		checkedIn, readError := os.ReadFile(name)
		if readError != nil {
			test.Fatal(readError)
		}
		if string(checkedIn) != string(content) {
			test.Errorf(
				"%s differs from what this SDK generates: review the difference, then ADAMIC_UPDATE_LEAVES=1 go test -run TestLeafTableIsTheSdks ./go/internal/apple/",
				name,
			)
		}
	}
	if !strings.Contains(string(output.Leaves), "\nleaf NSURL\n") ||
		strings.Contains(string(output.Leaves), "\nleaf NSTimer\n") {
		test.Error("the ruling's leaves moved: Url should be one, Timer not")
	}
}

// The ruling's fixtures (#91ha8gs), against the bindings generated from this Mac's SDK: each program
// says on a want: line whether it's accepted or what refuses it.
func TestDelegateCyclesAgainstTheSdk(test *testing.T) {
	test.Parallel()
	programs, globError := filepath.Glob(filepath.Join("testdata", "cycles", "*.a"))
	if globError != nil || len(programs) == 0 {
		test.Fatalf("no programs in testdata/cycles: %v", globError)
	}
	for _, program := range programs {
		test.Run(filepath.Base(program), func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(program)
			if readError != nil {
				test.Fatal(readError)
			}
			want := ""
			for _, line := range strings.Split(string(source), "\n") {
				if found, ok := strings.CutPrefix(line, "// want: "); ok {
					want = found
				}
			}
			if want == "" {
				test.Fatal("no want: line")
			}
			refusal := compileRefusal(program)
			switch {
			case want == "accepted" && refusal != nil:
				test.Fatalf("refused: %v", refusal)
			case want != "accepted" && (refusal == nil || !strings.Contains(refusal.Error(), want)):
				test.Fatalf("want a refusal containing %q, got %v", want, refusal)
			}
		})
	}
}

// compileRefusal is what refuses program, loading it or lowering it, or nil when both accept it.
func compileRefusal(program string) error {
	loaded, loadError := load.Load([]string{program})
	if loadError != nil {
		return loadError
	}
	if _, lowerError := lower.Lower(context.Background(), loaded); lowerError != nil {
		return lowerError
	}
	return nil
}
