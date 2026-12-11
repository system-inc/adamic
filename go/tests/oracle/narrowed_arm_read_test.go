package oracle

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
)

// A property narrowed to arm A of A | B, the narrowing kept by the checker across a call that put a B there,
// is read as A's (#8nj5pn4). In these programs a is A's alone and at one slot in every layout that holds it. On
// main before Emit's guard the uniform road (fields.go) took slot k with no shape check: it printed 1 for
// string_tags and enum_tags, B's string read as a number, where Node and the JavaScript backend print NaN, and it
// read out_of_bounds's a past the end of B's allocation, a heap-buffer-overflow under ASan, since a is A's seventh
// field and B has two. Emit's guard (uniformFieldGuard, emit_objects.go) made native stop there loudly while the
// JavaScript backend, which reads by name, printed Node's NaN. A narrowing kept across a call that may rewrite the
// property is now a claim the walk can't prove whatever the field's representation (Adamic's ruling on #p1p7k3g).
// Each arm here has a literal tag no other arm holds, so lowering tests m.n's tag where it's read, as a tag cast
// tests its operand (narrowingTagCheck, Adamic's ruling on #ga8cxre), and the read of a follows that test, never the
// uniform road alone. Each lie stops loudly at the test, "narrowing failed: m.n is no longer kind 'a'", sanitized
// native, release native and the JavaScript backend alike, exit 70. Each honest twin writes an A, passes the test
// and agrees with Node on every backend, its leaks checked. Each lie's .a twin is refused at compile time, since .a
// reads no narrowing it can't prove. The check not made (narrowed_arm_property.mutants.md's mutant 6) turns every
// row red here, the tag no longer tested.
func TestNarrowedArmReadStopsOrAgrees(test *testing.T) {
	test.Parallel()
	checked := regexp.MustCompile(`narrowing failed: m\.n is no longer kind `)
	for _, probe := range []struct {
		name, node, stop string
	}{
		{"out_of_bounds.ts", "NaN\n", "adamic: panic: narrowing failed: m.n is no longer kind 'a'\n"},
		{"out_of_bounds_honest.ts", "61\nb\n", ""},
		{"string_tags.ts", "NaN\n", "adamic: panic: narrowing failed: m.n is no longer kind 'a'\n"},
		{"string_tags_handed_on.ts", "NaN\n", "adamic: panic: narrowing failed: m.n is no longer kind 'a'\n"},
		{"string_tags_honest.ts", "6\n", ""},
		{"enum_tags.ts", "NaN\n", "adamic: panic: narrowing failed: m.n is no longer kind K.A\n"},
		{"enum_tags_honest.ts", "6\n", ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/narrowed_arm_read", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			if difference := disagreement(run{stdout: []byte(probe.node)}, node); difference != "" {
				test.Fatal("Node: " + difference)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			// m.n's tag is tested before a is read, so a row that stops proves the test, not the uniform road's guard
			// beneath it.
			if !checked.MatchString(native.C(program)) {
				test.Fatal("m.n's tag isn't tested before a is read")
			}
			want := node
			if probe.stop != "" {
				want = run{stderr: []byte(probe.stop), exitCode: 70}
			}
			sanitized, binary := nativelyUncached(test, program)
			var failures []string
			for index, got := range []run{
				sanitized,
				releasedUncached(test, program),
				onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(want, got); difference != "" {
					failures = append(failures, fmt.Sprintf(
						"%s on %s: exit %d, stdout %q, stderr %.2000q",
						difference,
						[]string{"sanitized native", "release native", "the JavaScript backend"}[index],
						got.exitCode,
						got.stdout,
						got.stderr,
					))
				}
			}
			if len(failures) > 0 {
				test.Fatal(strings.Join(failures, "; "))
			}
			if probe.stop == "" {
				if report := leaksUncached(test, program, binary); report != "" {
					test.Fatal(report)
				}
			}
		})
	}
}

// Each lie's .a twin, the same program in a file Adamic owns, is refused at compile time at the read of n (Adamic's
// ruling on #p1p7k3g), since .a reads no narrowing it can't prove through a checked view.
func TestNarrowedArmReadInAisRefused(test *testing.T) {
	test.Parallel()
	const refused = ": Adamic 0.1 refuses a read of property n narrowed to A where a call may have rewritten it: the narrowing is kept across the call, which nothing proves leaves it holding; test the property again after the call, or read it into a const before the call and narrow that"
	for _, probe := range []struct{ name, where string }{
		{"out_of_bounds.a", "out_of_bounds.a:21:23"},
		{"string_tags.a", "string_tags.a:15:23"},
		{"string_tags_handed_on.a", "string_tags_handed_on.a:18:20"},
		{"enum_tags.a", "enum_tags.a:19:23"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/narrowed_arm_read", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil || !strings.HasSuffix(loweredError.Error(), "/"+probe.where+refused) {
				test.Fatalf("want a refusal ending %q, got %v", "/"+probe.where+refused, loweredError)
			}
		})
	}
}
