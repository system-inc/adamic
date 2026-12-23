interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => readonly T['v'][];
}
const either: Maker<string | number> = { make: () => [4660] };
const made: readonly string[] = either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made.map((text) => text.slice(1)).join(' '));
