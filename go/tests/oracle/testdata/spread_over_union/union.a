type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
function put(one: One): string {
    const next = { ...one, v: true };
    return one.kind + String(next.v);
}
console.log(put({ kind: 'a', v: 4660 }) + put({ kind: 'b', v: 'x' }));
