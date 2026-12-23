interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'];
}
const fixed = (): number => 4660;
const either: Maker<string | number> = { make: fixed };
console.log(either.make<{ readonly v: string }>({ v: 'hello' }).slice(1));
