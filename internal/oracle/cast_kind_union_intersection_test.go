package oracle

import (
	"os"
	"path/filepath"
	"testing"
)

// kindUnionIntersectionTypes is tsc's RequireOrImportCall in small (#sm4tzrn): an open kind on Node, kinded
// interfaces below it, and a member that refines CallExpression's expression to an Identifier by an intersection,
// cast to from Node as a kind union and read through the refinement after its tag test.
const kindUnionIntersectionTypes = `interface Node { readonly kind: number }
interface CallExpression extends Node { readonly kind: 1; readonly expression: Node; readonly arguments: readonly Node[] }
interface Identifier extends Node { readonly kind: 2; readonly text: string }
interface PropertyAccess extends Node { readonly kind: 3; readonly name: Identifier }
type RequireCall = CallExpression & { readonly expression: Identifier };
function required(n: Node): string {
	const x = n as RequireCall | PropertyAccess;
	if (x.kind === 1) {
		return x.expression.text;
	}
	return x.name.text;
}
const id: Identifier = { kind: 2, text: 'fs' };
const joined: Identifier = { kind: 2, text: 'join' };
const access: PropertyAccess = { kind: 3, name: joined };
`

// A kind union one of whose members is an intersection of plain objects (#sm4tzrn) is the tag test over the members'
// kinds and each member's checked view, the intersection's over the checker's merged properties. The honest program
// prints what Node prints on the sanitized and release builds and the JavaScript backend. The lie is a value of the
// right kind with the wrong layout, a CallExpression whose expression is a PropertyAccess, which the tag test passes
// since the tag proves the kind and not the layout: its read of the refined expression's text stops there, on every
// backend alike, in the view's words, where Node prints undefined. Mutant: kindUnionCast's old intersection decline,
// and neither program lowers.
func TestKindUnionCastIntersectionMemberAgreesWithNode(t *testing.T) {
	t.Parallel()
	t.Run("honest", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "honest.ts")
		source := kindUnionIntersectionTypes + "const call: CallExpression = { kind: 1, expression: id, arguments: [joined] };\nconsole.log(required(call));\nconsole.log(required(access));\n"
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		node := onNode(t, path)
		if node.exitCode != 0 || string(node.stdout) != "fs\njoin\n" {
			t.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		program, err := lowered(t, path)
		if err != nil {
			t.Fatalf("want the kind union with an intersection member lowered, got %v", err)
		}
		native, _ := natively(t, program)
		for backend, result := range map[string]run{"native": native, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
			if difference := disagreement(node, result); difference != "" {
				t.Errorf("%s: %s: exit %d stdout %q stderr %q", backend, difference, result.exitCode, result.stdout, result.stderr)
			}
		}
	})
	t.Run("lie", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "lie.ts")
		source := kindUnionIntersectionTypes + "const call: CallExpression = { kind: 1, expression: access, arguments: [] };\nconsole.log('casting');\nconsole.log(String(required(call)));\n"
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		if truth := onNode(t, path); disagreement(run{stdout: []byte("casting\nundefined\n")}, truth) != "" {
			t.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
		}
		program, err := lowered(t, path)
		if err != nil {
			t.Fatalf("want the kind union with an intersection member lowered, got %v", err)
		}
		stopsAtFieldRead(t, program, "casting\n", "field read failed: x.expression.text is not initialized; expected string, found missing")
	})
}
