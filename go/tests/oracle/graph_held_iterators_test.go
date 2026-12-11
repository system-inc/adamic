package oracle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// Row 13 of #bvsjdte's inventory: a collection's library iterator held in a graph slot on a cycle,
// the iterator holding its collection and the collection holding the graph back. The iterator's
// state, next closure and object are adopted when the collection is a graph member (map_set.c's
// adamic_collection_iterator), and the re-probes freed everything by the counted build, matching
// Node, with an object-literal control beside them (#djwd1t2, Codex 01a1c4c5-3c8e on main 32e7abb8:
// 18 of 18 for each). These pin it, held to Node and balanced by the counted build.
//
// Mutant: map_set.c adopts none of the iterator's three allocations when its collection is a graph
// member, and "a Map's values()" and "a Set's values()" leak by the counted build.
func TestGraphHeldIterators(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, source string }{
		{"a Map's values()", `interface Node { name: string; next: Node[]; iterators: MapIterator<Node>[] }
const a: Node = { name: 'a' + '', next: [], iterators: [] };
const b: Node = { name: 'b' + '', next: [a], iterators: [] };
a.next.push(b); // a cycle: the program is a graph program
const map = new Map<string, Node>([[a.name, a]]);
a.iterators.push(map.values()); // a holds the iterator, the iterator holds map, map holds a
const got = map.get('a');
console.log(` + "`${a.name} ${a.iterators.length} ${map.size} ${got === undefined ? -1 : got.iterators.length}`" + `);
`},
		{"a Set's values()", `interface Node { name: string; next: Node[]; iterators: SetIterator<Node>[] }
const a: Node = { name: 'a' + '', next: [], iterators: [] };
const b: Node = { name: 'b' + '', next: [a], iterators: [] };
a.next.push(b); // a cycle: the program is a graph program
const set = new Set<Node>([a]);
a.iterators.push(set.values());
console.log(` + "`${a.name} ${a.iterators.length} ${set.size}`" + `);
`},
		{"the control", `interface Node { name: string; next: Node[]; iterators: { map: Map<string, Node> }[] }
const a: Node = { name: 'a' + '', next: [], iterators: [] };
const b: Node = { name: 'b' + '', next: [a], iterators: [] };
a.next.push(b); // a cycle: the program is a graph program
const map = new Map<string, Node>([[a.name, a]]);
a.iterators.push({ map: map });
const got = map.get('a');
console.log(` + "`${a.name} ${a.iterators.length} ${map.size} ${got === undefined ? -1 : got.iterators.length}`" + `);
`},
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
