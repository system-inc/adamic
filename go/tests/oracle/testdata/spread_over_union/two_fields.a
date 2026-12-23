type Two =
    | { readonly kind: 'a'; readonly v: number; readonly w: boolean }
    | { readonly kind: 'b'; readonly v: string; readonly w: number };
function put(two: Two): string {
    const next = { ...two, v: 'x', w: 'y' };
    return next.kind + next.v + next.w;
}
console.log(put({ kind: 'a', v: 4660, w: true }) + put({ kind: 'b', v: 's', w: 4661 }));
