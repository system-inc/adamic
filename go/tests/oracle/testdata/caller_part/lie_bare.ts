interface Maker<K extends string | number> {
    make<T extends { readonly v: K }>(from: T): T['v'];
}
const either: Maker<string | number> = { make: () => 4660 };
const made: string = either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made.slice(1));
