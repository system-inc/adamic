package native_test

import (
	"bytes"
	"context"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"os"
	"path/filepath"
	"testing"
)

// The golden is main 6a9ed29661b74858c086e4cd3a37ff019066299e's emitter output.
// Dropping optionalFunctionPresence's program gate reds this byte comparison.
func TestRegExpUnservedEmissionMatchesMain(test *testing.T) {
	test.Parallel()
	checked, loadError := load.Load([]string{
		"../../tests/oracle/testdata/regexp_served_values/no_relation_presence.a",
	})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), checked)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	if program.RegExpServedView {
		test.Fatal("no relation acquired the served-program flag")
	}
	want, readError := os.ReadFile("testdata/regexp-structural/no-relation.golden")
	if readError != nil {
		test.Fatal(readError)
	}
	got := []byte(native.C(program))
	if !bytes.Equal(got, want) {
		path := filepath.Join(test.TempDir(), "actual.c")
		if writeError := os.WriteFile(path, got, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		test.Fatalf("emitted bytes differ from main: got %d, want %d; actual %s", len(got), len(want), path)
	}
	test.Logf("byte-identical to main: %d bytes", len(got))
}
