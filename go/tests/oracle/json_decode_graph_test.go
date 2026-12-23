package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// The decoder makes its objects and arrays in the runtime with no graph plan. In a graph program, a
// decoded value that holds a container could be closed into a cycle outside every region: on main
// 72f23939, `b.kids.push(a)` over a decoded Tree left 6 of 51 values unfreed by the counted build,
// with LeakSanitizer reporting nothing (#bvsjdte). Until the decoder takes the plan (2b), such a
// decode is NotYet in a graph program, and only there: the boundary runs only when the program seeds
// a graph region (graph_types.go's graphTypes returns before it when nothing seeds).
//
// Mutant: drop the ir.JsonDecode case from graphAdoptionBoundary, and the first two cases lower;
// the first then leaks by the counted build (the probe's 45 of 51).
const jsonDecodeGraphTree = `import { decodeJson } from 'adamic';
interface Tree {
	name: string;
	kids: Tree[];
}
`

func TestJsonDecodeInAGraphProgram(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name, source string
		stopped      bool
	}{
		// The leak itself: a decoded Tree given a cycle.
		{
			"decoded value on a cycle",
			jsonDecodeGraphTree + `const result = decodeJson<Tree>('{"name":"a","kids":[{"name":"b","kids":[]}]}');
if (result.outcome !== 'Failure') {
	const a = result.value;
	const b = a.kids[0];
	if (b !== undefined) {
		b.kids.push(a);
		console.log(` + "`${a.name} ${b.name} ${b.kids.length}`" + `);
	}
}
`,
			true,
		},
		// A literal Tree cycle seeds the program; the decode never joins it, and still stops, since a
		// seed anywhere makes every decoded Tree a value the program could close a cycle through.
		{"seeded elsewhere", jsonDecodeGraphTree + `const x: Tree = { name: 'x' + '', kids: [] };
const y: Tree = { name: 'y' + '', kids: [x] };
x.kids.push(y);
const result = decodeJson<Tree>('{"name":"a","kids":[]}');
console.log(result.outcome === 'Failure' ? result.message : ` + "`${result.value.name} ${x.kids.length}`" + `);
`, true},
		// The same decode with no cycle anywhere seeds nothing, so the program isn't a graph program.
		{
			"no graph program",
			jsonDecodeGraphTree + `const result = decodeJson<Tree>('{"name":"a","kids":[{"name":"b","kids":[]}]}');
if (result.outcome !== 'Failure') {
	const b = result.value.kids[0];
	console.log(` + "`${result.value.name} ${b === undefined ? '-' : b.name}`" + `);
}
`,
			false,
		},
		// A decoded value that holds no container holds nothing a cycle could return through, so a
		// graph program may decode it.
		{"flat decode in a graph program", jsonDecodeGraphTree + `const x: Tree = { name: 'x' + '', kids: [] };
const y: Tree = { name: 'y' + '', kids: [x] };
x.kids.push(y);
const result = decodeJson<{ readonly name: string; readonly count: number }>('{"name":"a","count":2}');
console.log(result.outcome === 'Failure' ? result.message : ` +
			"`${result.value.name} ${result.value.count} ${x.kids.length}`" + `);
`, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.a")
			if writeError := os.WriteFile(path, []byte(testCase.source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			program, loweredError := lowered(test, path)
			if testCase.stopped {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					!strings.Contains(notYet.What, "decodeJson<Tree> in a graph program") {
					test.Fatalf("got %v, want the decode stopped in a graph program", loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			// What lowers runs as Node does and frees everything, judged by the counted build, which is
			// exact where LeakSanitizer misses cycles this small.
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
