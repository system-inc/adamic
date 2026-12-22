class N {
    parent: N = undefined!;
    kind = 1;
}
function run(n: N): number {
    n.parent = undefined!;
    const zero = ((n.parent = n), 0);
    return n.parent.kind + zero;
}
const n = new N();
console.log(String(run(n)));
