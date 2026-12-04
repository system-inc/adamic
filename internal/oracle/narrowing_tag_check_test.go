package oracle

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A narrowing the walk can't prove (the narrowed-arm floor) may hold a stale arm: a real member of the declared union
// read through the wrong member's layout. Where the members it narrows to hold a literal tag no other member holds,
// each read tests its value for that tag as it lowers, as a tag cast does, and stops on a mismatch with exit 70
// before any field is read, in place of a checked view (narrowingTagCheck, Adamic's ruling on #ga8cxre). An upcast
// drops a property from the type and never from the object, so a value held as another member may carry the
// narrowed field at any type (Language's p3): a plain object, a subclass's instance and a wider enum-tagged build all
// stop at the tag, and so do two arms whose arrays differ, readonly or element. A value that passes the tag is the
// member it names, so no view or contract is made for it, and graphql's shape lowers and agrees with Node on
// sanitized native and the JavaScript backend, where on main it stops at the local's slice. With no view, no read is
// judged by a field name the view would check, so a class's own kind beside it lowers too, as the port's Token's
// does. A cast to the same arm still makes its own view, so its array stays demanded, and a record slot's origin
// still demands what it reaches.
func TestNarrowingTagCheckStopsOrAgrees(t *testing.T) {
	t.Parallel()
	const slice = "a checked view's array read through slice (not checked yet)"
	for _, row := range []struct {
		// stopped is what a stopping row prints before its stop, stop the stop itself, and refused the words of a
		// compile-time stop.
		name, node, stopped, stop, refused string
	}{
		{"graphql_shape.ts", "3\nhi\n", "", "", ""},
		{"class_kind.ts", "3\nName \"x\"\n", "", "", ""},
		{"type_parameter.ts", "3\n", "", "", ""},
		{"readonly_beside_writable.ts", "1,2\nnone\n", "", "", ""},
		{"upcast_mutable.ts", "x1\n", "", "adamic: panic: narrowing failed: d is no longer kind 'A'\n", ""},
		{"upcast_readonly.ts", "before\nx1\n", "before\n", "adamic: panic: narrowing failed: d is no longer kind 'A'\n", ""},
		{"upcast_subclass.ts", "before\nx1\n", "before\n", "adamic: panic: narrowing failed: d is no longer kind 'A'\n", ""},
		{"wide_build_site.ts", "before\nx1\n", "before\n", "adamic: panic: narrowing failed: d is no longer kind Kind.A\n", ""},
		{"two_element_types.ts", "before\na1\n", "before\n", "adamic: panic: narrowing failed: field.value is no longer kind 'numbers'\n", ""},
		{"writable_beside_readonly.ts", "3\n3\n", "", "adamic: panic: narrowing failed: field.value is no longer kind 'open'\n", ""},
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
