/*
 * getter_writes_global.a's shape with a getter inherited from a base class (Memory's and Compiler's
 * ruling on #qk8rztp S2c-2b): Base's instances aren't assignable to Tree, but Derived's are, and its
 * chain holds Base's getter, so describe's spread takes it as one it may run. A spread copies own
 * properties only, so Node runs none: it prints 1 tree1 derived4, then tree1. describe reads the
 * copy by its named fields, never by Object.keys. Tree's fields are readonly, as a getter without a
 * setter is, so a Derived is assignable to Tree without lowering's refusal of a readonly field seen
 * as writable.
 * It is .ts: in .a the spread is refused, since Tree declares value a field and a Derived holds value as a
 * getter on its prototype (spread_prototype_members.go, #vjvcnnj).
 */
type Tree = { readonly value: number; readonly label: string };
let tree: Tree = { value: 1, label: `tree${String(1)}` };
class Base {
    get value(): number {
        tree = { value: 5, label: `swapped${String(5)}` };
        return 30;
    }
}
class Derived extends Base {
    label = `derived${String(4)}`;
}
function describe(node: Tree, extra: Tree): string {
    const copy = { ...extra };
    return `${String(node.value)} ${node.label} ${copy.label}`;
}
console.log(describe(tree, new Derived()));
console.log(tree.label);
