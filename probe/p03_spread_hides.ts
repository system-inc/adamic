function some<T extends object>(held: {}): { readonly v: Partial<T> } {
    return { v: { ...held } };
}
const wide = { name: 4660 };
const got: { readonly v: { readonly name?: string } } = some<{ readonly name: string }>(wide);
console.log((got.v.name ?? 'none').slice(1));
