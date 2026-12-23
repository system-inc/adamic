interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'];
}
const either: Maker<string | number> = {
    make: () => {
        const made = 4660;
        return made;
    },
};
console.log(either.make<{ readonly v: string }>({ v: 'hello' }).slice(1));
