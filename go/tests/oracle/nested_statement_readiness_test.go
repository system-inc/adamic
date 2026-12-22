package oracle

import (
	"path/filepath"
	"testing"
)

// A void or never call used as a value, a write under a comma and x ||= y each hold a statement inside an
// expression, and the readiness pass reaches it as it reaches a statement of its own (#z2t9we7). The rows that read a
// set slot there agree with Node on both backends, and the lazy caches' first read of an unset one is a test, which
// sees undefined as Node does. The rest use an unset slot as a T, and stop loudly on both backends with the slot's
// words, past "before": or_unset inside the expression itself, and the others after a write there took the slot's
// readiness away, plainly or behind a condition.
func TestNestedStatementReadiness(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, panic string }{
		{"or_set.ts", ""},
		{"coalesce_set.ts", ""},
		{"ternary_set.ts", ""},
		{"and_set.ts", ""},
		{"comma_set.ts", ""},
		{"interface_set.ts", ""},
		{"set_in_comma.ts", ""},
		{"set_twice.ts", ""},
		{"loop_condition.ts", ""},
		{"logical_assignment.ts", ""},
		{"lazy_or.ts", ""},
		{"lazy_coalesce.ts", ""},
		{"lazy_or_equals.ts", ""},
		{"checked_view.ts", ""},
		{"or_unset.ts", "placeholder 'parent' is unset at argument via n.parent"},
		{"reset_in_comma.ts", "placeholder 'parent' is unset at property read via n.parent"},
		{"reset_behind_condition.ts", "placeholder 'parent' is unset at property read via n.parent"},
		{"logical_assignment_unset.ts", "placeholder 'got' is unset at property read via got"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/nested_statement_readiness", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			sanitized, binary := nativelyUncached(test, program)
			builds := []struct {
				name string
				run  run
			}{
				{"sanitized native", sanitized},
				{"release native", releasedUncached(test, program)},
				{"the JavaScript backend", onJavaScriptBackend(test, program)},
			}
			if probe.panic != "" {
				if node.exitCode == 0 || string(node.stdout) != "before\n" {
					test.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
				}
				for _, build := range builds {
					if build.run.exitCode != 70 ||
						string(build.run.stdout) != "before\n" ||
						string(build.run.stderr) != "adamic: panic: "+probe.panic+"\n" {
						test.Fatalf(
							"checked use on %s: exit %d, stdout %q, stderr %q",
							build.name,
							build.run.exitCode,
							build.run.stdout,
							build.run.stderr,
						)
					}
				}
				return
			}
			for _, build := range builds {
				if difference := disagreement(node, build.run); difference != "" {
					test.Fatalf(
						"%s on %s: exit %d, stdout %q, stderr %q",
						difference,
						build.name,
						build.run.exitCode,
						build.run.stdout,
						build.run.stderr,
					)
				}
			}
			if report := leaksUncached(test, program, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
}
