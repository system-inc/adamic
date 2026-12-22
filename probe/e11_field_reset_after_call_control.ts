class N {
    parent: N = undefined!;
    kind = 1;
}
function idle(): void {
    console.log('idle');
}
function run(n: N): number {
    n.parent = n;
    idle();
    n.parent = undefined!;
    return n.parent.kind;
}
try {
    console.log(String(run(new N())));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
