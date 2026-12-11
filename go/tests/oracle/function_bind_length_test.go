package oracle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// Local bound lengths use runtime metadata, while Function-typed graph views
// retain their independent dynamic-property boundary. The typed arrow prevents
// replacing runtime metadata with its wider declared signature's arity.
func TestFunctionBindLengthFunctionSlot(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, stdout, line string }{
		{"length_function_slot.ts", "1\n", ":2:"},
		{"length_returned.ts", "1\n", ":8:"},
		{"length_field.ts", "2\n", ":5:"},
		{"length_array.ts", "2\n3\n", ":5:"},
		{"length_method.ts", "2 1\n", ":9:"},
		{"length_typed_arrow.ts", "1 0\n", ":3:"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/bind_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != probe.stdout {
				test.Fatalf("source Node: %+v", truth)
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil ||
				!strings.Contains(loweredError.Error(), "a dynamic-shape object in a graph program") ||
				!strings.Contains(loweredError.Error(), probe.file+probe.line) {
				test.Fatalf("want existing graph/dynamic stop at Function.length, got %v", loweredError)
			}
		})
	}
}

// Removing the local length stop exposes the separate unknown-function boundary
// in this helper. Class method entries retain the metadata stop.
func TestFunctionBindKeyedLength(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, stdout string }{
		{"keyed_length_two.a", "1\n"},
		{"keyed_length_zero.a", "0\n"},
		{"keyed_length_method.a", "2\n"},
		{"keyed_length_default.a", "1\n"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/bind_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || string(truth.stdout) != probe.stdout || len(truth.stderr) != 0 {
				test.Fatalf("source Node: %+v", truth)
			}
			what := "a function viewed as unknown or object (dynamic function descriptors)"
			if probe.file == "keyed_length_method.a" {
				what = "a bound function's length (bound length metadata)"
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil || !strings.Contains(loweredError.Error(), what) {
				test.Fatalf("want %s, got %v", what, loweredError)
			}
			compiler := build_cache.AdamicBuiltElsewhere(test)
			for _, backend := range []string{"c", "js"} {
				stopped := execute(test, compiler, backend, path)
				if stopped.exitCode == 0 || !strings.Contains(string(stopped.stderr), what) {
					test.Fatalf("%s must stop before emission: %+v", backend, stopped)
				}
			}
		})
	}
}
