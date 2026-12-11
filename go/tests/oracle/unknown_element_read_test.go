package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestUnknownElementRead(test *testing.T) {
	test.Parallel()
	const mixed = "string text\nnumber 7\nboolean true\nobject null\nundefined undefined\nobject [object Object]\n"
	for _, fixture := range []struct {
		name   string
		stdout string
	}{
		{"mixed", strings.Repeat(mixed, 5)},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path := unknownElementReadPath(test, fixture.name)
			node := onNode(test, path)
			if node.exitCode != 0 || string(node.stdout) != fixture.stdout || len(node.stderr) != 0 {
				test.Fatalf(
					"Node: exit=%d stdout=%q stderr=%q, want stdout %q",
					node.exitCode,
					node.stdout,
					node.stderr,
					fixture.stdout,
				)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			native, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" || !comparable {
				test.Errorf("sanitized native leak check: %s", leaked)
			}
			if diff := disagreement(node, native); diff != "" {
				test.Errorf(
					"sanitized native: %s; exit=%d stdout=%q stderr=%q",
					diff,
					native.exitCode,
					native.stdout,
					native.stderr,
				)
			}
			js := onJavaScriptBackend(test, program)
			if diff := disagreement(node, js); diff != "" {
				test.Errorf("JavaScript: %s; exit=%d stdout=%q stderr=%q", diff, js.exitCode, js.stdout, js.stderr)
			}
		})
	}
}

func TestUnknownElementReadKeptStops(test *testing.T) {
	test.Parallel()
	const nullStop = "sharing nullable object storage with different null/undefined tags; copy values into tagged storage"
	const tupleStop = "a tuple in an element read out of readonly unknown[] (array presence metadata)"
	for _, fixture := range []struct {
		name   string
		stdout string
		where  string
		stop   string
	}{
		{"nullable", "object\n", ":8:6", nullStop},
		{
			"nested-array",
			strings.Repeat(
				"string text\nnumber 7\nboolean true\nobject null\nundefined undefined\nobject [object Object]\nobject left,right\n",
				5,
			),
			":25:5",
			"the elements or entries of (string | number | boolean | object | null | undefined)[], of type string | number | boolean | object | null | undefined, initialized with a value of type string[] that can reach back to the (string | number | boolean | object | null | undefined)[] holding it through what a value held as unknown or object can be: a cycle the cycle finder can't follow through unknown or object (#yeep0sx links these slots)",
		},
		{"nullable-field", "object\n", ":8:68", nullStop},
		{
			"write",
			"2\n",
			":1:",
			"an array of unknown with erased element storage (retain its declared element type before reading elements)",
		},
		// An identity map over a readonly unknown[] builds a fresh unknown[], which is construction, so it keeps
		// the erased-storage stop at the receiver: no boxed Union is read back (Lower's question on #v6st7tf).
		{
			"map-identity",
			strings.Repeat(
				"string text\nnumber 7\nboolean true\nobject null\nundefined undefined\nobject [object Object]\n",
				2,
			),
			":5:12",
			"an array of unknown with erased element storage (retain its declared element type before reading elements)",
		},
		{"writable-alias", "string written\n", ":2:", "which can write string | number where number is read"},
		// A scalar array keeps main's stop at the handoff: JSON.stringify and every reader but the decode take
		// the array by the view's reference layout, and native faulted on the JSON (Language's must 1).
		{"numbers", "number 7\nnumber -2.5\n", ":8:6", "a number[] where readonly unknown[] goes"},
		{"booleans", "boolean true\nboolean false\n", ":8:6", "a boolean[] where readonly unknown[] goes"},
		{"json-scalar", "[3,1,2]\n[true,false]\n", ":6:6", "a number[] where readonly unknown[] goes"},
		// A tuple in an element's reach stops at the handoff (unknownElementView): read out as unknown, natively a
		// tuple can't answer Array.isArray, length or JSON.stringify as Node does (Language's must 2).
		{"tuple-brand", "object\ntrue\n2\n", ":9:6", tupleStop},
		{"tuple-field", "{\"pair\":[1,\"a\"]}\n", ":8:6", tupleStop},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path := unknownElementReadPath(test, fixture.name)
			node := onNode(test, path)
			if node.exitCode != 0 || string(node.stdout) != fixture.stdout || len(node.stderr) != 0 {
				test.Fatalf(
					"Node: exit=%d stdout=%q stderr=%q, want stdout %q",
					node.exitCode,
					node.stdout,
					node.stderr,
					fixture.stdout,
				)
			}
			_, loweredError := lowered(test, path)
			if fixture.name == "writable-alias" {
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) ||
					!strings.Contains(refused.Error(), "adamic/invariant-mutable") ||
					!strings.Contains(refused.What, fixture.stop) ||
					!strings.Contains(refused.Where, fixture.name+".ts"+fixture.where) {
					test.Fatalf("want invariant-mutable refusal containing %q, got %v", fixture.stop, loweredError)
				}
				return
			}
			var pending *lower.NotYet
			if !errors.As(loweredError, &pending) ||
				!strings.Contains(pending.What, fixture.stop) ||
				!strings.Contains(pending.Where, fixture.name+".ts"+fixture.where) {
				test.Fatalf("want NotYet %q at %s, got %v", fixture.stop, fixture.where, loweredError)
			}
		})
	}
}

func unknownElementReadPath(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join("testdata", "unknown_element_read", name+".ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}
