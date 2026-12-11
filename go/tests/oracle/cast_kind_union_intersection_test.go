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
func TestKindUnionCastIntersectionMemberAgreesWithNode(test *testing.T) {
	test.Parallel()
	test.Run("honest", func(test *testing.T) {
		test.Parallel()
		path := filepath.Join(test.TempDir(), "honest.ts")
		source := kindUnionIntersectionTypes +
			"const call: CallExpression = { kind: 1, expression: id, arguments: [joined] };\nconsole.log(required(call));\nconsole.log(required(access));\n"
		if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		node := onNode(test, path)
		if node.exitCode != 0 || string(node.stdout) != "fs\njoin\n" {
			test.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
		}
		program, loweredError := lowered(test, path)
		if loweredError != nil {
			test.Fatalf("want the kind union with an intersection member lowered, got %v", loweredError)
		}
		native, _ := natively(test, program)
		for backend, result := range map[string]run{
			"native":     native,
			"release":    released(test, program),
			"JavaScript": onJavaScriptBackend(test, program),
		} {
			if difference := disagreement(node, result); difference != "" {
				test.Errorf(
					"%s: %s: exit %d stdout %q stderr %q",
					backend,
					difference,
					result.exitCode,
					result.stdout,
					result.stderr,
				)
			}
		}
	})
	test.Run("lie", func(test *testing.T) {
		test.Parallel()
		path := filepath.Join(test.TempDir(), "lie.ts")
		source := kindUnionIntersectionTypes +
			"const call: CallExpression = { kind: 1, expression: access, arguments: [] };\nconsole.log('casting');\nconsole.log(String(required(call)));\n"
		if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		if truth := onNode(test, path); disagreement(run{stdout: []byte("casting\nundefined\n")}, truth) != "" {
			test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
		}
		program, loweredError := lowered(test, path)
		if loweredError != nil {
			test.Fatalf("want the kind union with an intersection member lowered, got %v", loweredError)
		}
		stopsAtFieldRead(
			test,
			program,
			"casting\n",
			"field read failed: x.expression.text is not initialized; expected string, found missing",
		)
	})
}
