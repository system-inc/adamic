interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => { readonly v?: T['v'] };
}
const either: Maker<string | number> = { make: () => ({ v: 4660 }) };
const made: { readonly v?: string } = either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made.v === undefined ? 'none' : made.v.slice(1));
