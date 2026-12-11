package oracle

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A .ts cast that keeps undefined or null passes them through and runs the inner cast's own road on the present
// value (keepsNullishCast, #b5w3ycg). The honest program, tsc's `node as L | undefined` with a present value, an
// undefined one and a null one at the cast, prints what Node prints on the sanitized and release builds and the
// JavaScript backend. The lie, a present Expression of another kind at the cast, fails the tag test the cast from
// Expression to Literal makes, on each of them alike: exit 70, the panic interfaceCast's check makes
// (TestInterfaceCastOracle's wrong-kind), worded on the present types, while Node runs on. The fixtures sit in a
// directory of their own, outside fixtures, so they carry no counts row.
// Mutants: the keeps-nullish road removed (the cast stops as before), and neither program lowers, so both rows go
// red. The check skipped, its CheckedCast replaced by the value it tests, held below: the lie runs on natively.
func TestKeepsNullishCastRunsItsPresentRoad(test *testing.T) {
	test.Parallel()
	test.Run("honest", func(test *testing.T) {
		test.Parallel()
		program, path := castFixture(test, "cast_keeps_nullish/honest.ts")
		node := onNode(test, path)
		if node.exitCode != 0 || string(node.stdout) != "seven 7\nabsent\nundefined\nseven\nnull\n" {
			test.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		native, _ := natively(test, program)
		for backend, result := range map[string]run{
			"native":     native,
			"release":    released(test, program),
			"JavaScript": onJavaScriptBackend(test, program),
		} {
			if difference := disagreement(node, result); difference != "" {
				test.Errorf(
					"%s: %s: exit %d stdout %q stderr %q",
					backend,
					difference,
					result.exitCode,
					result.stdout,
					result.stderr,
				)
			}
		}
	})
	test.Run("lie", func(test *testing.T) {
		test.Parallel()
		program, path := castFixture(test, "cast_keeps_nullish/lie.ts")
		if node := onNode(test, path); node.exitCode != 0 || string(node.stdout) != "casting\nobject\n" {
			test.Fatalf(
				"source on Node must run on: exit %d stdout %q stderr %q",
				node.exitCode,
				node.stdout,
				node.stderr,
			)
		}
		want := run{
			stdout:   []byte("casting\n"),
			stderr:   []byte("adamic: panic: cast failed: this Expression is not a Literal\n"),
			exitCode: 70,
		}
		native, _ := natively(test, program)
		for backend, result := range map[string]run{
			"native":     native,
			"release":    released(test, program),
			"JavaScript": onJavaScriptBackend(test, program),
		} {
			if difference := disagreement(want, result); difference != "" {
				test.Errorf(
					"%s: %s: exit %d stdout %q stderr %q",
					backend,
					difference,
					result.exitCode,
					result.stdout,
					result.stderr,
				)
			}
		}
		changes := 0
		skip := func(node ir.Node) ir.Node {
			if cast, ok := node.(ir.CheckedCast); ok {
				changes++
				return cast.Value
			}
			return node
		}
		program.Main = mutateReadiness(program.Main, skip)
		for index := range program.Functions {
			program.Functions[index].Body = mutateReadiness(program.Functions[index].Body, skip)
		}
		if changes != 1 {
			test.Fatalf("the no-check mutant changed %d checks, want the cast's one", changes)
		}
		if mutant, _ := nativelyUncached(test, program); mutant.exitCode == 70 || disagreement(want, mutant) == "" {
			test.Fatalf(
				"the no-check mutant escaped: exit %d stdout %q stderr %q",
				mutant.exitCode,
				mutant.stdout,
				mutant.stderr,
			)
		}
	})
}
