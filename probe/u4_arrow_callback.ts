type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
const ones: readonly One[] = [{ kind: 'a', v: 4660 }, { kind: 'b', v: 'x' }];
console.log(ones.map(({ kind, v }) => kind + String(v)).join(','));
