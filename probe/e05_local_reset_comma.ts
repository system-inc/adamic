class N {
    parent: N = undefined!;
    kind = 1;
}
function show(value: number): void {
    console.log('show ' + String(value));
}
function run(n: N): number {
    let held: N = n;
    show(held.kind);
    const zero = (held = undefined!, 0);
    return held.kind;
}
const n = new N();
try {
    console.log(String(run(n)));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
