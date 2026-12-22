class N {
    parent: N = undefined!;
    kind = 1;
}
function parentOf(n: N): N {
    return (n.parent ??= n);
}
function either(n: N, other: N): N {
    return (n.parent ||= other.parent);
}
const n = new N();
console.log(String(parentOf(n).kind));
console.log(String(either(new N(), n).kind));
