type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
function make(index: number): One {
    return index === 0 ? { kind: 'a', v: 4660 } : { kind: 'b', v: 's' + String(index) };
}
for (let index = 0; index < 2; index++) {
    const next = { ...make(index), v: 'x' + String(index) };
    console.log(next.kind + next.v);
}
