package recipe_reads

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every text the kit and its Controls replace is in this go and this tree, once, and each file still parses with it
// replaced, so a go upgrade, or an edit to build_cache or to a control's recipe, that moves one is red here with the
// words that say what to do. Mutant: the build's label put on a line build_cache doesn't have.
func TestEachTextTheKitReplacesIsThere(test *testing.T) {
	test.Parallel()
	goroot, gorootError := GoRoot()
	if gorootError != nil {
		test.Fatal(gorootError)
	}
	// Reads: go/compiler/build_cache/buildcache.go
	// Reads: go/compiler/build_cache/trace.go
	// Reads: go/compiler/native_runtime/library.go
	// Reads: go/internal/flow/corpus_products_test.go
	// Reads: go/tests/oracle/record_union_slots_test.go
	root := filepath.Join("..", "..", "..", "..", "..")
	patches := slices.Concat(KitPatches, ControlPatches)
	overlay, overlayError := LayOverlay(goroot, root, test.TempDir(), patches, ControlFiles)
	if overlayError != nil {
		test.Fatal(overlayError)
	}
	contents, readError := os.ReadFile(overlay)
	if readError != nil {
		test.Fatal(readError)
	}
	var laid struct{ Replace map[string]string }
	if decodeError := json.Unmarshal(contents, &laid); decodeError != nil {
		test.Fatal(decodeError)
	}
	if want := len(patches) + 1 + len(ControlFiles); len(laid.Replace) != want {
		test.Errorf("the overlay replaces %d files, want %d", len(laid.Replace), want)
	}
	for path, target := range laid.Replace {
		_, parseError := parser.ParseFile(token.NewFileSet(), target, nil, parser.SkipObjectResolution)
		if parseError != nil {
			test.Errorf("%s with its text replaced: %v", path, parseError)
		}
	}
}

// A text that is gone, or there twice, stops the kit with the file, the text and where to mend it. Mutant: a text that
// isn't there passed over.
func TestATextThatMovedStopsTheKit(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	if writeError := os.WriteFile(filepath.Join(root, "a.go"), []byte("one two two"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	for text, want := range map[string]string{
		"one":   "",
		"two":   "holds this text 2 times",
		"three": "holds this text 0 times",
	} {
		patches := []Patch{{"a.go", false, [][2]string{{text, "new"}}}}
		_, overlayError := LayOverlay("", root, test.TempDir(), patches, nil)
		if want == "" {
			if overlayError != nil {
				test.Errorf("%q: %v, want it replaced", text, overlayError)
			}
			continue
		}
		if overlayError == nil || !strings.Contains(overlayError.Error(), want) ||
			!strings.Contains(overlayError.Error(), "a.go of this tree") {
			test.Errorf("%q: %v, want an error that names a.go and %q", text, overlayError, want)
		}
	}
}
