type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
function spin(one: One): string {
    let next = { ...one, v: 'x' };
    for (let index = 0; index < 5; index++) {
        next = { ...next, v: next.v + String(index) };
    }
    return next.kind + next.v;
}
console.log(spin({ kind: 'a', v: 4660 }) + spin({ kind: 'b', v: 's' }));
