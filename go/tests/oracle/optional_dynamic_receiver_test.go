package oracle

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A ?. read that lowers to a read by run-time key, a record that may be null or undefined (Seats' program) or a
// field declared unknown, tests its receiver for null and undefined before the key read, as Node does
// (lower's optionalDynamicProperty, #0q0cv0m). On main the key read took the nullish receiver and stopped: natively
// in union.c's dynamic_property, and on the JavaScript backend with a TypeError. Each program here agrees with
// Node natively, sanitized with its leak check, and on the JavaScript backend, and Node's output is pinned so a
// program can't pass by printing nothing. present_control.ts is the same record read with no ?., which agreed on
// main. The mutants are in testdata/optional_dynamic_receiver/mutants.md.
func TestOptionalDynamicReceiverAgreesWithNode(test *testing.T) {
	test.Parallel()
	for name, printed := range map[string]string{
		"null_receiver.ts":         "missing\nset\nmissing\n",
		"null_only.ts":             "missing\nset\n",
		"unknown_field.ts":         "missing\nset\n",
		"unknown_field_nullish.ts": "missing\nset\nmissing\n",
		"present_control.ts":       "set\nmissing\n",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := optionalDynamicReceiverPath(test, name)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("must lower: %v", loweredError)
			}
			node := onNode(test, path)
			if node.exitCode != 0 || string(node.stdout) != printed {
				test.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
			}
			native, sanitized := natively(test, program)
			for backend, got := range map[string]run{
				"native":     native,
				"JavaScript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					test.Errorf(
						"%s: %s: Node %q; %s exit %d stdout %q stderr %q",
						backend,
						difference,
						node.stdout,
						backend,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if leaked := leaks(test, program, sanitized); leaked != "" {
				test.Errorf("leaks: %s", leaked)
			}
		})
	}
}

// A chain that goes on past the ?. read, value?.label.length, is optional_chain.go's, never this head's helper: its
// guard holds a union receiver only where nullableObjectUnion takes it, and a record that may be null or undefined
// isn't one, so the chain stops at compile time in the words it stopped with on main, while Node runs it.
func TestOptionalDynamicReceiverChainStops(test *testing.T) {
	test.Parallel()
	path := optionalDynamicReceiverPath(test, "chain.ts")
	if node := onNode(test, path); node.exitCode != 0 || string(node.stdout) != "undefined\n3\nundefined\n" {
		test.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
	}
	_, loweredError := lowered(test, path)
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) ||
		notYet.What != "an optional chain longer than one step" ||
		notYet.Where != path+":6:24" {
		test.Fatalf("want NotYet %q at :6:24, got %v", "an optional chain longer than one step", loweredError)
	}
}

// optionalDynamicReceiverPath is a fixture of optional_dynamic_receiver, absolute, as a stop's Where names it.
func optionalDynamicReceiverPath(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/optional_dynamic_receiver", name),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}
