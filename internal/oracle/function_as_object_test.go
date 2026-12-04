package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

// A function value seen as an object type it satisfies by its members, Named's readonly name: string, stops where
// it's related (#ppkjh2p, Adamic's ruling): NotYet in .ts and Refused in .a, at the site the invariant-mutable walk
// judges. On main it lowered, and the JavaScript backend read the closure's name as undefined where Node prints
// named (e06), or panicked on a union member the checker narrowed away (e05, e08), while native handed clang a
// closure in an object slot. Language's probes e05 to e08 (#6gjpbmz), the argument road beside them, and the
// controls: an honest object through the same views agrees (e07), and a function seen as a function type or as an
// interface with a call signature still lowers and agrees. lib's Function is no slot this stop judges, but every
// other library type is: Readonly of a program shape, and Object (Compiler's probe, where Readonly read name as
// undefined on the JavaScript backend at b27afecc, J-0ae74sb). A Partial of one takes no function at all: tsc's
// weak-type check (TS2559) doesn't count the members a function has from Function, even one named in the shape.
func TestFunctionSeenAsObjectStops(test *testing.T) {
	test.Parallel()
	const stop = "a function value of type () => void seen as Named, an object type without a call signature, whose properties would be read off the function"
	for _, probe := range []struct {
		name, stdout, refusal string
		notThisStop           bool
	}{
		{name: "e05.ts", stdout: "named\n", refusal: ":12:31: stage 0 can't lower " + stop + " yet"},
		{name: "e06.ts", stdout: "named\n", refusal: ":7:31: stage 0 can't lower " + stop + " yet"},
		{name: "e08.ts", stdout: "named\n", refusal: ":11:19: stage 0 can't lower " + stop + " yet"},
		{name: "argument.ts", stdout: "named\n", refusal: ":8:3: stage 0 can't lower " + stop + " yet"},
		{
			name:    "readonly.ts",
			stdout:  "named\n",
			refusal: ":6:28: stage 0 can't lower a function value of type () => void seen as Readonly<Shape>, an object type without a call signature, whose properties would be read off the function yet",
		},
		{
			name:    "object.ts",
			stdout:  "true\n",
			refusal: ":2:19: stage 0 can't lower a function value of type () => void seen as Object, an object type without a call signature, whose properties would be read off the function yet",
		},
		{name: "e06.a", refusal: ":7:31: Adamic 0.1 refuses " +
			stop +
			"; give the type the function's call signature, or hand an object holding the members it names (adamic/invariant-mutable)"},
		{name: "e07.ts", stdout: "object\nundefined\nliteral named\n"},
		{name: "control_arrow.ts", stdout: "called\n"},
		{name: "control_callable.ts", stdout: "called\n"},
		{name: "control_function.ts", stdout: "function\n", notThisStop: true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/function_as_object", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := run{stdout: []byte(probe.stdout)}
			if probe.stdout != "" {
				if difference := disagreement(node, onNode(test, path)); difference != "" {
					test.Fatal("source Node: " + difference)
				}
			}
			program, loweredError := lowered(test, path)
			if probe.refusal != "" {
				if loweredError == nil || strings.TrimPrefix(loweredError.Error(), path) != probe.refusal {
					test.Fatalf("want %q, got %v", probe.refusal, loweredError)
				}
				return
			}
			if probe.notThisStop && loweredError != nil {
				// lib's Function may stop on a road of its own; it's never this one.
				if strings.Contains(loweredError.Error(), "an object type without a call signature") {
					test.Fatalf("Function is a library's type, never this stop's: %v", loweredError)
				}
				test.Log(loweredError)
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			sanitized, binary := nativelyUncached(test, program)
			for backend, got := range map[string]run{
				"sanitized native": sanitized,
				"JavaScript":       onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					test.Errorf("%s: %s", backend, difference)
				}
			}
			if report := leaksUncached(test, program, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
}
