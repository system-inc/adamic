class N {
    parent: N = undefined!;
    kind = 1;
}
function read(n: N, drop: boolean): number {
    n.parent = new N();
    const zero = drop ? ((n.parent = undefined!), 0) : 0;
    return n.parent.kind + zero;
}
console.log(read(new N(), false) === 1 ? 'before' : 'wrong');
console.log(String(read(new N(), true)));
