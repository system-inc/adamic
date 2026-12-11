package oracle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// p1 of #hny64km (Memory's): graphFlows' collect now stops at a demanded local some node writes with a
// value it doesn't follow (go/compiler/lower/graph_flow.go's graphLocalWrites), and a for-of binding over
// a list of nodes isn't one. Its elements were planned where they were stored, and a fresh literal the
// body assigns it is a source as any assignment's value is, so the loop still lowers, the literal is
// planned into the cycle it's stored in, and the counted build frees everything. Held to Node and the
// counted build, over a local array and over an array literal, whose elements are the binding's
// sources too. A counted build runs here, not in go/compiler/lower, which builds no binaries.
func TestGraphFlowReboundBinding(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, iterable string }{
		{"over a local array", "cells"},
		{"over an array literal", "[a, b]"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source := `interface Cell { name: string; next: Cell | undefined }
const a: Cell = { name: 'a' + '', next: undefined };
const b: Cell = { name: 'b' + '', next: a };
a.next = b; // a cycle: the program is a graph program
const cells: Cell[] = [a, b];
for (let cell of ` + testCase.iterable + `) {
	cell = { name: cell.name + '!', next: a };
	b.next = cell;
}
let names = '';
let at: Cell | undefined = a;
for (let i = 0; i < 4 && at !== undefined; i++) {
	names += at.name + ' ';
	at = at.next;
}
console.log(names + String(cells.length));
`
			path := filepath.Join(test.TempDir(), "main.a")
			if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			if len(program.GraphTypes) == 0 {
				test.Fatal("no graph types selected, so the loop measures nothing of graph regions")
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
