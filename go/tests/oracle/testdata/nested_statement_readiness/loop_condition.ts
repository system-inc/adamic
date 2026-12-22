class N {
    parent: N = undefined!;
    kind = 1;
}
function kindOf(n: N): number {
    return n.kind;
}
function read(n: N): number {
    let steps = 0;
    n.parent = n;
    while(steps < 2 && ((steps += kindOf(n.parent)), true)) {
        steps += 0;
    }
    return steps;
}
console.log(String(read(new N())));
