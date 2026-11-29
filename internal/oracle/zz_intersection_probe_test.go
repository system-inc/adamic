package oracle

import "testing"

// Probe for engine 1's second shape, never merged: every program on Node, natively (sanitized), released and on the
// JavaScript backend, logged whole so the oracle test's expectations come from the run.
func TestIntersectionTargetProbe(t *testing.T) {
	for _, name := range []string{"honest", "lie", "lie-required-first", "lie-optional-first"} {
		program, path := castFixture(t, "cast_intersection_target/"+name+".ts")
		node := onNode(t, path)
		t.Logf("%s node: exit %d stdout %q stderr %q", name, node.exitCode, node.stdout, node.stderr)
		native, _ := natively(t, program)
		for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
			t.Logf("%s %s: exit %d stdout %q stderr %q disagreement %q", name, backend, result.exitCode, result.stdout, result.stderr, disagreement(node, result))
		}
	}
}
