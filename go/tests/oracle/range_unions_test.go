package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A closed range type ({ pos; end }) is held as a Union in a program with the NodeArray layout (#hae423v), and a
// NodeArray going where one is held is served: pos and end are read, written, written when optional and
// destructured through it by a kind dispatch, and agree with Node natively, sanitized and on JavaScript. The
// programs in testdata/range_unions send a NodeArray and an object through the same function (a Node alone in
// node_through_range.a), write through tsc's upcast in setTextRangeEnd (upcast_write.a), read a class with get
// pos() through the dispatch's object arm, which runs the getter (getter_through_range.a, Lower's Must 3),
// compare one value held as an object in one slot and as a range type's union in another (equality.a), and read
// a literal built as an object back through the dispatch (object_literal.a).
//
// Mutants (scratch-ha1/): the object arm built as a dynamic read finishAccessors never sees, which turns
// getter_through_range.a red; the array arm's narrow made unchecked, which checkRangeUnionReads stops at
// lowering, turning every program here red.
func TestRangeUnionsAgreeWithNode(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/range_unions"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 8 {
		test.Fatalf(
			"%d programs in %s, want 8: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}

// What the dispatch doesn't serve still stops: a NodeArray going where a type with a member beyond pos and end is
// held, which is held as an object, stops at shapeFit as any array there does; and an array interface without
// the NodeArray layout, the nearest a plain array comes to a { pos; end } slot (a plain array has no pos and
// doesn't type-check there), stops where its type is held, before any slot takes it.
func TestRangeUnionsStopWhereNotServed(test *testing.T) {
	test.Parallel()
	const header = "interface TextRange { pos: number; end: number; }\ninterface Node { kind: number; }\ninterface NodeArray<T extends Node> extends Array<T>, TextRange { hasTrailingComma: boolean; transformFlags: number; }\n"
	const nodes = "const nodes = [{ kind: 1 }] as NodeArray<Node>;\nnodes.pos = 0;\nnodes.end = 2;\nnodes.hasTrailingComma = true;\nnodes.transformFlags = 0;\n"
	for _, probe := range []struct {
		name, source, stops string
		runs                bool
	}{
		{"wide_target", header +
			"interface Wide { pos: number; end: number; hasTrailingComma: boolean; }\n" +
			"function flag(range: Wide): boolean { return range.hasTrailingComma; }\n" +
			nodes +
			"console.log(String(flag(nodes)));\n", "an array going where a plain object type is held", true},
		{
			"array_without_layout",
			header +
				"interface Spans extends Array<Node>, TextRange {}\nfunction width(range: TextRange): number { return range.end - range.pos; }\nfunction measure(spans: Spans): number { return width(spans); }\nconsole.log('ok');\n",
			"Spans",
			false,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), probe.name+".a")
			if writeError := os.WriteFile(path, []byte(probe.source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			if probe.runs {
				if truth := onNode(test, path); truth.exitCode != 0 {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
			}
			_, loweredError := lowered(test, path)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) || !strings.Contains(loweredError.Error(), probe.stops) {
				test.Fatalf("want it NotYet naming %q, got %v", probe.stops, loweredError)
			}
		})
	}
}
