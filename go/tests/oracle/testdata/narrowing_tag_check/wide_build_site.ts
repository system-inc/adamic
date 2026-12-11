// The upcast through an enum tag: a build site wider than B, its kind B's own literal, carries nodes as strings,
// and the arm narrowed to is stale after the call, holding it.
enum Kind {
    A,
    B,
}
type A = { kind: Kind.A; readonly nodes: readonly number[] };
type B = { kind: Kind.B };
type D = A | B;
const wide = { kind: Kind.B as const, nodes: ['x', 'y'] };
const b: B = wide;
let d: D = { kind: Kind.A, nodes: [1, 2] };
function repoint(): void {
    d = b;
}
function read(): void {
    if(d.kind === Kind.A) {
        repoint();
        const first = d.nodes[0];
        console.log(String(first === undefined ? 'none' : first + 1));
    }
}
console.log('before');
read();
