// Language's program on #ga8cxre: an upcast drops nodes from the type, never from the object, and the arm
// narrowed to is stale after the call, holding that object.
type A = { kind: 'A'; nodes: number[] };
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
read();
