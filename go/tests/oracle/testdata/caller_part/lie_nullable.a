interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'] | undefined;
}
const either: Maker<string | number> = { make: () => 4660 };
const made: string | undefined = either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made === undefined ? 'none' : made.slice(1));
