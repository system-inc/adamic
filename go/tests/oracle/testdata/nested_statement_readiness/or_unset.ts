class N {
    parent: N = undefined!;
    kind = 1;
}
function fail(n: N): never {
    throw new Error('bad ' + String(n.kind));
}
function tryGet(n: N): N | undefined {
    return n.kind === 2 ? n : undefined;
}
function get(n: N): N {
    return tryGet(n) || fail(n.parent);
}
console.log('before');
console.log(String(get(new N()).kind));
