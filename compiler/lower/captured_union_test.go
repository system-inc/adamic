package lower

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/compiler/ir"
)

// A captured let of differently held members lowers to one cell holding the Union, the same payload
// an uncaptured one has and a placeholder one already had: no placeholder, and every closure that
// reads or writes it carries that one cell (#n7sx9gz). The oracle's TestCapturedUnionAgrees runs them.
// closures counts the function values in the fixture that reach the cell, each of which must carry
// it. The declaring function's own reads and writes don't count, since it holds the cell itself.
func TestCapturedUnionLowersToOneCell(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		fixture, name string
		closures      int
	}{
		{"class", "active", 5},
		{"object", "active", 5},
		{"by_value", "active", 3},
		{"released", "active", 2},
		// assign writes the cell and onPropertySet, the callback it's nested in, carries it there.
		{"nested", "extended", 2},
		{"alternating", "active", 2},
		{"graph", "active", 2},
		// report is the only closure: run writes the cell itself, as the function that declares it,
		// and each Session holds report, not a closure of its own (measured 1 on 54397e8f's proof).
		{"cycle", "active", 1},
	} {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(probe.fixture+extension, func(test *testing.T) {
				test.Parallel()
				source, readError := os.ReadFile(
					filepath.Join("..", "..", "internal", "oracle", "testdata", "captured_union", probe.fixture+".ts"),
				)
				if readError != nil {
					test.Fatal(readError)
				}
				program, lowerSourceAsError := lowerSourceAs(test, string(source), extension)
				if lowerSourceAsError != nil {
					test.Fatal(lowerSourceAsError)
				}
				found := false
				for index, local := range program.Locals {
					if local.Name != probe.name {
						continue
					}
					found = true
					if local.Type != ir.Union || !local.Captured || local.Placeholder != "" {
						test.Fatalf(
							"%s: Type %v Captured %t Placeholder %q, want a captured Union that isn't a placeholder",
							local.Name,
							local.Type,
							local.Captured,
							local.Placeholder,
						)
					}
					test.Logf("%s: graph cell %t", local.Name, local.GraphCell)
					if (probe.fixture == "graph" || probe.fixture == "cycle") && !local.GraphCell {
						test.Errorf("%s: not a graph cell, though it's on a cycle", local.Name)
					}
					closures := 0
					for _, function := range program.Functions {
						if slices.Contains(function.Environment, index) {
							closures++
						}
					}
					test.Logf("%s: %d closures carry its cell", local.Name, closures)
					if closures < probe.closures {
						test.Errorf(
							"%s: %d closures carry its cell, want the %d that read or write it",
							local.Name,
							closures,
							probe.closures,
						)
					}
				}
				if !found {
					test.Fatalf("no local named %s", probe.name)
				}
			})
		}
	}
}

// A captured boolean | undefined lowers to a cell holding adamic_value's maybe_boolean byte (#fds729j):
// the local keeps its MaybeBoolean type, and every closure that reads or writes it carries the cell.
// closures counts the function values in the fixture that name it. async and early stop at other
// walls, which the oracle's TestCapturedMaybeBooleanStops pins.
func TestCapturedMaybeBooleanLowersToOneCell(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		fixture, name string
		closures      int
	}{
		{"uninitialized", "seen", 1},
		{"initialized", "seen", 1},
		// show, a nested function declaration, carries the cell in its Environment as an arrow does
		// (measured in J-4hkj0ar).
		{"hoisted", "seen", 1},
		{"written", "seen", 2},
		// run reads the cell itself, as the function that declares it; write is the only closure.
		{"read_after", "seen", 1},
		{"optional_parameter", "recursive", 1},
		{"narrowed", "seen", 3},
		{"reporter", "pretty", 2},
	} {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(probe.fixture+"_"+probe.name+extension, func(test *testing.T) {
				test.Parallel()
				source, readError := os.ReadFile(
					filepath.Join(
						"..", "..", "internal", "oracle", "testdata", "captured_maybe_boolean", probe.fixture+".ts",
					),
				)
				if readError != nil {
					test.Fatal(readError)
				}
				program, lowerSourceAsError := lowerSourceAs(test, string(source), extension)
				if lowerSourceAsError != nil {
					test.Fatal(lowerSourceAsError)
				}
				found := false
				for index, local := range program.Locals {
					if local.Name != probe.name {
						continue
					}
					found = true
					if local.Type != ir.MaybeBoolean || !local.Captured {
						test.Fatalf(
							"%s: Type %v Captured %t, want a captured boolean | undefined",
							local.Name,
							local.Type,
							local.Captured,
						)
					}
					closures := 0
					for _, function := range program.Functions {
						if slices.Contains(function.Environment, index) {
							closures++
						}
					}
					test.Logf("%s: %d closures carry its cell", local.Name, closures)
					if closures < probe.closures {
						test.Errorf(
							"%s: %d closures carry its cell, want the %d that read or write it",
							local.Name,
							closures,
							probe.closures,
						)
					}
				}
				if !found {
					test.Fatalf("no local named %s", probe.name)
				}
			})
		}
	}
}
