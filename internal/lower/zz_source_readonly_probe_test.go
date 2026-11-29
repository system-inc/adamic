package lower

import "testing"

// Probe, never merged (#sm4tzrn, Lower's should): a field the source declares readonly and every member of a kind
// union declares writable, written through the cast's result, with a value reaching the write. Plain members, at main.
func TestSourceReadonlyKindUnionProbe(t *testing.T) {
	model := `interface Node { readonly kind: number; readonly flags: number }
interface Identifier extends Node { readonly kind: 2; readonly text: string }
interface CallExpression extends Node { readonly kind: 1; flags: number; readonly expression: Node }
interface PropertyAccess extends Node { readonly kind: 3; flags: number; readonly name: Identifier }
const id: Identifier = { kind: 2, flags: 0, text: 'fs' };
const call: CallExpression = { kind: 1, flags: 0, expression: id };
const frozen: Node = call;
`
	for _, form := range []struct{ name, source string }{
		{"plain members, written", model + "function mark(n: Node): void { const v = n as CallExpression | PropertyAccess; v.flags = 2; }\nmark(frozen);\nconsole.log(String(frozen.flags));\n"},
		{"one member, written", model + "function mark(n: Node): void { const v = n as CallExpression; v.flags = 2; }\nmark(frozen);\nconsole.log(String(frozen.flags));\n"},
		{"a narrower holder beside it", model + "interface Pinned extends Node { readonly kind: 1; readonly flags: 0 }\nconst pinned: Pinned = { kind: 1, flags: 0 };\nfunction mark(n: Node): void { const v = n as CallExpression | PropertyAccess; v.flags = 2; }\nmark(pinned);\nconsole.log(String(pinned.flags));\n"},
	} {
		_, err := lowerSourceAs(t, form.source, ".ts")
		t.Logf("PROBE %s: lowered %v, err %v", form.name, err == nil, err)
	}
}
