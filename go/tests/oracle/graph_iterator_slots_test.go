package oracle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// A collection's iterator stored back into what the collection holds closes a cycle, whatever the slot's type
// (#66acn2a): the review programs' Iterator<string> and IterableIterator<string>, Iterable<string>, a program's own
// Cursor interface, a type alias, a Set's iterator and a Map's entries. The slot links every shape the program has
// that can be seen as it, the MapIterator or SetIterator among them, and that iterator links its collection
// (libraryIteratorCaptures), so each is a graph program freed as one region: held to Node, and balanced by the
// counted build. Before, each counted and leaked 906 bytes.
//
// Iterator<string> is Iterator<string, any, any> by lib's defaults, which the cycle finder took for a template that
// holds nothing, so no walk entered the slot, until an any by default stopped counting (anyByDefault, Lower's find).
// Mutant: deriveTemplate's any test back on every argument, and every row but Cursor's and the control's leaks by
// the counted build.
func TestGraphIteratorSlotsByAssignability(test *testing.T) {
	test.Parallel()
	holder := func(slot, made string) string {
		return "type Holder = { cursor: " +
			slot +
			" | undefined };\nconst map = new Map<string, Holder>();\nconst holder: Holder = { cursor: undefined };\n" +
			"map.set('a'.repeat(2), holder);\nholder.cursor = " +
			made +
			";\nconsole.log(`${map.size}`);\n"
	}
	cases := []struct{ name, source string }{
		{"an Iterator<string> field", holder("Iterator<string>", "map.keys()")},
		{"an IterableIterator<string> field", holder("IterableIterator<string>", "map.keys()")},
		{"an Iterable<string> field", holder("Iterable<string>", "map.keys()")},
		{
			"a program's Cursor interface",
			"interface Step { readonly done?: boolean; readonly value: string | undefined }\n" +
				"interface Cursor { next(): Step }\n" +
				holder("Cursor", "map.keys()"),
		},
		{"a type alias", "type Keys = Iterator<string>;\n" + holder("Keys", "map.keys()")},
		{"a Map's entries", holder("Iterator<[string, Holder]>", "map.entries()")},
		{
			"a Set's values",
			"type Holder = { cursor: Iterator<Holder> | undefined };\nconst set = new Set<Holder>();\nconst holder: Holder = { cursor: undefined };\nset.add(holder);\nholder.cursor = set.values();\nconsole.log(`${set.size}`);\n",
		},
		{
			"the control, no iterator",
			"type Holder = { size: number };\nconst map = new Map<string, Holder>();\nconst holder: Holder = { size: 0 };\nmap.set('a'.repeat(2), holder);\nholder.size = map.size;\nconsole.log(`${map.size}`);\n",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.a")
			if writeError := os.WriteFile(path, []byte(testCase.source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			got, _ := natively(test, program)
			if difference := disagreement(truth, got); difference != "" {
				test.Fatalf(
					"native: %s; Node %q; native %q; stderr %q",
					difference,
					truth.stdout,
					got.stdout,
					got.stderr,
				)
			}
			counted := filepath.Join(test.TempDir(), "counted")
			if buildError := native.Build(
				native.C(program),
				counted,
				native_runtime.Options{Count: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			ran := execute(test, counted)
			if report := leak_check.Unbalanced(
				leak_check.Run{Stdout: ran.stdout, Stderr: ran.stderr, ExitCode: ran.exitCode},
			); report != "" {
				test.Fatal(report)
			}
		})
	}
}
