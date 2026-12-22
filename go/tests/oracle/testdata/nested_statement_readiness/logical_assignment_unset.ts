class N {
    parent: N = undefined!;
    kind = 1;
}
function either(n: N, other: N): number {
    const got = (n.parent ||= other.parent);
    return got.kind;
}
console.log('before');
console.log(String(either(new N(), new N())));
