class N {
    parent: N = undefined!;
    kind = 1;
}
function show(value: number): void {
    console.log('show ' + String(value));
}
function run(n: N): number {
    n.parent = n;
    const zero = n.kind === 1 ? (n.parent = undefined!, 0) : 1;
    return n.parent.kind;
}
const n = new N();
try {
    console.log(String(run(n)));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
