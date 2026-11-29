package lower

import (
	"fmt"
	"testing"
)

// Probe, never merged (#4a97jgf): how a cast to `A & B` lowers where kind is 1 in one member and 2 in the other, so
// tsc reduces the intersection to never, and how a plain cast to never lowers beside it. Each form logs whether it
// lowered, its stop, and when it lowered, f's body, to show whether any check guards the cast.
func TestNeverIntersectionProbe(t *testing.T) {
	declarations := "interface A { readonly kind: 1; readonly a: string } interface B { readonly kind: 2 } const a: A = { kind: 1, a: 's' }; "
	for _, form := range []struct{ name, source string }{
		{"intersection, String of the result", declarations + "function f(x: A): A & B { return x as A & B; } console.log(String(f(a)));"},
		{"intersection, typeof the result", declarations + "function f(x: A): A & B { return x as A & B; } console.log(typeof f(a));"},
		{"intersection, result dropped", declarations + "function f(x: A): A & B { return x as A & B; } f(a); console.log('after');"},
		{"intersection, held as unknown", declarations + "function f(x: A): unknown { const y: unknown = x as A & B; return y; } console.log(String(f(a) === a));"},
		{"never, result dropped", declarations + "function f(x: A): never { return x as never; } f(a); console.log('after');"},
		{"never, held as unknown", declarations + "function f(x: A): unknown { const y: unknown = x as never; return y; } console.log(String(f(a) === a));"},
	} {
		lowered, err := lowerSourceAs(t, form.source, ".ts")
		body := ""
		if err == nil && lowered != nil {
			for _, function := range lowered.Functions {
				if function.Name == "f" {
					body = fmt.Sprintf("%+v", function.Body)
				}
			}
			if len(body) > 2500 {
				body = body[:2500] + "..."
			}
		}
		t.Logf("PROBE %s: lowered %v, err %v, f's body %s", form.name, err == nil, err, body)
	}
}
