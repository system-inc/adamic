interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => readonly [T['v'], boolean];
}
const either: Maker<string | number> = { make: () => [4660, true] };
const made: readonly [string, boolean] = either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made[0].slice(1));
