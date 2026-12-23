type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
function show({ kind, v }: One): string { return kind + String(v); }
console.log(show({ kind: 'a', v: 4660 }) + show({ kind: 'b', v: 'x' }));
