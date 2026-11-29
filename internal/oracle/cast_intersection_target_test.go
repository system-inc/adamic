package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Engine 1's second shape (#db79g62, Adamic's ruling): a cast to an intersection of plain objects is a checked view of
// the checker's merged properties. The honest program prints what Node prints on the sanitized and release builds and
// the JavaScript backend: tsc's refined-field shape, an alias two deep, and optionality from the merge in both orders.
// Each lie stops at its read in the view's words, on every backend alike, while Node runs on: a member whose own field
// is wider than the merged one, written a number by an alias after the cast (Language's pin), and a value without a
// field the merge requires, in both orders (Adamic's premise 6). The fixtures sit outside fixtures, so they carry no
// counts row. Mutant: castRoad without its intersection arm, and none of the programs lowers.
func TestIntersectionTargetCast(t *testing.T) {
	t.Parallel()
	t.Run("honest", func(t *testing.T) {
		t.Parallel()
		program, path := castFixture(t, "cast_intersection_target/honest.ts")
		node := onNode(t, path)
		if node.exitCode != 0 || string(node.stdout) != "left\nright\n4\n5\n" {
			t.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		native, _ := natively(t, program)
		for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
			if difference := disagreement(node, result); difference != "" {
				t.Errorf("%s: %s: exit %d stdout %q stderr %q", backend, difference, result.exitCode, result.stdout, result.stderr)
			}
		}
	})
	for _, lie := range []struct{ name, stop, node string }{
		{"lie", "adamic: panic: field read failed: seen.a is not a string; expected string, found number\n", "casting\n5\n"},
		{"lie-required-first", "adamic: panic: field read failed: view(value).a is not initialized; expected number, found missing\n", "casting\nundefined\n"},
		{"lie-optional-first", "adamic: panic: field read failed: view(value).a is not initialized; expected number, found missing\n", "casting\nundefined\n"},
	} {
		t.Run(lie.name, func(t *testing.T) {
			t.Parallel()
			program, path := castFixture(t, "cast_intersection_target/"+lie.name+".ts")
			native, _ := natively(t, program)
			for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
				if result.exitCode != 70 || string(result.stdout) != "casting\n" || string(result.stderr) != lie.stop || strings.Contains(string(result.stderr), "cast failed") {
					t.Errorf("%s: exit %d, stdout %q, stderr %q; want 70 at the read, in the view's words, never at the cast", backend, result.exitCode, result.stdout, result.stderr)
				}
			}
			if node := onNode(t, path); node.exitCode != 0 || string(node.stdout) != lie.node {
				t.Fatalf("source on Node must run on: exit %d stdout %q", node.exitCode, node.stdout)
			}
		})
	}
}

// A name two members both declare, where the checker hands back one merged symbol that can drop Method and Accessor
// (Lower's question on #db79g62, the shape that bit castUnionWrites). A getter in one member beside a field in the
// other, with a field of B's own so the cast is a downcast through the arm, and its twin over a plain field, lower and
// print what Node prints on every backend. A method both members declare, and a method beside a function-typed field,
// keep their stops in today's words: the arm declines the first at the cast, and the second stops at the call. The
// stops were measured at head -6 (J-bgepkjr). A B holding only a, which A already has, makes the cast a proven upcast
// that never reaches the arm (J-bnj28yz), so each getter row's B adds b. Mutant: castRoad without its intersection arm,
// and the two getter rows stop at the cast.
func TestIntersectionTargetMergedNames(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, source, node, stop string }{
		{"a getter beside a field", "interface A { readonly kind: number; get a(): number }\ninterface B { readonly a: number; readonly b: number }\nfunction f(x: A): number { const v = x as A & B; return v.a + v.b; }\nconst o = { kind: 1, get a() { return 5; }, b: 10 };\nconsole.log(String(f(o)));\n", "15\n", ""},
		{"a plain field where one member declares a getter", "interface A { readonly kind: number; get a(): number }\ninterface B { readonly a: number; readonly b: number }\nfunction f(x: A): number { const v = x as A & B; return v.a + v.b; }\nconst o = { kind: 1, a: 6, b: 10 };\nconsole.log(String(f(o)));\n", "16\n", ""},
		{"a method both members declare", "interface A { readonly kind: number; m(): number }\ninterface B { m(): number; readonly b: number }\nfunction f(x: A): number { const v = x as A & B; return v.m() + v.b; }\nconst o = { kind: 1, m() { return 2; }, b: 3 };\nconsole.log(String(f(o)));\n", "5\n", "a checked view of the intersection A & B over A"},
		{"a method beside a function-typed field", "interface A { readonly kind: number; m(): number }\ninterface B { readonly m: () => number }\nfunction f(x: A): number { return (x as A & B).m(); }\nconst o = { kind: 1, m() { return 7; } };\nconsole.log(String(f(o)));\n", "7\n", "a call to a PropertyAccessExpression"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "merged.ts")
			if err := os.WriteFile(path, []byte(probe.source), 0o644); err != nil {
				t.Fatal(err)
			}
			node := onNode(t, path)
			if node.exitCode != 0 || string(node.stdout) != probe.node {
				t.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
			}
			program, err := lowered(t, path)
			if probe.stop != "" {
				if err == nil || !strings.Contains(err.Error(), probe.stop) {
					t.Fatalf("want the stop %q, got %v", probe.stop, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("want it lowered with its view, got %v", err)
			}
			native, _ := natively(t, program)
			for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
				if difference := disagreement(node, result); difference != "" {
					t.Errorf("%s: %s: exit %d stdout %q stderr %q", backend, difference, result.exitCode, result.stdout, result.stderr)
				}
			}
		})
	}
}
