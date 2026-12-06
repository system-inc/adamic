package oracle

import (
	"path/filepath"
	"testing"
)

// bindAbsentThrow is what Node throws for value.weigh.bind(value) where value holds no weigh, measured on
// Node 24.19 (#8vptg16, J-0rft329): it reads bind off undefined.
const bindAbsentThrow = "TypeError: Cannot read properties of undefined (reading 'bind')"

// A spread copies own data only, so { ...new Scale() } seen as a type declaring weigh has no weigh, and
// value.weigh.bind(value) finds nothing. Natively the bound closure once kept a null code pointer and its
// call was an ASan `SEGV` (#1k4z29h), then the bind stopped uncatchably with "method weigh is absent", where
// Node throws a TypeError a catch takes. Now both backends throw Node's TypeError, in Node's words, where
// the bind is made and before any fixed argument runs (fixed_argument and fixed_argument_message: Node
// prints no note), for both forms of weigh, a method signature and a function-typed field. Caught, the
// program goes on as Node's does; out of a function, the throw leaves it (through_function), and a finally
// runs on the way out (through_finally); uncaught, it ends as Node's runner ends it, exit 70 and the
// TypeError's text. An optional bind is undefined, and a bind of a method or a field the receiver holds
// agrees with Node on every backend. Every row is held natively sanitized and released and on the
// JavaScript backend, and each that exits 0 leaks nothing. The call roads to a method a spread's copy lacks
// (value.weigh(), a parameter's, a local's, a destructured one) stop at compile time on main, on both
// backends, at #r8mazrh's read of a spread's copy or as a method read as a value (J-0rft329), so none
// reaches run time. Mutants: bind_absent.mutants.md.
func TestBindOfAbsentMethodAgreesWithNode(test *testing.T) {
	test.Parallel()
	const caught = "before\n" + bindAbsentThrow + "\nafter\n"
	const uncaught = "adamic: panic: " + bindAbsentThrow + "\n"
	for _, probe := range []struct {
		name, stdout, stderr string
	}{
		{"spread_method.ts", "threw\n", ""},
		{"spread_field.ts", "threw\n", ""},
		{"fixed_argument.ts", "threw\n", ""},
		{"caught_message.ts", caught, ""},
		{"caught_message_field.ts", caught, ""},
		{"fixed_argument_message.ts", caught, ""},
		{"through_function.ts", caught + "bound\n3\n", ""},
		{"through_finally.ts", "before\nfinally\n" + bindAbsentThrow + "\nafter\n", ""},
		{"uncaught.ts", "before\n", uncaught},
		{"uncaught_field.ts", "before\n", uncaught},
		{"optional.ts", "true\n", ""},
		{"optional_field.ts", "true\n", ""},
		{"present_method.ts", "20\n", ""},
		{"present_field.ts", "5\n", ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/bind_absent", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			want := run{stdout: []byte(probe.stdout), stderr: []byte(probe.stderr)}
			if probe.stderr != "" {
				want.exitCode = 70
			}
			node := onNode(test, path)
			if difference := disagreement(want, node); difference != "" {
				test.Fatalf(
					"Node: %s: exit %d, stdout %q, stderr %q",
					difference,
					node.exitCode,
					node.stdout,
					node.stderr,
				)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			sanitized, binary := nativelyUncached(test, program)
			for name, got := range map[string]run{
				"the JavaScript backend": onJavaScriptBackend(test, program),
				"sanitized native":       sanitized,
				"release native":         releasedUncached(test, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					test.Errorf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if node.exitCode == 0 {
				if report := leaksUncached(test, program, binary); report != "" {
					test.Fatal(report)
				}
			}
		})
	}
}
