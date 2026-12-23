interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => Promise<T['v']>;
}
const either: Maker<string | number> = { make: async () => 4660 };
const made: string = await either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made.slice(1));
