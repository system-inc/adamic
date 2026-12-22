package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// unsetLetBuilds is a program on Node and as Adamic builds it: sanitized native, release native and the JavaScript
// backend, with the sanitized binary for the leak check.
func unsetLetBuilds(test *testing.T, name string) (node run, builds map[string]run, leaks func() string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/unset_let", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	node = onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	sanitized, binary := nativelyUncached(test, program)
	return node, map[string]run{
		"sanitized native":       sanitized,
		"release native":         releasedUncached(test, program),
		"the JavaScript backend": onJavaScriptBackend(test, program),
	}, func() string { return leaksUncached(test, program, binary) }
}

// A let declared with a type and no value holds undefined until it's assigned, and tsc doesn't refuse a closure that
// reads it first (#2fpp499). Every program here is one Node runs to its end: the let is assigned before it's used, or
// it's only tested while it's unset, as tsc's lazy caches do, and the test sees undefined. memoize_undefined returns
// an assigned undefined, which is a value like any other.
//
// Ruling: Adamic.md#nullability.unset-let.
func TestUnsetLetAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"arrow_after.ts",
		"arrow_before.ts",
		"hoisted.ts",
		"hoisted_use.ts",
		"loop.ts",
		"async.ts",
		"lazy_or.ts",
		"lazy_or_equals.ts",
		"lazy_coalesce.ts",
		"lazy_if.ts",
		"equals_undefined.ts",
		"number_equals_undefined.ts",
		"typeof_unknown.ts",
		"typeof_union.ts",
		"optional_chain.ts",
		"null_tests.ts",
		"null_assigned.ts",
		"null_passed.ts",
		"memoize_undefined.ts",
		"memoize_undefined_kept.ts",
		"memoize_null.ts",
		"memoize_string.ts",
		"array_push.ts",
		"dead_zone.ts",
		"module_dead_zone.ts",
		"guards.ts",
		"module_namespace.ts",
		"module_barrel.ts",
		"module_itself.ts",
		"number_forms.ts",
		"number_loop.ts",
		"boolean_forms.ts",
		"string_forms.ts",
		"shorthand.ts",
		"nullable_string.ts",
		"nullable_string_forms.ts",
		"nullable_unset.ts",
		"optional_argument.ts",
		"generic.ts",
		"enum.ts",
		"union_member.ts",
		"closure_called.ts",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			node, builds, leaks := unsetLetBuilds(test, name)
			if node.exitCode != 0 {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
			}
			for build, got := range builds {
				if difference := disagreement(node, got); difference != "" {
					test.Errorf(
						"%s on %s: exit %d, stdout %q, stderr %q",
						difference,
						build,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if report := leaks(); report != "" {
				test.Error(report)
			}
		})
	}
}

// An unset let used as its type stops loudly, naming it, on both backends and before anything it would have printed.
// Reading the zero of its storage instead printed 0 where Node prints undefined, and dereferenced a null pointer
// natively where Node throws.
func TestUnsetLetUseStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, variable, read string }{
		{"use_number.ts", "count", "count"},
		{"use_and.ts", "held", "held"},
		{"use_and_boolean.ts", "held", "held"},
		{"use_string.ts", "text", "text"},
		{"use_string_length.ts", "text", "text"},
		{"use_boolean.ts", "flag", "flag"},
		{"use_object.ts", "held", "held"},
		{"use_array.ts", "items", "items"},
		{"use_closure.ts", "step", "step"},
		{"use_method.ts", "items", "items"},
		{"use_module_namespace.ts", "count", "state.count"},
		{"use_module_namespace_object.ts", "held", "state.held"},
		{"use_module_renamed.ts", "held", "kept"},
		{"use_hoisted.ts", "count", "count"},
		{"use_increment.ts", "count", "count"},
		{"use_loop.ts", "count", "count"},
		{"use_shorthand.ts", "count", "count"},
		{"use_shorthand_object.ts", "held", "held"},
		{"use_nullable.ts", "text", "text"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			node, builds, _ := unsetLetBuilds(test, probe.name)
			if !strings.HasPrefix(string(node.stdout), "before\n") {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
			}
			want := "adamic: panic: read before assignment: variable '" +
				probe.variable +
				"' in " +
				probe.read +
				"\n"
			for build, got := range builds {
				if got.exitCode != 70 || string(got.stdout) != "before\n" || string(got.stderr) != want {
					test.Errorf(
						"%s: exit %d, stdout %q, stderr %q, want %q",
						build,
						got.exitCode,
						got.stdout,
						got.stderr,
						want,
					)
				}
			}
		})
	}
}

// In .a no read may reach a let before it's assigned, so one that isn't proven is refused where it's read.
func TestUnsetLetIsRefusedInAdamic(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, variable, where, fix string }{
		{"arrow.a", "count", "arrow.a:4:32", "`count: T | undefined`"},
		{"module.a", "count", "module.a:4:12", "`count: T | undefined`"},
		{"object.a", "held", "object.a:6:28", "`held: T | undefined`"},
		{"module_namespace.a", "count", "module_namespace.a:4:20", "`count: T | undefined`"},
		// A T that admits undefined can't tell unset from set to undefined, so the fix holds it in an object.
		{"generic.a", "value", "generic.a:10:16", "`let value: { value: T } | undefined`"},
		{"generic_nullable.a", "value", "generic_nullable.a:10:16", "`let value: { value: T | null } | undefined`"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/unset_let_refused", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			var refused *lower.Refused
			if !errors.As(loweredError, &refused) {
				test.Fatalf("want a refusal, got %v", loweredError)
			}
			what := "a read of " + probe.variable + ", a let with no value, where nothing proves it was assigned first"
			if refused.What != what || !strings.HasSuffix(refused.Where, probe.where) {
				test.Fatalf("got %q at %q, want %q at %q", refused.What, refused.Where, what, probe.where)
			}
			if !strings.Contains(refused.Fix, probe.fix) {
				test.Fatalf("the fix %q doesn't say %s", refused.Fix, probe.fix)
			}
		})
	}
}
