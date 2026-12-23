interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => { readonly v: T['v'] };
}
const either: Maker<string | number> = { make: (from) => ({ v: from.v }) };
console.log(either.make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
