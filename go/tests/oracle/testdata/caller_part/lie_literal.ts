interface Maker<K extends string> {
    make<T extends { readonly kind: K }>(from: T): { readonly kind: T['kind'] };
}
const either: Maker<'a' | 'b'> = { make: () => ({ kind: 'a' }) };
const made: { readonly kind: 'b' } = either.make({ kind: 'b' } as const);
console.log(made.kind);
console.log(made.kind.length > 0 ? `kind ${made.kind}` : 'none');
