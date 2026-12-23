interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'];
}
const either: Maker<string | number> = { make: (from) => (typeof from.v === 'string' ? 4660 : from.v) };
console.log(either.make<{ readonly v: string }>({ v: 'hello' }).slice(1));
