package oracle

import (
	"errors"
	"testing"

	"github.com/system-inc/adamic/internal/lower"
)

func TestWeakReadHeapsAgreeWithNode(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name, stdout string
		helpers      int
	}{
		{"inherited", "exports\nextra\ntruthy\n1\nfalsy\n", 1},
		{"setter", "total\nf\nextra\nundefined\n7\n", 1},
		{"absent", "total\nf\nextra\nundefined\n7\n", 1},
		{"optional", "total\nf\nextra\nundefined\n4\n7\n", 1},
		{"unrelated", "total\nf\nextra\n5\n4\n7\n", 1},
		{"host_error", "name\nextra\ncaught\nrecord\n", 1},
		{"scalars", "exports\nextra\ntruthy\n1\nfalsy\n", 1},
		{"data", "total\nf\nextra\n4\n7\n", 1},
		{"counter", "f\nextra\n1\n2\nrecord\n", 1},
		{"error", "name\nmessage\nextra\nError\n\nwritten\nown\nTypeError\n\nwritten\nown\nrecord\nvalue\n", 2},
		{"throw", "f\nextra\ngetter\nrecord\n", 1},
		{"literal", "total\nf\nextra\n1\n2\n7\n", 1},
		{"literal_spread", "at spread: 1\ntotal\nf\nextra\n41\n7\n1\n", 1},
	} {
		t.Run(probe.name, func(t *testing.T) {
			path := weakReadPath(t, "heaps_"+probe.name+".ts")
			node := onNode(t, path)
			want := run{stdout: []byte(probe.stdout)}
			if difference := disagreement(want, node); difference != "" {
				t.Fatalf("Node (%s): want %s; got %s", difference, weakReadShown(want), weakReadShown(node))
			}
			program, err := lowered(t, path)
			if err != nil {
				t.Fatal(err)
			}
			helpers := 0
			for _, function := range program.Functions {
				if function.Name == "weak_field_read" {
					helpers++
				}
			}
			if helpers != probe.helpers {
				t.Fatalf("found %d weak_field_read helpers, want %d", helpers, probe.helpers)
			}
			for _, backend := range []struct {
				name string
				run  func() run
			}{
				// Sanitized, with the leak check below: the Error branch reads name and message off an Error with no
				// class, and the class branch reads a slot by its class, so only a sanitized run shows those reads
				// stay in bounds (Emit's ask on #gshbgts).
				{"native", func() run { got, _ := natively(t, program); return got }},
				{"javascript", func() run { return onJavaScriptBackend(t, program) }},
			} {
				if got := backend.run(); disagreement(node, got) != "" {
					t.Errorf("%s: Node %s; got %s", backend.name, weakReadShown(node), weakReadShown(got))
				} else {
					t.Logf("%s agrees with Node (%s)", backend.name, weakReadShown(got))
				}
			}
			if _, binary := natively(t, program); leaks(t, program, binary) != "" {
				t.Errorf("leaks: %s", leaks(t, program, binary))
			}
		})
	}
}

func TestWeakReadHeapStaysNotYet(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, at, reason, nodeStdout string }{
		{"method", ":8:17", "a weak field read of prototype method f as a value", ""},
		{"null_loss", ":8:17", "a weak field read of f with no value-preserving conversion from value to union of differently held members", ""},
		{"proto", ":6:53", "a union or optional field read in a program with record storage", "total\nextra\n[object Object]\n"},
		{"error_spread", ":2:16", "object spread of Error storage with non-enumerable properties; copy the desired fields explicitly", "0\n"},
		{"stack", ":3:46", "a weak field read of stack on an Error", ""},
	} {
		t.Run(probe.name, func(t *testing.T) {
			path := weakReadPath(t, "heaps_"+probe.name+".ts")
			if probe.nodeStdout != "" {
				node := onNode(t, path)
				if difference := disagreement(run{stdout: []byte(probe.nodeStdout)}, node); difference != "" {
					t.Fatalf("Node (%s): %s", difference, weakReadShown(node))
				}
			}
			_, err := lowered(t, path)
			var stop *lower.NotYet
			if !errors.As(err, &stop) || stop.Where != path+probe.at || stop.What != probe.reason {
				t.Fatalf("want NotYet %q at %s, got %v", probe.reason, probe.at, err)
			}
			t.Log(stop)
		})
	}
}
