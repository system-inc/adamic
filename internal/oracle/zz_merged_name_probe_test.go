package oracle

import (
	"os"
	"path/filepath"
	"testing"
)

// Probe, never merged (Lower's question on #db79g62): a name two intersection members both declare, where the checker's
// merged symbol may drop Method and Accessor. Each program is run on Node, then lowered and run on sanitized native,
// release native and the JavaScript backend, each result printed.
func TestMergedNameProbe(t *testing.T) {
	for _, probe := range []struct{ name, source string }{
		{"m1-method-in-both", "interface A { readonly kind: number; m(): number }\ninterface B { m(): number; readonly b: number }\nfunction f(x: A): number { const v = x as A & B; return v.m() + v.b; }\nconst o = { kind: 1, m() { return 2; }, b: 3 };\nconsole.log(String(f(o)));\n"},
		{"m1-method-read-as-value", "interface A { readonly kind: number; m(): number }\ninterface B { m(): number; readonly b: number }\nfunction f(x: A): string { const v = x as A & B; return typeof v.m; }\nconst o = { kind: 1, m() { return 2; }, b: 3 };\nconsole.log(f(o));\n"},
		{"m2-getter-beside-field", "interface A { readonly kind: number; get a(): number }\ninterface B { readonly a: number }\nfunction f(x: A): number { return (x as A & B).a; }\nconst o = { kind: 1, get a() { return 5; } };\nconsole.log(String(f(o)));\n"},
		{"m2-plain-twin", "interface A { readonly kind: number; get a(): number }\ninterface B { readonly a: number }\nfunction f(x: A): number { return (x as A & B).a; }\nconst o = { kind: 1, a: 6 };\nconsole.log(String(f(o)));\n"},
		{"m3-method-beside-field", "interface A { readonly kind: number; m(): number }\ninterface B { readonly m: () => number }\nfunction f(x: A): number { return (x as A & B).m(); }\nconst o = { kind: 1, m() { return 7; } };\nconsole.log(String(f(o)));\n"},
	} {
		path := filepath.Join(t.TempDir(), probe.name+".ts")
		if err := os.WriteFile(path, []byte(probe.source), 0o644); err != nil {
			t.Fatal(err)
		}
		truth := onNode(t, path)
		t.Logf("PROBE %s node: exit %d stdout %q stderr %q", probe.name, truth.exitCode, truth.stdout, truth.stderr)
		program, err := lowered(t, path)
		if err != nil {
			t.Logf("PROBE %s lowering: %v", probe.name, err)
			continue
		}
		native, _ := natively(t, program)
		for name, got := range map[string]run{"native": native, "release": released(t, program), "javascript": onJavaScriptBackend(t, program)} {
			t.Logf("PROBE %s %s: exit %d stdout %q stderr %q, against node: %q", probe.name, name, got.exitCode, got.stdout, got.stderr, disagreement(truth, got))
		}
	}
}
