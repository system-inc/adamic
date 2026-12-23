interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => { readonly count: number };
}
const either: Maker<string | number> = { make: () => ({ count: 4660 }) };
console.log(String(either.make<{ readonly v: string }>({ v: 'hello' }).count));
