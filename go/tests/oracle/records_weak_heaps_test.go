package oracle

import (
	"errors"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestWeakReadHeapsAgreeWithNode(test *testing.T) {
	test.Parallel()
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
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := weakReadPath(test, "heaps_"+probe.name+".ts")
			node := onNode(test, path)
			want := run{stdout: []byte(probe.stdout)}
			if difference := disagreement(want, node); difference != "" {
				test.Fatalf("Node (%s): want %s; got %s", difference, weakReadShown(want), weakReadShown(node))
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			helpers := 0
			for _, function := range program.Functions {
				if function.Name == "weak_field_read" {
					helpers++
				}
			}
			if helpers != probe.helpers {
				test.Fatalf("found %d weak_field_read helpers, want %d", helpers, probe.helpers)
			}
			for _, backend := range []struct {
				name string
				run  func() run
			}{
				// Sanitized, with the leak check below: the Error branch reads name and message off an Error with no
				// class, and the class branch reads a slot by its class, so only a sanitized run shows those reads
				// stay in bounds (Emit's ask on #gshbgts).
				{"native", func() run { got, _ := natively(test, program); return got }},
				{"javascript", func() run { return onJavaScriptBackend(test, program) }},
			} {
				if got := backend.run(); disagreement(node, got) != "" {
					test.Errorf("%s: Node %s; got %s", backend.name, weakReadShown(node), weakReadShown(got))
				} else {
					test.Logf("%s agrees with Node (%s)", backend.name, weakReadShown(got))
				}
			}
			if _, binary := natively(test, program); leaks(test, program, binary) != "" {
				test.Errorf("leaks: %s", leaks(test, program, binary))
			}
		})
	}
}

func TestWeakReadHeapStaysNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, at, reason, nodeStdout string }{
		{"method", ":19:17", "a weak field read of prototype method f as a value", ""},
		{
			"null_loss",
			":17:17",
			"a weak field read of f with no value-preserving conversion from value to union of differently held members",
			"",
		},
		{
			"proto",
			":12:24",
			"a union or optional field read in a program with record storage",
			"total\nextra\n[object Object]\n",
		},
		{
			"error_spread",
			":2:16",
			"object spread of Error storage with non-enumerable properties; copy the desired fields explicitly",
			"0\n",
		},
		{"stack", ":9:17", "a weak field read of stack on an Error", ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := weakReadPath(test, "heaps_"+probe.name+".ts")
			if probe.nodeStdout != "" {
				node := onNode(test, path)
				if difference := disagreement(run{stdout: []byte(probe.nodeStdout)}, node); difference != "" {
					test.Fatalf("Node (%s): %s", difference, weakReadShown(node))
				}
			}
			_, loweredError := lowered(test, path)
			var stop *lower.NotYet
			if !errors.As(loweredError, &stop) || stop.Where != path+probe.at || stop.What != probe.reason {
				test.Fatalf("want NotYet %q at %s, got %v", probe.reason, probe.at, loweredError)
			}
			test.Log(stop)
		})
	}
}
