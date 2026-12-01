package oracle

// Scratch probe for #1h9rbbr, never for main: a measurement, not a pin. It never fails on a mismatch.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/lower"
)

var probe1h9Programs = map[string]string{
	// The suspected hole: a union source cast to a target whose a member has a narrower x slot.
	"v1": `interface A { kind: "a"; x: number | string }
interface B { kind: "b"; y: number }
interface A2 { kind: "a"; x: number }
function f(s: A | B): number {
    const t = s as A2 | B;
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: A = { kind: "a", x: "s" };
console.log(String(f(a)));
`,
	// v1's honest control: the slot holds a number.
	"v1h": `interface A { kind: "a"; x: number | string }
interface B { kind: "b"; y: number }
interface A2 { kind: "a"; x: number }
function f(s: A | B): number {
    const t = s as A2 | B;
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: A = { kind: "a", x: 2 };
console.log(String(f(a)));
`,
	// v1 with numeric tags, as the pins use.
	"v1n": `interface A { kind: 1; x: number | string }
interface B { kind: 2; y: number }
interface A2 { kind: 1; x: number }
function f(s: A | B): number {
    const t = s as A2 | B;
    if (t.kind === 1) return t.x + 1;
    return 0;
}
const a: A = { kind: 1, x: "s" };
console.log(String(f(a)));
`,
	// The brief's v2: a write through the source after the cast, by a cast to A.
	"v2": `interface A { kind: "a"; x: number | string }
interface B { kind: "b"; y: number }
interface A2 { kind: "a"; x: number }
function f(s: A | B): number {
    const t = s as A2 | B;
    (s as A).x = "w";
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: A = { kind: "a", x: 1 };
console.log(String(f(a)));
`,
	// v2 with the source narrowed instead of cast for the write.
	"v2b": `interface A { kind: "a"; x: number | string }
interface B { kind: "b"; y: number }
interface A2 { kind: "a"; x: number }
function f(s: A | B): number {
    const t = s as A2 | B;
    if (s.kind === "a") s.x = "w";
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: A = { kind: "a", x: 1 };
console.log(String(f(a)));
`,
	// v2 with the write through an alias of the source object.
	"v2c": `interface A { kind: "a"; x: number | string }
interface B { kind: "b"; y: number }
interface A2 { kind: "a"; x: number }
function f(s: A | B, alias: A): number {
    const t = s as A2 | B;
    alias.x = "w";
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: A = { kind: "a", x: 1 };
console.log(String(f(a, a)));
`,
	// The brief's v3: a non-union source cast to one member.
	"v3": `interface A { kind: "a"; x: number | string }
interface A2 { kind: "a"; x: number }
function f(s: A): number {
    const t = s as A2;
    return t.x + 1;
}
const a: A = { kind: "a", x: "s" };
console.log(String(f(a)));
`,
	// A non-union source cast to a kind union, main's kindUnionCast road, with x the only widened slot.
	"v3b": `interface S { readonly kind: "a" | "b"; x: number | string }
interface A2 { readonly kind: "a"; x: number }
interface B2 { readonly kind: "b"; x: number | string }
function f(s: S): number {
    const t = s as A2 | B2;
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: S = { kind: "a", x: "s" };
console.log(String(f(a)));
`,
	// v3b with the target's narrow slot readonly, so widened finds no mutable slot at main either.
	"v3c": `interface S { readonly kind: "a" | "b"; x: number | string }
interface A2 { readonly kind: "a"; readonly x: number }
interface B2 { readonly kind: "b"; x: number | string }
function f(s: S): number {
    const t = s as A2 | B2;
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: S = { kind: "a", x: "s" };
console.log(String(f(a)));
`,
	// A readonly-only difference, the shape the skip is for.
	"v4": `interface RA { readonly kind: "a"; readonly x: number }
interface B { kind: "b"; y: number }
type Mutable<T> = { -readonly [K in keyof T]: T[K] };
function f(s: Mutable<RA> | B): number {
    const t = s as RA | B;
    if (t.kind === "a") return t.x + 1;
    return 0;
}
const a: Mutable<RA> = { kind: "a", x: 2 };
console.log(String(f(a)));
`,
	// A write through the cast, then a read through the source.
	"v5": `interface A { kind: "a"; x: number | string }
interface B { kind: "b"; x: number }
interface A2 { kind: "a"; x: number }
function f(s: A | B): void {
    (s as A2 | B).x = 5;
    console.log(String(s.x));
}
const a: A = { kind: "a", x: "s" };
f(a);
`,
}

func TestProbe1h9UnionSourceWidening(t *testing.T) {
	root, err := filepath.Abs(repository)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(probe1h9Programs))
	for name := range probe1h9Programs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "main.ts")
			if err := os.WriteFile(path, []byte(probe1h9Programs[name]), 0o644); err != nil {
				t.Fatal(err)
			}
			node := probe1h9Run(onNode(t, path))
			program, err := lowered(t, path)
			if err != nil {
				words := err.Error()
				var notYet *lower.NotYet
				var refused *lower.Refused
				switch {
				case errors.As(err, &notYet):
					words = "NotYet " + notYet.Error()
				case errors.As(err, &refused):
					words = "Refused " + refused.Error()
				}
				words = strings.ReplaceAll(words, filepath.Dir(path)+string(filepath.Separator), "")
				words = strings.ReplaceAll(words, root+string(filepath.Separator), "")
				t.Logf("ROW %s: %s node=%s", name, words, node)
				return
			}
			sanitized, _ := natively(t, program)
			t.Logf("ROW %s: LOWERS native=%s asan=%s js=%s node=%s", name, probe1h9Run(released(t, program)), probe1h9Run(sanitized), probe1h9Run(onJavaScriptBackend(t, program)), node)
		})
	}
}

func probe1h9Run(result run) string {
	stderr := strings.TrimSpace(string(result.stderr))
	if len(stderr) > 600 {
		stderr = stderr[:600] + "..."
	}
	return fmt.Sprintf("[exit %d stdout %q stderr %q]", result.exitCode, result.stdout, stderr)
}
