/*
 * getter_writes_global.a's shape with a class's getter (Memory's and Compiler's ruling on #qk8rztp
 * S2c-2b): Sized's instances are assignable to Tree, so describe's spread takes Sized's getter as one
 * it may run, and reuse doesn't lend or move tree across it. A spread copies own properties only, and
 * a class's getter is its prototype's, so Node runs none: it prints 1 tree1 sized3, then tree1. The
 * rule over-approximates here, the safe direction. describe reads the copy by its named fields,
 * never by Object.keys. Tree's fields are readonly, as a getter without a setter is, so a Sized is
 * assignable to Tree without lowering's refusal of a readonly field seen as writable.
 * It is .ts: in .a the spread is refused, since Tree declares value a field and a Sized holds value as a
 * getter on its prototype (spread_prototype_members.go, #vjvcnnj).
 */
type Tree = { readonly value: number; readonly label: string };
let tree: Tree = { value: 1, label: `tree${String(1)}` };
class Sized {
    label = `sized${String(3)}`;
    get value(): number {
        tree = { value: 5, label: `swapped${String(5)}` };
        return 20;
    }
}
function describe(node: Tree, extra: Tree): string {
    const copy = { ...extra };
    return `${String(node.value)} ${node.label} ${copy.label}`;
}
console.log(describe(tree, new Sized()));
console.log(tree.label);
