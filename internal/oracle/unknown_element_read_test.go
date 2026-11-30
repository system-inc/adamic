package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/lower"
)

func TestUnknownElementRead(t *testing.T) {
	t.Parallel()
	const mixed = "string text\nnumber 7\nboolean true\nobject null\nundefined undefined\nobject [object Object]\n"
	for _, fixture := range []struct {
		name   string
		stdout string
	}{
		{"mixed", strings.Repeat(mixed, 5)},
		{"numbers", "number 7\nnumber -2.5\n"},
		{"booleans", "boolean true\nboolean false\n"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			path := unknownElementReadPath(t, fixture.name)
			node := onNode(t, path)
			if node.exitCode != 0 || string(node.stdout) != fixture.stdout || len(node.stderr) != 0 {
				t.Fatalf("Node: exit=%d stdout=%q stderr=%q, want stdout %q", node.exitCode, node.stdout, node.stderr, fixture.stdout)
			}
			program, err := lowered(t, path)
			if err != nil {
				t.Fatal(err)
			}
			native, leaked, comparable := nativelyCheckingLeaks(t, program, true)
			if leaked != "" || !comparable {
				t.Errorf("sanitized native leak check: %s", leaked)
			}
			if diff := disagreement(node, native); diff != "" {
				t.Errorf("sanitized native: %s; exit=%d stdout=%q stderr=%q", diff, native.exitCode, native.stdout, native.stderr)
			}
			js := onJavaScriptBackend(t, program)
			if diff := disagreement(node, js); diff != "" {
				t.Errorf("JavaScript: %s; exit=%d stdout=%q stderr=%q", diff, js.exitCode, js.stdout, js.stderr)
			}
		})
	}
}

func TestUnknownElementReadKeptStops(t *testing.T) {
	t.Parallel()
	const nullStop = "sharing nullable object storage with different null/undefined tags; copy values into tagged storage"
	for _, fixture := range []struct {
		name   string
		stdout string
		where  string
		stop   string
	}{
		{"nullable", "object\n", ":6:6", nullStop},
		{"nested-array", strings.Repeat("string text\nnumber 7\nboolean true\nobject null\nundefined undefined\nobject [object Object]\nobject left,right\n", 5), ":13:51", "the elements or entries of (string | number | boolean | object | null | undefined)[], of type string | number | boolean | object | null | undefined, initialized with a value of type string[] that can reach back to the (string | number | boolean | object | null | undefined)[] holding it through what a value held as unknown or object can be: a cycle the cycle finder can't follow through unknown or object (#yeep0sx links these slots)"},
		{"nullable-field", "object\n", ":6:68", nullStop},
		{"write", "2\n", ":1:", "an array of unknown with erased element storage (retain its declared element type before reading elements)"},
		{"writable-alias", "string written\n", ":2:", "which can write string | number where number is read"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			path := unknownElementReadPath(t, fixture.name)
			node := onNode(t, path)
			if node.exitCode != 0 || string(node.stdout) != fixture.stdout || len(node.stderr) != 0 {
				t.Fatalf("Node: exit=%d stdout=%q stderr=%q, want stdout %q", node.exitCode, node.stdout, node.stderr, fixture.stdout)
			}
			_, err := lowered(t, path)
			if fixture.name == "writable-alias" {
				var refused *lower.Refused
				if !errors.As(err, &refused) || !strings.Contains(refused.Error(), "adamic/invariant-mutable") || !strings.Contains(refused.What, fixture.stop) || !strings.Contains(refused.Where, fixture.name+".ts"+fixture.where) {
					t.Fatalf("want invariant-mutable refusal containing %q, got %v", fixture.stop, err)
				}
				return
			}
			var pending *lower.NotYet
			if !errors.As(err, &pending) || pending.What != fixture.stop || !strings.Contains(pending.Where, fixture.name+".ts"+fixture.where) {
				t.Fatalf("want NotYet %q at %s, got %v", fixture.stop, fixture.where, err)
			}
		})
	}
}

func TestUnknownElementReadTupleStop(t *testing.T) {
	t.Parallel()
	path := unknownElementReadPath(t, "tuple-brand")
	node := onNode(t, path)
	if node.exitCode != 0 || string(node.stdout) != "object\ntrue\n2\n" || len(node.stderr) != 0 {
		t.Fatalf("Node: exit=%d stdout=%q stderr=%q", node.exitCode, node.stdout, node.stderr)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	native, _ := natively(t, program)
	js := onJavaScriptBackend(t, program)
	want := run{exitCode: 70, stdout: []byte("object\n"), stderr: []byte("adamic: panic: " + ir.UnknownElementRepresentationStop + "\n")}
	for name, got := range map[string]run{"sanitized native": native, "JavaScript": js} {
		if diff := disagreement(want, got); diff != "" {
			t.Errorf("%s: %s; exit=%d stdout=%q stderr=%q", name, diff, got.exitCode, got.stdout, got.stderr)
		}
	}
}

func unknownElementReadPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "unknown_element_read", name+".ts"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}
