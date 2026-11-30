package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A probe for #hqamjaw, never landed: with entries_provenance.go's nullable-spread stop deleted, each consumer on
// its own, a spread operand undefined then defined, each beside Node on sanitized native, release native and
// JavaScript. Values print as strings so no other reader's stop is met first.
func TestHqaConsumerProbe(t *testing.T) {
	head := "function f(present: boolean): { a: number; s: string } | undefined { return present ? { a: 2, s: \"t\" } : undefined; }\n"
	programs := map[string]string{
		"keys.ts":    head + "for (const present of [false, true]) { const o = { ...f(present), x: 1 }; console.log(Object.keys(o).join(\",\")); }\n",
		"values.ts":  head + "for (const present of [false, true]) { const o = { ...f(present), x: 1 }; const out: string[] = []; for (const v of Object.values(o)) out.push(String(v)); console.log(out.join(\",\")); }\n",
		"entries.ts": head + "for (const present of [false, true]) { const o = { ...f(present), x: 1 }; const out: string[] = []; for (const [k, v] of Object.entries(o)) out.push(k + \"=\" + String(v)); console.log(out.join(\",\")); }\n",
		"for_in.ts":  head + "for (const present of [false, true]) { const o = { ...f(present), x: 1 }; const seen: string[] = []; for (const k in o) { seen.push(k); } console.log(seen.join(\",\")); }\n",
		"json.ts":    head + "for (const present of [false, true]) { const o = { ...f(present), x: 1 }; console.log(JSON.stringify(o) ?? \"none\"); }\n",
		"after.ts":   head + "for (const present of [false, true]) { const o = { x: 0, ...f(present), y: 1 }; console.log(Object.keys(o).join(\",\") + \" \" + JSON.stringify(o)); }\n",
		"null.ts":    "function f(present: boolean): { a: number } | null { return present ? { a: 2 } : null; }\nfor (const present of [false, true]) { const o = { ...f(present), x: 1 }; console.log(Object.keys(o).join(\",\") + \" \" + JSON.stringify(o)); }\n",
		"overlap.ts": "function f(present: boolean): { x: number; a: number } | undefined { return present ? { x: 9, a: 2 } : undefined; }\nfor (const present of [false, true]) { const o = { x: 1, ...f(present) }; console.log(Object.keys(o).join(\",\") + \" \" + JSON.stringify(o)); }\n",
	}
	uniform := "function g(present: boolean): { a: number; b: number } | undefined { return present ? { a: 2, b: 3 } : undefined; }\n"
	programs["values_uniform.ts"] = uniform + "for (const present of [false, true]) { const o = { ...g(present), x: 1 }; const out: string[] = []; for (const v of Object.values(o)) out.push(String(v)); console.log(out.join(\",\")); }\n"
	programs["entries_uniform.ts"] = uniform + "for (const present of [false, true]) { const o = { ...g(present), x: 1 }; const out: string[] = []; for (const [k, v] of Object.entries(o)) out.push(k + \"=\" + String(v)); console.log(out.join(\",\")); }\n"
	programs["for_in_local.ts"] = "for (const present of [false, true]) { const m: { a: number } | undefined = present ? { a: 2 } : undefined; const o = { ...m, x: 1 }; const seen: string[] = []; for (const k in o) { seen.push(k); } console.log(seen.join(\",\")); }\n"
	programs["for_in_optional.ts"] = "interface P { a?: number; b: number }\nfor (const present of [false, true]) { const m: P = present ? { a: 2, b: 3 } : { b: 3 }; const o = { ...m, x: 1 }; const seen: string[] = []; for (const k in o) { seen.push(k); } console.log(seen.join(\",\")); }\n"
	directory := t.TempDir()
	for _, name := range []string{"keys.ts", "values.ts", "entries.ts", "for_in.ts", "json.ts", "after.ts", "null.ts", "overlap.ts", "values_uniform.ts", "entries_uniform.ts", "for_in_local.ts", "for_in_optional.ts"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(directory, name)
			if err := os.WriteFile(path, []byte(programs[name]), 0o644); err != nil {
				t.Fatal(err)
			}
			node := onNode(t, path)
			program, err := lowered(t, path)
			if err != nil {
				fmt.Printf("HQA %s node=%q STOP %v\n", name, node.stdout, err)
				return
			}
			sanitized, _ := nativelyUncached(t, program)
			release := releasedUncached(t, program)
			script := onJavaScriptBackend(t, program)
			for index, got := range []run{sanitized, release, script} {
				backend := []string{"sanitized", "release", "javascript"}[index]
				if difference := disagreement(node, got); difference != "" {
					fmt.Printf("HQA %s %s DISAGREES: %s node=%q got exit=%d stdout=%q stderr=%.300q\n", name, backend, difference, node.stdout, got.exitCode, got.stdout, got.stderr)
				} else {
					fmt.Printf("HQA %s %s agrees %q\n", name, backend, got.stdout)
				}
			}
		})
	}
}
