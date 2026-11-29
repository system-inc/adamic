package oracle

import (
	"strings"
	"testing"
)

// Engine 1's second shape (#db79g62, Adamic's ruling): a cast to an intersection of plain objects is a checked view of
// the checker's merged properties. The honest program prints what Node prints on the sanitized and release builds and
// the JavaScript backend: tsc's refined-field shape, an alias two deep, and optionality from the merge in both orders.
// Each lie stops at its read in the view's words, on every backend alike, while Node runs on: a member whose own field
// is wider than the merged one, written a number by an alias after the cast (Language's pin), and a value without a
// field the merge requires, in both orders (Adamic's premise 6). The fixtures sit outside fixtures, so they carry no
// counts row. Mutant: castRoad without its intersection arm, and none of the programs lowers.
func TestIntersectionTargetCast(t *testing.T) {
	t.Parallel()
	t.Run("honest", func(t *testing.T) {
		t.Parallel()
		program, path := castFixture(t, "cast_intersection_target/honest.ts")
		node := onNode(t, path)
		if node.exitCode != 0 || string(node.stdout) != "left\nright\n4\n5\n" {
			t.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		native, _ := natively(t, program)
		for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
			if difference := disagreement(node, result); difference != "" {
				t.Errorf("%s: %s: exit %d stdout %q stderr %q", backend, difference, result.exitCode, result.stdout, result.stderr)
			}
		}
	})
	for _, lie := range []struct{ name, stop, node string }{
		{"lie", "adamic: panic: field read failed: seen.a is not a string; expected string, found number\n", "casting\n5\n"},
		{"lie-required-first", "adamic: panic: field read failed: view(value).a is not initialized; expected number, found missing\n", "casting\nundefined\n"},
		{"lie-optional-first", "adamic: panic: field read failed: view(value).a is not initialized; expected number, found missing\n", "casting\nundefined\n"},
	} {
		t.Run(lie.name, func(t *testing.T) {
			t.Parallel()
			program, path := castFixture(t, "cast_intersection_target/"+lie.name+".ts")
			native, _ := natively(t, program)
			for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
				if result.exitCode != 70 || string(result.stdout) != "casting\n" || string(result.stderr) != lie.stop || strings.Contains(string(result.stderr), "cast failed") {
					t.Errorf("%s: exit %d, stdout %q, stderr %q; want 70 at the read, in the view's words, never at the cast", backend, result.exitCode, result.stdout, result.stderr)
				}
			}
			if node := onNode(t, path); node.exitCode != 0 || string(node.stdout) != lie.node {
				t.Fatalf("source on Node must run on: exit %d stdout %q", node.exitCode, node.stdout)
			}
		})
	}
}
