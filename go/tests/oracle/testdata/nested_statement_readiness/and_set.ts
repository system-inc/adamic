class N {
    parent: N = undefined!;
    kind = 1;
}
function fail(n: N): never {
    throw new Error('bad ' + String(n.kind));
}
function note(n: N): void {
    console.log('note ' + String(n.kind));
}
function tryGet(n: N): N | undefined {
    return n.kind === 2 ? n : undefined;
}
function check(n: N): boolean {
    return n.kind === 1 && fail(n.parent);
}
const n = new N();
n.parent = n;
try {
    console.log(String(check(n)));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
