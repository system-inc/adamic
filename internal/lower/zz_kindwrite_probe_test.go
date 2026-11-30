package lower

import (
	"testing"
)

// Proof-only, never merged (Performance, #db79g62): which difference between B's pins and tsc's bindContainer keeps
// binder.ts:1031's write at today's stop. Each row prints PROBE <name>: lowers, or its error.
const kindWriteProbeModel = `enum SyntaxKind { Identifier = 80, PropertyAccessExpression = 211, ElementAccessExpression = 212 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Identifier extends Node { readonly kind: SyntaxKind.Identifier; readonly text: string }
interface PropertyAccessExpression extends Node { readonly kind: SyntaxKind.PropertyAccessExpression; expression: Node; flags: number; end?: Node }
interface ElementAccessExpression extends Node { readonly kind: SyntaxKind.ElementAccessExpression; expression: Node; flags: number; end?: Node }
type Mutable<T> = { -readonly [P in keyof T]: T[P] };
type Access = PropertyAccessExpression | ElementAccessExpression;
type Any3 = PropertyAccessExpression | ElementAccessExpression | Identifier;
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 1, text: 'a' };
const built: PropertyAccessExpression = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, expression: id, flags: 0 };
const node: Node = built;
function wide(n: Node): void {
	const checked = n as PropertyAccessExpression | ElementAccessExpression | Identifier;
	console.log(String(checked.pos));
}
wide(node);
`

func TestKindWriteProbe(t *testing.T) {
	for _, row := range []struct{ name, source string }{
		{"control plain Node, required field", `function mark(n: Node): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags = 5;
}
mark(node);
`},
		{"optional field, plain Node", `function mark(n: Node): void {
	(n as PropertyAccessExpression | ElementAccessExpression).end = id;
}
mark(node);
`},
		{"aliased target union", `function mark(n: Node): void {
	(n as Access).flags = 5;
}
mark(node);
`},
		{"source Mutable of Node", `function mark(n: Mutable<Node>): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags = 5;
}
mark(node);
`},
		{"source Mutable of a union", `function mark(n: Mutable<Any3>): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags = 5;
}
mark(built);
`},
		{"right side a closure var", `function make(): (n: Node) => void {
	var current: Node = id;
	function mark(n: Node): void {
		(n as PropertyAccessExpression | ElementAccessExpression).end = current;
	}
	return mark;
}
make()(node);
`},
		{"write inside an if that casts", `function present(x: Node | undefined): boolean { return x !== undefined; }
function mark(n: Node): void {
	if (present((n as PropertyAccessExpression | ElementAccessExpression).expression)) {
		(n as PropertyAccessExpression | ElementAccessExpression).flags = 5;
	}
}
mark(node);
`},
		{"source a plain union, wider cast first", `function mark(n: Any3): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags = 5;
}
mark(built);
`},
		{"source a plain union, required field, no other cast", `function mark(n: Any3): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags = 5;
}
mark(built);
`},
		{"bindContainer's whole shape", `function make(): (n: Mutable<Any3>, f: number) => void {
	var current: Node = id;
	function present(x: Node | undefined): boolean { return x !== undefined; }
	function mark(n: Mutable<Any3>, f: number): void {
		n.pos;
		if (f & 1 && present((n as Access | ElementAccessExpression).expression)) {
			(n as Access | ElementAccessExpression).end = current;
		}
	}
	return mark;
}
make()(built, 1);
`},
	} {
		_, err := lowerSourceAs(t, kindWriteProbeModel+row.source, ".ts")
		if err != nil {
			t.Logf("PROBE %s: %v", row.name, err)
		} else {
			t.Logf("PROBE %s: lowers", row.name)
		}
	}
}
