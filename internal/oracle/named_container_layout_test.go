package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A named container seen through a wider readonly slot is read as the slot holds its elements, while it's
// stored as its own type says (#3vsp1ds). invariant-mutable lets it in, since the slot can't write, and on
// main aea71e38 each n row lowered: a number[] through readonly (number | string)[] (n01, and n06 as an
// argument to such a parameter) and through a readonly field of that type (n02, and n04 by a spread that
// copies the field) segfaulted natively after printing undefined where Node printed 0 and 1, and a
// Map<string, number> through ReadonlyMap<string, number | string> (n03, and n05 in a union with string)
// printed "a = undefined" for Node's "a = 0". Each now stops in elementsHeldOtherwise's words, in .a and
// .ts. The controls lower and agree with Node on release, sanitized native and the JavaScript backend:
// numbers read as number | undefined (c01), whose NaN-packed undefined holds every number as itself, and
// strings (c02) and objects (c03) read as a union, whose box for a reference is the reference, and a
// never[] (c04, tsc's emptyArray) seen through two wider readonly slots, since it holds nothing to read.
// A destructuring declaration with no type of its own reads each element at the initializer's type, so
// the pattern's implied [any, any] is no slot: a tuple a call returns (c05, collections.a's shape) and a
// Map entry and an as const literal (c06, host_map_union.a's and gaps.a's) lower and agree. An annotated
// pattern is a slot its bindings read through, and n07, a number[] destructured as readonly
// (number | string)[], stops. A destructuring assignment's right side is the same: [first, second] = tuple
// gets the targets' types as its contextual type, and each element is written into its target, which
// judges it there (c08, the shape of #fsb6n82's union_local). A non-null assertion between the pattern and
// its value takes only undefined and null away, so const [specifier, mode] = memoizedReverseKeys.get(key)!
// (tsc's moduleNameResolver.ts) reads each element at the map's own tuple: c09, and c10 with an arm that
// holds undefined and a parenthesized operand, lower in .ts and agree (#m5mfr6d), and stopped on main at
// elementsHeldOtherwise's [any, any]. Their .a twins stop at .a's refusal of ! itself. An any source keeps
// its stop through the !: a Map of any (k03), an any result (k04), and an any cast without one (k05). An
// annotated parameter pattern (k07) lowers in .ts, as on main; an unannotated one doesn't type-check, and
// an annotated [any, any] declaration through the ! (n08) keeps its any refusal.
// k01, a number[] passed as readonly unknown[], stops at the handoff, since a read of an unknown[] element
// decodes reference storage only (#v6st7tf). An any element is left to
// the rules that judge a library's any result, and each road stops or agrees there (Compiler's question on
// ec279b23): Object.values' any[] into readonly number[] lowers and agrees (c07), and into readonly
// (number | string)[] stops at Object.values' own homogeneous-value refusal (k02). Whoever lifts that
// refusal meets k02, and owes this walk an any element it can name. Each program's whole stop
// is pinned in its .stop file, or "lowers". Mutants: elementsHeldOtherwise judging only fresh values again,
// and every n row lowers and goes red here; patternInitializer stopping at a non-null assertion again, and
// c09.ts and c10.ts stop and go red here.
func TestNamedContainerLayout(test *testing.T) {
	test.Parallel()
	directory := "internal/oracle/testdata/named_container_layout"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(directory, entry.Name())
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			expected, readError := os.ReadFile(absolute + ".stop")
			if readError != nil {
				test.Fatal(readError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source Node: exit %d stderr %q", truth.exitCode, truth.stderr)
			}
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				if loweredError == nil {
					test.Fatalf("lowered, want %q", stop)
				}
				if got := strings.ReplaceAll(
					loweredError.Error(),
					strings.TrimSuffix(absolute, path),
					"",
				); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			sanitized, _ := natively(test, program)
			for _, backend := range []struct {
				name string
				got  run
			}{
				{"release", released(test, program)},
				{"sanitized", sanitized},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Fatalf(
						"%s: %s: Node %q, %s %q",
						backend.name,
						difference,
						truth.stdout,
						backend.name,
						backend.got.stdout,
					)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 48 {
		test.Fatalf("found %d programs, want 48", programs)
	}
}
