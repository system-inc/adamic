package oracle

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A narrowing view (the narrowed-arm floor, the swing) guards a stale arm: a real member of the declared union read
// through the wrong member's layout. Where the members it narrows to hold a literal tag no other member holds, each
// read the view was made for tests its value for that tag as it lowers, as a tag cast does, and stops on a mismatch
// with exit 70 before any field is read (narrowingTagCheck, Adamic's ruling on #ga8cxre). An upcast drops a property
// from the type and never from the object, so a value held as another member may carry the narrowed field at any
// type (Language's p3): a plain object, a subclass's instance and a wider enum-tagged build all stop at the tag. A
// value that passes the tag is the narrowed member, so a tag-checked view demands no element contract
// (demandingArrayContracts), and graphql's shape lowers and agrees with Node on sanitized native and the JavaScript
// backend, where on main it stops at the local's slice. A cast to the same arm still demands the contracts it
// shares, and so does a record slot's origin.
func TestNarrowingTagCheckStopsOrAgrees(t *testing.T) {
	t.Parallel()
	const slice = "a checked view's array read through slice (not checked yet)"
	for _, row := range []struct {
		// stopped is what a stopping row prints before its stop, stop the stop itself, and refused the words of a
		// compile-time stop.
		name, node, stopped, stop, refused string
	}{
		{"graphql_shape.ts", "3\nhi\n", "", "", ""},
		{"type_parameter.ts", "3\n", "", "", ""},
		{"readonly_beside_writable.ts", "1,2\nnone\n", "", "", ""},
		{"upcast_mutable.ts", "x1\n", "", "", "a checked view of mutable array field nodes"},
		{"upcast_readonly.ts", "before\nx1\n", "before\n", "adamic: panic: narrowing failed: this d's kind is not \"A\"\n", ""},
		{"upcast_subclass.ts", "before\nx1\n", "before\n", "adamic: panic: narrowing failed: this d's kind is not \"A\"\n", ""},
		{"wide_build_site.ts", "before\nx1\n", "before\n", "adamic: panic: narrowing failed: this d's kind is not Kind.A\n", ""},
		{"two_element_types.ts", "before\na1\n", "before\n", "adamic: panic: narrowing failed: this field.value's kind is not \"numbers\"\n", ""},
		{"writable_beside_readonly.ts", "3\n3\n", "", "", "a checked view of mutable array field nodes"},
		{"cast_view.ts", "3\n2,3\n", "", "", slice},
		{"record_slot.ts", "2\nbefore\nafter\n", "2\nbefore\n", "adamic: panic: element read failed: opts.lib[1] is not a string; expected string, found number\n", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/narrowing_tag_check", row.name))
			if err != nil {
				t.Fatal(err)
			}
			node := onNode(t, path)
			if difference := disagreement(run{stdout: []byte(row.node)}, node); difference != "" {
				t.Fatalf("Node: %s: exit %d, stdout %q, stderr %q", difference, node.exitCode, node.stdout, node.stderr)
			}
			program, err := lowered(t, path)
			if row.refused != "" {
				if err == nil || !strings.Contains(err.Error(), row.refused) {
					t.Fatalf("want a compile-time stop with %q, got %v", row.refused, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := node
			if row.stop != "" {
				want = run{stdout: []byte(row.stopped), stderr: []byte(row.stop), exitCode: 70}
			}
			sanitized, binary := nativelyUncached(t, program)
			var failures []string
			for index, got := range []run{sanitized, onJavaScriptBackend(t, program)} {
				if difference := disagreement(want, got); difference != "" {
					failures = append(failures, fmt.Sprintf("%s on %s: exit %d, stdout %q, stderr %.2000q", difference, []string{"sanitized native", "the JavaScript backend"}[index], got.exitCode, got.stdout, got.stderr))
				}
			}
			if len(failures) > 0 {
				t.Fatal(strings.Join(failures, "; "))
			}
			if row.stop == "" {
				if report := leaksUncached(t, program, binary); report != "" {
					t.Fatal(report)
				}
			}
		})
	}
}
