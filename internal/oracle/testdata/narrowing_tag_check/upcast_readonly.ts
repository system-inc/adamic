// Language's program on #ga8cxre with the narrowed arm's array readonly: an upcast drops nodes from the type, never
// from the object, so B, which declares no nodes, holds strings there, and the stale arm reads one as a number.
type A = { kind: 'A'; readonly nodes: readonly number[] };
type B = { kind: 'B' };
type D = A | B;
const wide = { kind: 'B' as const, nodes: ['x', 'y'] };
const b: B = wide;
let d: D = { kind: 'A', nodes: [1, 2] };
function repoint(): void {
    d = b;
}
function read(): void {
    if(d.kind === 'A') {
        repoint();
        const first = d.nodes[0];
        console.log(String(first === undefined ? 'none' : first + 1));
    }
}
console.log('before');
read();
