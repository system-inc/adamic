interface Maker<K extends string | number> {
    make<T extends { readonly v: K }>(from: T): { readonly v: T['v'] };
}
class Fixed implements Maker<string | number> {
    make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] } {
        return { v: 4660 };
    }
}
const either: Maker<string | number> = new Fixed();
const made: { readonly v: string } = either.make<{ readonly v: string }>({ v: 'hello' });
console.log(made.v.slice(1));
