package lower

import "testing"

// Probe, never merged: what the checker makes of `A & B` where kind is 1 in one and 2 in the other, and how the cast
// to it lowers, so the head's note on the case is a measurement.
func TestNeverIntersectionProbe(t *testing.T) {
	source := "interface A { readonly kind: 1; readonly a: string } interface B { readonly kind: 2 } function f(x: A): A & B { return x as A & B; } const a: A = { kind: 1, a: 's' }; console.log(String(f(a)));"
	lowered, err := lowerSourceAs(t, source, ".ts")
	t.Logf("lowered %v, err %v", lowered != nil && err == nil, err)
}
