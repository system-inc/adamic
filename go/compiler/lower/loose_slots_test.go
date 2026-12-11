package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// looseLowered loads and lowers one program, or returns why it couldn't.
func looseLowered(path string) error {
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		return loadError
	}
	_, lowerError := Lower(context.Background(), program)
	return lowerError
}

// looseFixture writes a loose_slot_cycles pin's committed text into a file of its own.
func looseFixture(test *testing.T, name string) string {
	test.Helper()
	source, readError := os.ReadFile(filepath.Join("../../tests/oracle/testdata/loose_slot_cycles", name+".ts"))
	if readError != nil {
		test.Fatal(readError)
	}
	path := filepath.Join(test.TempDir(), name+".ts")
	if writeError := os.WriteFile(path, source, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

// TestLooseSlotStopsUnderProgramRegion holds the stop with a Program region on: its discovery lowering
// neither gathers H nor judges (looseSlotStop), so the lowering after it is what stops g13 and l03.
// Ruling: Adamic.md#memory.unknown-typed-slot.
func TestLooseSlotStopsUnderProgramRegion(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"g13_self_unknown", "l03_two_hops"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load([]string{looseFixture(test, name)})
			if loadError != nil {
				test.Fatal(loadError)
			}
			_, lowerWithOptionsError := LowerWithOptions(context.Background(), program, Options{ProgramRegion: true})
			var notYet *NotYet
			if !errors.As(lowerWithOptionsError, &notYet) || !strings.HasSuffix(notYet.What, looseStopWords) {
				test.Fatalf("got %v, want the loose-slot stop with a Program region on", lowerWithOptionsError)
			}
			test.Logf("stop: %v", lowerWithOptionsError)
		})
	}
}

// TestLooseSlotStopsK17AndK18 holds Lower's two roads (#kaz4pk8) to the loose-slot stop, where the value
// enters the loose slot: k17, a captured unknown whose closure is stored in a declared field, and k18, a
// cycle entering an unknown field by an initializer and closing at a declared field. They were the
// declared arm's reason to be, and the entry arm holds both.
// Ruling: Adamic.md#memory.unknown-typed-slot.
func TestLooseSlotStopsK17AndK18(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"k17_captured_unknown", "k18_entry_then_declared"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			looseLoweredError := looseLowered(looseFixture(test, name))
			if looseLoweredError == nil || !strings.Contains(looseLoweredError.Error(), looseStopWords) {
				test.Fatalf("got %v, want the loose-slot stop", looseLoweredError)
			}
			test.Logf("stop: %v", looseLoweredError)
		})
	}
}
