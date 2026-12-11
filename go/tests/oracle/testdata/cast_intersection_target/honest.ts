// Engine 1's second shape (#db79g62): a cast to an intersection of plain objects is a checked view of the checker's
// merged properties. tsc's refined-field shape, an alias two deep, and optionality from the merge in both orders.
interface Node {
    readonly kind: number;
    readonly pos: number;
}
interface Ident extends Node {
    readonly text: string;
}
interface Assign extends Node {
    readonly left: Node;
    readonly right: Node;
}
type NamedAssign = Assign & { readonly left: Ident };
type Deep = NamedAssign & { readonly right: Ident };
function leftText(a: Assign): string {
    return (a as NamedAssign).left.text;
}
function rightText(a: Assign): string {
    return (a as Deep).right.text;
}
const left: Ident = { kind: 80, pos: 0, text: 'left' };
const right: Ident = { kind: 80, pos: 2, text: 'right' };
const assign: Assign = { kind: 226, pos: 1, left: left, right: right };
console.log(leftText(assign));
console.log(rightText(assign));
interface Opt {
    readonly kind: number;
    readonly a?: number;
}
interface Need {
    readonly a: number;
}
function requiredFirst(o: Opt): number {
    return (o as Need & Opt).a;
}
function optionalFirst(o: Opt): number {
    return (o as Opt & Need).a;
}
console.log(String(requiredFirst({ kind: 1, a: 4 })));
console.log(String(optionalFirst({ kind: 1, a: 5 })));
