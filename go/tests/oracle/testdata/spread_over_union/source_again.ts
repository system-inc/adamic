type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
function put(one: One): string {
    const first = { ...one, v: 'x' };
    const second = { ...one, v: 8 };
    const after = one.kind === 'a' ? String(one.v + 1) : one.v;
    return first.v + String(second.v) + after;
}
console.log(put({ kind: 'a', v: 4660 }) + put({ kind: 'b', v: 'x' + String(2) }));
