package oracle

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A narrowing view (the narrowed-arm floor, the swing, a predicate) guards a stale arm: a real member of the
// declared union read through the wrong member's layout. The field's own checked read proves the field is there and
// is an array, so the stale array is misread only where another member of the union holds that field differently
// (Adamic's ruling on #ga8cxre). So a readonly array contract reached only through a narrowing view's field that
// every other member declares alike no longer turns on checkViewArrays' program-wide demand
// (demandingArrayContracts), and graphql's shape, whose narrowing views reach Unknown through a parameter, lowers
// and agrees with Node on sanitized native and the JavaScript backend. On main and below this head it stops at the
// local's slice.
//
// Every other row still demands. Two arms that declare nodes with different elements read the stale arm's element
// through its check and stop loudly. Adamic's pair, readonly number[] beside number[], is demanded both ways: the
// writable arm's push and the readonly arm's slice stop at compile time. A cast to the same arm shares its contracts
// and still demands them, a field typed by a type parameter is never agreed, and a record slot's origin, which no
// view source names, still demands the readonly string[] contract it shares with an agreeing narrowing.
func TestNarrowingArrayDemandStopsOrAgrees(t *testing.T) {
	t.Parallel()
	const slice = "a checked view's array read through slice (not checked yet)"
	for _, row := range []struct {
		// stopped is what a stopping row prints before its stop, and stop the stop itself.
		name, node, stopped, stop, refused string
	}{
		{"graphql_shape.ts", "3\nhi\n", "", "", ""},
		{"two_element_types.ts", "before\na1\n", "before\n", "adamic: panic: element read failed: field.value.nodes[0] is not a number; expected number, found string\n", ""},
		{"writable_beside_readonly.ts", "3\n3\n", "", "", "a checked view of mutable array field nodes"},
		{"readonly_beside_writable.ts", "1,2\nnone\n", "", "", slice},
		{"cast_view.ts", "3\n2,3\n", "", "", slice},
		{"type_parameter.ts", "3\n", "", "", slice},
		{"record_slot.ts", "2\nbefore\nafter\n", "2\nbefore\n", "adamic: panic: element read failed: opts.lib[1] is not a string; expected string, found number\n", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/narrowing_array_demand", row.name))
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
