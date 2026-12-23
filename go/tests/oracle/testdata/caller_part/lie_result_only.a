interface Source<K extends string> {
    read: <T extends { readonly kind: K }>() => { readonly kind: T['kind'] };
}
const onlyA: Source<'a'> = { read: () => ({ kind: 'a' }) };
const any: Source<string> = onlyA;
const made: { readonly kind: 'b' } = any.read<{ readonly kind: 'b' }>();
const table: { readonly b: () => string } = { b: () => 'fine' };
console.log(table[made.kind]());
