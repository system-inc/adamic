class N {
    parent: N = undefined!;
    kind = 1;
}
function read(a: N, b: N): number {
    a.parent = a;
    const zero = ((a.parent = b), 0);
    return a.parent.kind + zero;
}
console.log(String(read(new N(), new N())));
