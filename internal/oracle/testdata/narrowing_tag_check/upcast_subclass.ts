// The upcast through a class: B is a class instance, which declares no nodes, and a subclass's instance held as B
// carries nodes as strings.
type A = { kind: 'A'; readonly nodes: readonly number[] };
class B {
    readonly kind: 'B' = 'B';
}
class Wide extends B {
    readonly nodes: readonly string[] = ['x', 'y'];
}
type D = A | B;
const b: B = new Wide();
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
