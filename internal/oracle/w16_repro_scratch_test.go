package oracle

// Scratch probe for wall 16 (#wavembw): a placeholder field read passed to a never call inside an
// expression, lowered ordinarily (not first link). Never for main.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

const w16Class = `class N {
  parent: N = undefined!;
  kind = 1;
}
function fail(n: N): never {
  throw new Error("bad " + n.kind);
}
function tryGet(n: N): N | undefined {
  return n.kind === 2 ? n : undefined;
}
function id(n: N): N {
  return n;
}
`

const w16Main = `const n = new N();
n.parent = n;
try {
  console.log(String(get(n).kind));
} catch (e) {
  console.log(String(e));
}
`

const w16MainUnset = `const n = new N();
try {
  console.log(String(get(n).kind));
} catch (e) {
  console.log(String(e));
}
`

func w16Recovered[T any](call func() T) (value T, panicked string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			panicked = fmt.Sprint(recovered)
		}
	}()
	return call(), ""
}

func w16Run(result run) string {
	return fmt.Sprintf("<exit %d, out %q, err %q>", result.exitCode, result.stdout, result.stderr)
}

func TestW16ReproScratch(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"r1_or", w16Class + "function get(n: N): N {\n  return tryGet(n) || fail(n.parent);\n}\n" + w16Main},
		{"r2_or_unset", w16Class + "function get(n: N): N {\n  return tryGet(n) || fail(n.parent);\n}\n" + w16MainUnset},
		{"r3_coalesce", w16Class + "function get(n: N): N {\n  return tryGet(n) ?? fail(n.parent);\n}\n" + w16Main},
		{"r4_and", w16Class + "function check(n: N): boolean {\n  return n.kind === 1 && fail(n.parent);\n}\n" +
			"const n = new N();\nn.parent = n;\ntry {\n  console.log(String(check(n)));\n} catch (e) {\n  console.log(String(e));\n}\n"},
		{"r5_statement", w16Class + "function get(n: N): N {\n  const x = tryGet(n);\n  if (!x) fail(n.parent);\n  return x;\n}\n" + w16Main},
		{"r6_interface", `interface Node {
  kind: number;
  parent: Node;
}
function failBad(node: Node): never {
  throw new Error("bad " + node.kind);
}
function tryGetImport(node: Node): Node | undefined {
  return node.kind === 2 ? node : undefined;
}
function importFrom(node: Node): Node {
  return tryGetImport(node) || failBad(node.parent);
}
const node: Node = { kind: 1, parent: undefined! };
node.parent = node;
try {
  console.log(String(importFrom(node).kind));
} catch (e) {
  console.log(String(e));
}
`},
		{"r6_interface_unset", `interface Node {
  kind: number;
  parent: Node;
}
function failBad(node: Node): never {
  throw new Error("bad " + node.kind);
}
function tryGetImport(node: Node): Node | undefined {
  return node.kind === 2 ? node : undefined;
}
function importFrom(node: Node): Node {
  return tryGetImport(node) || failBad(node.parent);
}
const node: Node = { kind: 1, parent: undefined! };
try {
  console.log(String(importFrom(node).kind));
} catch (e) {
  console.log(String(e));
}
`},
		{"r7_ternary", w16Class + "function get(n: N): N {\n  return n.kind === 2 ? n : fail(n.parent);\n}\n" + w16Main},
		{"r8_or_plain_call", w16Class + "function get(n: N): N {\n  return tryGet(n) || id(n.parent);\n}\n" + w16Main},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "main.ts")
			if err := os.WriteFile(path, []byte(probe.source), 0600); err != nil {
				t.Fatal(err)
			}
			node := onSliceNode(t, path)
			type loweredResult struct {
				program *ir.Program
				err     error
			}
			lowering, lowerPanic := w16Recovered(func() loweredResult {
				program, err := lowered(t, path)
				return loweredResult{program, err}
			})
			if lowerPanic != "" {
				t.Logf("ROW %s: LOWER PANIC native=- js=- node=%s", probe.name, w16Run(node))
				t.Logf("ROW %s panic: %s", probe.name, lowerPanic)
				return
			}
			if lowering.err != nil {
				t.Logf("ROW %s: %s native=- js=- node=%s", probe.name, strings.ReplaceAll(lowering.err.Error(), "\n", " | "), w16Run(node))
				return
			}
			nativeText := ""
			code, emitPanic := w16Recovered(func() string { return native.C(lowering.program) })
			if emitPanic != "" {
				nativeText = "<emit panic>"
				t.Logf("ROW %s native emit panic: %s", probe.name, emitPanic)
			} else {
				binary := filepath.Join(t.TempDir(), "program")
				if err := native.Build(code, binary, native_runtime.Options{Sanitize: true}); err != nil {
					nativeText = "<build failed: " + strings.ReplaceAll(err.Error(), "\n", " | ") + ">"
				} else {
					var environment []string
					if runtime.GOOS == "linux" {
						environment = []string{"ASAN_OPTIONS=detect_leaks=0"}
					}
					nativeText = w16Run(executeWith(t, environment, binary))
				}
			}
			javaScriptText := ""
			script, scriptPanic := w16Recovered(func() string { return javascript.JavaScript(lowering.program) })
			if scriptPanic != "" {
				javaScriptText = "<emit panic>"
				t.Logf("ROW %s js emit panic: %s", probe.name, scriptPanic)
			} else {
				scriptPath := filepath.Join(t.TempDir(), "program.mjs")
				if err := os.WriteFile(scriptPath, []byte(script), 0644); err != nil {
					t.Fatal(err)
				}
				javaScriptText = w16Run(onSliceNode(t, scriptPath))
			}
			t.Logf("ROW %s: LOWERS native=%s js=%s node=%s", probe.name, nativeText, javaScriptText, w16Run(node))
		})
	}
}
