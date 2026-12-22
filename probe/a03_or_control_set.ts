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
function get(n: N): N {
    const got = tryGet(n);
    if (got === undefined) {
        fail(n.parent);
    }
    return n;
}
const n = new N();
n.parent = n;
try {
    console.log(String(get(n).kind));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
