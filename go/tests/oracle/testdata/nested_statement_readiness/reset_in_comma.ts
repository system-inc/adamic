class N {
    parent: N = undefined!;
    kind = 1;
}
function run(n: N): number {
    n.parent = new N();
    const zero = ((n.parent = undefined!), 0);
    return n.parent.kind + zero;
}
console.log('before');
console.log(String(run(new N())));
